package model

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/pkg/chainpay"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	PaymentProviderChainUSDT = "chain_usdt"
	PaymentMethodUSDT        = "usdt"
	chainUSDTWatchSeconds    = 24 * 3600
	ChainUSDTBEpusdtPending  = "pending"
)

// ChainUSDTOrder holds the exact quote and the durable scanner cursor. The
// address is never reassigned, including after expiration or cancellation.
type ChainUSDTOrder struct {
	TopUpID        int    `gorm:"primaryKey;autoIncrement:false"`
	Address        string `gorm:"size:42;not null;uniqueIndex"`
	WalletBranchID string `gorm:"size:64;not null"`
	BEpusdtTradeID string `gorm:"column:bepusdt_trade_id;size:64;not null;default:''"`
	PayCents       int64  `gorm:"not null"`
	Quota          int    `gorm:"type:bigint;not null"`
	NextBlock      int64  `gorm:"not null"`
	NextCheck      int64  `gorm:"not null;index"`
	ReviewRequired bool   `gorm:"not null;default:false"`
	PaidTx         string `gorm:"size:66;not null;default:''"`
	ReviewTx       string `gorm:"size:66;not null;default:''"`
}

// ChainUSDTReceipt is the audit record for every observed transfer, including
// uncredited ones. BSC's log index identifies an event within the block.
type ChainUSDTReceipt struct {
	ID          int64
	TopUpID     int    `gorm:"not null;index"`
	TxHash      string `gorm:"size:66;not null;uniqueIndex:idx_chain_usdt_event,priority:1"`
	LogIndex    int64  `gorm:"not null;uniqueIndex:idx_chain_usdt_event,priority:2"`
	BlockNumber int64  `gorm:"not null"`
	Amount      string `gorm:"size:80;not null"`
	Disposition string `gorm:"size:24;not null"`
}

func LatestChainUSDTOrder(ctx context.Context, userID int) (*TopUp, *ChainUSDTOrder, error) {
	return latestChainUSDTOrder(DB.WithContext(ctx), userID)
}

func latestChainUSDTOrder(db *gorm.DB, userID int) (*TopUp, *ChainUSDTOrder, error) {
	var topUp TopUp
	if err := db.Where("user_id = ? AND payment_provider = ?", userID, PaymentProviderChainUSDT).Order("id DESC").Take(&topUp).Error; err != nil {
		return nil, nil, err
	}
	var order ChainUSDTOrder
	if err := db.Take(&order, topUp.Id).Error; err != nil {
		return nil, nil, err
	}
	return &topUp, &order, nil
}

func CreateChainUSDTOrder(ctx context.Context, userID int, payCents, creditCents int64, quota int, firstBlock int64, xpub string, useBEpusdt bool) (*TopUp, *ChainUSDTOrder, error) {
	now := common.GetTimestamp()
	topUp := &TopUp{
		UserId: userID, Amount: creditCents, Money: decimal.New(payCents, -2).InexactFloat64(),
		TradeNo: "USDT" + common.GetUUID(), PaymentMethod: PaymentMethodUSDT, PaymentProvider: PaymentProviderChainUSDT,
		CreateTime: now, Status: common.TopUpStatusPending,
	}
	order := &ChainUSDTOrder{PayCents: payCents, Quota: quota, NextBlock: firstBlock, NextCheck: now, WalletBranchID: fmt.Sprintf("%x", sha256.Sum256([]byte(xpub)))}
	if useBEpusdt {
		order.BEpusdtTradeID = ChainUSDTBEpusdtPending
	}
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user User
		if err := lockForUpdate(tx).Select("id", "quota", "status").Take(&user, userID).Error; err != nil {
			return err
		}
		if user.Status != common.UserStatusEnabled {
			return ErrTopUpStatusInvalid
		}
		previous, previousOrder, err := latestChainUSDTOrder(tx, userID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if previous != nil && previous.Status == common.TopUpStatusPending && previous.CreateTime+SubscriptionPendingOrderTTLSeconds > now {
			topUp, order = previous, previousOrder
			return nil
		}
		maxQuota, err := topUpQuotaMaxCurrent(quota)
		if err != nil {
			return err
		}
		if user.Quota > maxQuota {
			return ErrWalletQuotaLimitExceeded
		}
		if err := tx.Create(topUp).Error; err != nil {
			return err
		}
		if topUp.Id <= 0 || topUp.Id >= 1<<31 {
			return errors.New("USDT address index exhausted")
		}
		address, err := chainpay.DepositAddress(xpub, uint32(topUp.Id))
		if err != nil {
			return err
		}
		order.TopUpID, order.Address = topUp.Id, address
		return tx.Create(order).Error
	})
	return topUp, order, err
}

// RegisterChainUSDTBEpusdtOrder persists the gateway binding before publishing a QR code.
func RegisterChainUSDTBEpusdtOrder(ctx context.Context, topUpID int, tradeID string) error {
	db := DB.WithContext(ctx)
	updated := db.Model(&ChainUSDTOrder{}).Where("top_up_id = ? AND bepusdt_trade_id = ?", topUpID, ChainUSDTBEpusdtPending).
		Update("bepusdt_trade_id", tradeID)
	if updated.Error != nil || updated.RowsAffected == 1 {
		return updated.Error
	}
	// Another request can complete the same idempotent registration first.
	return db.Where("top_up_id = ? AND bepusdt_trade_id = ?", topUpID, tradeID).Take(&ChainUSDTOrder{}).Error
}

