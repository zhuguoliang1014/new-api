package model

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/chainpay"
	"gorm.io/gorm"
)

// Historical shared-address checkouts use one cursor per merchant wallet,
// network and token. Native CNY checkouts never allocate local payment slots.
type ChainMerchantStream struct {
	ID        int64
	StreamKey string `gorm:"size:64;not null;uniqueIndex"`
	Address   string `gorm:"size:42;not null"`
	Network   string `gorm:"size:8;not null"`
	Asset     string `gorm:"size:8;not null"`
	NextBlock int64  `gorm:"not null"`
	NextCheck int64  `gorm:"not null;index"`
}

// Amount reservations also cover a late-payment protection window. Otherwise
// an expired customer's transfer can pay a new customer's identical order.
type ChainPaymentSlot struct {
	ID             int64
	StreamID       int64 `gorm:"not null;uniqueIndex:idx_chain_payment_slot,priority:1"`
	PayMillis      int64 `gorm:"not null;uniqueIndex:idx_chain_payment_slot,priority:2"`
	TopUpID        int   `gorm:"not null"`
	ProtectedUntil int64 `gorm:"not null"`
}

var ErrChainPaymentPending = common.NewMessage("You have an unpaid crypto order. Complete it or wait for it to expire before creating another.")

func GetChainMerchantOrder(ctx context.Context, userID int, trade string) (*TopUp, *ChainUSDTOrder, error) {
	var topUp TopUp
	if err := DB.WithContext(ctx).Where("trade_no = ? AND user_id = ? AND payment_provider = ?", trade, userID, PaymentProviderChainUSDT).Take(&topUp).Error; err != nil {
		return nil, nil, err
	}
	var order ChainUSDTOrder
	if err := DB.WithContext(ctx).Take(&order, topUp.Id).Error; err != nil {
		return nil, nil, err
	}
	return &topUp, &order, nil
}

func DueChainMerchantStreams(ctx context.Context, now int64, limit int) ([]ChainMerchantStream, error) {
	var streams []ChainMerchantStream
	// Stop legacy address scanning after its last order's audit window.
	err := DB.WithContext(ctx).Where("next_check > 0 AND next_check <= ?", now).
		Where("EXISTS (SELECT 1 FROM chain_usdt_orders c JOIN top_ups t ON t.id = c.top_up_id WHERE c.merchant_stream_id = chain_merchant_streams.id AND (t.status = ? OR t.create_time > ?))", common.TopUpStatusPending, now-chainUSDTWatchSeconds).Order("next_check ASC,id ASC").Limit(limit).Find(&streams).Error
	return streams, err
}
func DeferChainMerchantCheck(ctx context.Context, stream ChainMerchantStream, next int64) error {
	return DB.WithContext(ctx).Model(&ChainMerchantStream{}).Where("id = ? AND next_block = ? AND next_check = ?", stream.ID, stream.NextBlock, stream.NextCheck).Update("next_check", next).Error
}
func ApplyChainMerchantScan(ctx context.Context, scanned ChainMerchantStream, through, head int64, transfers []chainpay.Transfer) error {
	now := common.GetTimestamp()
	var effects []chainUSDTScanEffect
	transfers = append([]chainpay.Transfer(nil), transfers...)
	sort.Slice(transfers, func(i, j int) bool {
		if transfers[i].Block != transfers[j].Block {
			return transfers[i].Block < transfers[j].Block
		}
		return transfers[i].Index < transfers[j].Index
	})
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var stream ChainMerchantStream
		if err := lockForUpdate(tx).Take(&stream, scanned.ID).Error; err != nil {
			return err
		}
		if stream.Address != scanned.Address || stream.Network != scanned.Network || stream.Asset != scanned.Asset {
			return ErrPaymentMethodMismatch
		}
		if stream.NextBlock != scanned.NextBlock || stream.NextCheck != scanned.NextCheck || stream.NextCheck == 0 {
			return nil
		}
		if through > head || through < stream.NextBlock-1 {
			return errors.New("invalid merchant scan range")
		}
		for _, transfer := range transfers {
			if transfer.Block < stream.NextBlock || transfer.Block > through || transfer.Timestamp <= 0 || !transfer.Amount.IsPositive() {
				return errors.New("invalid merchant transfer")
			}
			// During the transition the same address may still have legacy slots.
			// A gateway order owns its payment, even before the status poll runs.
			if stream.Asset == chainpay.AssetUSDT {
				var reserved int64
				if err := tx.Model(&ChainUSDTOrder{}).Joins("JOIN top_ups t ON t.id = chain_usdt_orders.top_up_id").Where("fiat_cents > 0 AND network = ? AND address = ? AND pay_amount = ? AND t.create_time <= ? AND t.create_time > ?", stream.Network, stream.Address, transfer.Amount.String(), transfer.Timestamp, transfer.Timestamp-SubscriptionPendingOrderTTLSeconds).Count(&reserved).Error; err != nil {
					return err
				}
				if reserved > 0 {
					continue
				}
			}
			var receipt ChainUSDTReceipt
			err := tx.Where("network = ? AND tx_hash = ? AND log_index = ?", stream.Network, transfer.Hash, transfer.Index).Take(&receipt).Error
			if err == nil {
				if receipt.GatewayClaim != nil {
					continue
				}
				if receipt.MerchantStreamID != stream.ID {
					return ErrPaymentMethodMismatch
				}
				continue
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			var topUp TopUp
			err = tx.Model(&TopUp{}).Select("top_ups.*").Joins("JOIN chain_usdt_orders ON chain_usdt_orders.top_up_id = top_ups.id").Where("chain_usdt_orders.merchant_stream_id = ? AND chain_usdt_orders.pay_amount = ? AND top_ups.create_time <= ?", stream.ID, transfer.Amount.String(), transfer.Timestamp).Order("top_ups.id DESC").Take(&topUp).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				receipt = ChainUSDTReceipt{MerchantStreamID: stream.ID, Network: stream.Network, Asset: stream.Asset, TxHash: transfer.Hash, LogIndex: transfer.Index, BlockNumber: transfer.Block, Amount: transfer.Amount.String(), Disposition: "unmatched"}
				if err := tx.Create(&receipt).Error; err != nil {
					return err
				}
				effects = append(effects, chainUSDTScanEffect{reviews: []ChainUSDTReceipt{receipt}})
				continue
			} else if err != nil {
				return err
			}
			var order ChainUSDTOrder
			if err := tx.Take(&order, topUp.Id).Error; err != nil {
				return err
			}
			if order.Address != stream.Address || order.PaymentNetwork() != stream.Network || order.PaymentAsset() != stream.Asset {
				return ErrPaymentMethodMismatch
			}
			// Lock a subscription's plan before order/user locks, matching other sales paths.
			if order.PlanID > 0 {
				var sub SubscriptionOrder
				if err := tx.Where("trade_no = ?", topUp.TradeNo).Take(&sub).Error; err != nil {
					return err
				}
				if _, err := lockSubscriptionOrderPlanTx(tx, &sub); err != nil {
					return err
				}
			}
			effect, err := applyChainUSDTScanTx(tx, order, max(order.NextBlock, transfer.Block), head, []chainpay.Transfer{transfer}, now)
			if err != nil {
				return err
			}
			effects = append(effects, effect)
		}
		if through >= stream.NextBlock {
			stream.NextBlock = through + 1
		}
		stream.NextCheck = now + 15
		if through < head {
			stream.NextCheck = now
		}
		return tx.Save(&stream).Error
	})
	if err != nil {
		return err
	}
	for _, effect := range effects {
		finishChainUSDTScan(effect)
	}
	return nil
}