// QueueChainUSDTBEpusdtScan only moves the next scan forward. A notification
// cannot credit quota, advance the block cursor, or restart a retired scan.
func QueueChainUSDTBEpusdtScan(ctx context.Context, event chainpay.BEpusdtNotification) error {
	db := DB.WithContext(ctx)
	var topUp TopUp
	if err := db.Select("id").Where("trade_no = ? AND payment_provider = ?", event.OrderID, PaymentProviderChainUSDT).Take(&topUp).Error; err != nil {
		return err
	}
	var order ChainUSDTOrder
	if err := db.Where("top_up_id = ? AND bepusdt_trade_id = ? AND address = ?", topUp.Id, event.TradeID, strings.ToLower(event.Address)).Take(&order).Error; err != nil {
		return err
	}
	now := common.GetTimestamp()
	return db.Model(&ChainUSDTOrder{}).Where("top_up_id = ? AND next_check > ?", topUp.Id, now).Update("next_check", now).Error
}

func DueChainUSDTOrders(ctx context.Context, now int64, limit int) ([]ChainUSDTOrder, error) {
	var orders []ChainUSDTOrder
	err := DB.WithContext(ctx).Where("next_check > 0 AND next_check <= ?", now).
		Order("next_check ASC, top_up_id ASC").Limit(limit).Find(&orders).Error
	return orders, err
}

func DeferChainUSDTCheck(ctx context.Context, order ChainUSDTOrder, nextCheck int64) error {
	return DB.WithContext(ctx).Model(&ChainUSDTOrder{}).
		Where("top_up_id = ? AND next_block = ? AND next_check = ?", order.TopUpID, order.NextBlock, order.NextCheck).
		Update("next_check", nextCheck).Error
}

// ApplyChainUSDTScan advances the cursor in the same transaction as receipts
// and quota, so replay after a timeout or process exit cannot double-credit.
func ApplyChainUSDTScan(ctx context.Context, scanned ChainUSDTOrder, through, head int64, transfers []chainpay.Transfer) error {
	now := common.GetTimestamp()
	var topUp TopUp
	var credited int
	var reviews []ChainUSDTReceipt
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var order ChainUSDTOrder
		if err := lockForUpdate(tx).Take(&order, scanned.TopUpID).Error; err != nil {
			return err
		}
		if order.NextBlock != scanned.NextBlock || order.NextCheck != scanned.NextCheck || order.NextCheck == 0 {
			return nil
		}
		if err := lockForUpdate(tx).Take(&topUp, scanned.TopUpID).Error; err != nil {
			return err
		}
		if topUp.PaymentProvider != PaymentProviderChainUSDT {
			return ErrPaymentMethodMismatch
		}
		quoted := decimal.New(order.PayCents, -2)
		for _, transfer := range transfers {
			receipt := ChainUSDTReceipt{TopUpID: topUp.Id, TxHash: transfer.Hash, LogIndex: transfer.Index, BlockNumber: transfer.Block, Amount: transfer.Amount.String(), Disposition: "amount_mismatch"}
			if topUp.Status == common.TopUpStatusSuccess {
				receipt.Disposition = "extra_payment"
			} else {
				closed, err := rejectClosedTopUpPaymentTx(tx, &topUp)
				if err != nil {
					return err
				}
				if closed {
					receipt.Disposition = "closed_order"
					if topUp.Status == common.TopUpStatusPending {
						topUp.Status = common.TopUpStatusExpired
					}
				} else if transfer.Amount.Equal(quoted) {
					receipt.Disposition = "credited"
				}
			}
			if err := tx.Create(&receipt).Error; err != nil {
				return err
			}
			if receipt.Disposition == "credited" {
				topUp.CompleteTime = now
				err := creditPaidTopUp(tx, &topUp, order.Quota, nil)
				if errors.Is(err, ErrTopUpQuotaLimitExceeded) || errors.Is(err, gorm.ErrRecordNotFound) {
					receipt.Disposition = "wallet_unavailable"
					if err := tx.Model(&receipt).Update("disposition", receipt.Disposition).Error; err != nil {
						return err
					}
				} else if err != nil {
					return err
				} else {
					topUp.Status = common.TopUpStatusSuccess
					if err := tx.Model(&topUp).Updates(map[string]any{"status": topUp.Status, "complete_time": now}).Error; err != nil {
						return err
					}
					credited = order.Quota
					order.PaidTx = transfer.Hash
				}
			}
			if receipt.Disposition != "credited" {
				order.ReviewRequired = true
				order.ReviewTx = transfer.Hash
				reviews = append(reviews, receipt)
			}
		}
		if through >= order.NextBlock {
			order.NextBlock = through + 1
		}
		switch {
		case now >= topUp.CreateTime+chainUSDTWatchSeconds && through >= head:
			order.NextCheck = 0
		case through < head:
			order.NextCheck = now
		case topUp.Status != common.TopUpStatusPending || now >= topUp.CreateTime+SubscriptionPendingOrderTTLSeconds:
			order.NextCheck = now + 180
		default:
			order.NextCheck = now + 15
		}
		return tx.Save(&order).Error
	})
	if err != nil {
		return err
	}
	if credited > 0 {
		syncCreditUserQuotaCache(topUp.UserId, credited, "USDT topup")
		RecordTopupLog(topUp.UserId, common.NewMessage("Online top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}", map[string]any{
			"quota": logger.FormatQuota(credited), "amount": fmt.Sprintf("%.2f USDT", topUp.Money),
		}), "", topUp.PaymentMethod, topUp.PaymentProvider)
		UpgradeUserGroupOnTopup(topUp.UserId)
	}
	for _, review := range reviews {
		common.SysError(fmt.Sprintf("PAYMENT_REVIEW_REQUIRED: USDT order=%s tx=%s log=%d disposition=%s", topUp.TradeNo, review.TxHash, review.LogIndex, review.Disposition))
	}
	return nil
}