func completeChainSubscriptionTx(tx *gorm.DB, topUp *TopUp, chain ChainUSDTOrder) (string, string, error) {
	var order SubscriptionOrder
	if err := lockForUpdate(tx).Where("trade_no = ?", topUp.TradeNo).Take(&order).Error; err != nil {
		return "", "", err
	}
	if order.PlanId != chain.PlanID || order.UserId != topUp.UserId || order.PaymentProvider != PaymentProviderChainUSDT || order.PaymentMethod != topUp.PaymentMethod {
		return "", "", ErrPaymentMethodMismatch
	}
	// Do not revive explicitly expired/cancelled subscription reservations.
	if order.Status != common.TopUpStatusPending {
		return "", "", ErrSubscriptionOrderStatusInvalid
	}
	plan, err := subscriptionPlanFromSnapshot(order.PlanSnapshot, nil)
	if err != nil {
		return "", "", err
	}
	var user User
	if err := lockForUpdate(tx).Select("id").Take(&user, order.UserId).Error; err != nil {
		return "", "", err
	}
	subscription, err := grantSubscriptionsTx(tx, order.UserId, plan, "order", order.Id, order.Quantity)
	if err != nil {
		return "", "", err
	}
	order.Status = common.TopUpStatusSuccess
	order.CompleteTime = common.GetTimestamp()
	if err := tx.Save(&order).Error; err != nil {
		return "", "", err
	}
	// Per-plan lottery_draws takes precedence over the global subscription order bonus rule.
	if order.Money > 0 && plan.LotteryDraws <= 0 {
		GrantOrderBonusDrawsTx(tx, order.UserId, "subscription", order.TradeNo, ComputeSubscriptionOrderAmountCNY(&order), order.CompleteTime)
	}
	group := ""
	if subscription.PrevUserGroup != "" {
		group = strings.TrimSpace(subscription.UpgradeGroup)
	}
	return plan.Title, group, nil
}
