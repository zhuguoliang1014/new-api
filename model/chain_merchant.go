package model

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/chainpay"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// One stream monitors a merchant receiving address, network and token. It owns
// the cursor for all users and for both wallet and subscription payments.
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

var (
	ErrChainPaymentSlotsFull   = common.NewMessage("No matching payment amount is available. Please choose another network or try later.")
	ErrChainPaymentPending     = common.NewMessage("You have an unpaid crypto order. Complete it or wait for it to expire before creating another.")
	ErrChainPaymentUnpaidLimit = common.NewMessage("Too many unpaid crypto orders in the last 24 hours. Please try again later.")
)

const (
	chainPaymentAdjustmentStepMillis int64 = 10  // 0.01 token per collision
	chainPaymentMaxAdjustmentMillis  int64 = 100 // Never charge over 0.10 extra.
	chainPaymentMaxUnpaidOrders      int64 = 5
)

func CreateChainMerchantOrder(ctx context.Context, userID int, base decimal.Decimal, creditCents int64, quota int, firstBlock int64, address, network, asset string, plan *SubscriptionPlan) (*TopUp, *ChainUSDTOrder, error) {
	network, err := chainUSDTNetwork(network)
	if err != nil {
		return nil, nil, err
	}
	asset, err = chainPaymentAsset(network, asset)
	if err != nil {
		return nil, nil, err
	}
	if !chainpay.ValidDepositAddress(network, address) || base.LessThan(decimal.New(1, -3)) || base.GreaterThan(decimal.NewFromInt(1000)) || !base.Equal(base.Truncate(3)) || creditCents < 0 {
		return nil, nil, ErrInvalidTopUpQuota
	}
	if network != "trc20" {
		address = strings.ToLower(address)
	}
	now := common.GetTimestamp()
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(network+":"+asset+":"+address)))
	stream := ChainMerchantStream{StreamKey: key, Address: address, Network: network, Asset: asset, NextBlock: firstBlock, NextCheck: now}
	var topUp TopUp
	var order ChainUSDTOrder
	err = DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&stream).Error; err != nil {
			return err
		}
		if err := lockForUpdate(tx).Where("stream_key = ?", key).Take(&stream).Error; err != nil {
			return err
		}
		planID := 0
		if plan != nil {
			planID = plan.Id
			if _, err := lockSubscriptionSalePlanTx(tx, planID); err != nil {
				return err
			}
		}
		// Stream -> plan -> user is also the settlement lock order. Acquire
		// these locks before the first consistent read: MySQL repeatable-read
		// must see a competing checkout committed while waiting for this user.
		var user User
		if err := lockForUpdate(tx).Select("id", "quota", "status").Take(&user, userID).Error; err != nil {
			return err
		}
		if user.Status != common.UserStatusEnabled {
			return ErrTopUpStatusInvalid
		}
		err := tx.Model(&TopUp{}).Select("top_ups.*").Joins("JOIN chain_usdt_orders ON chain_usdt_orders.top_up_id = top_ups.id").Where("chain_usdt_orders.merchant_stream_id = ? AND chain_usdt_orders.plan_id = ? AND top_ups.user_id = ? AND top_ups.status = ? AND top_ups.create_time > ?", stream.ID, planID, userID, common.TopUpStatusPending, now-SubscriptionPendingOrderTTLSeconds).Order("top_ups.id DESC").Take(&topUp).Error
		if err == nil {
			return tx.Take(&order, topUp.Id).Error
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		// One pending checkout per account, across recharge/subscription,
		// networks, tokens and merchant addresses. Retries above reserve no slot.
		var pending int64
		if err := tx.Model(&TopUp{}).Where("user_id = ? AND payment_provider = ? AND status = ? AND create_time > ?", userID, PaymentProviderChainUSDT, common.TopUpStatusPending, now-SubscriptionPendingOrderTTLSeconds).Count(&pending).Error; err != nil {
			return err
		}
		if pending > 0 {
			return ErrChainPaymentPending
		}
		// Cancellation/expiry must not reset the abuse budget. Successful
		// payments do not penalize legitimate customers who buy repeatedly.
		var unpaid int64
		if err := tx.Model(&TopUp{}).Where("user_id = ? AND payment_provider = ? AND status <> ? AND create_time > ?", userID, PaymentProviderChainUSDT, common.TopUpStatusSuccess, now-24*3600).Count(&unpaid).Error; err != nil {
			return err
		}
		if unpaid >= chainPaymentMaxUnpaidOrders {
			return ErrChainPaymentUnpaidLimit
		}
		var subscription *SubscriptionOrder
		if plan != nil {
			subscription = &SubscriptionOrder{QuotedPlan: plan, UserId: userID, PlanId: plan.Id, Money: base.InexactFloat64(), TradeNo: asset + "SUB" + common.GetUUID(), PaymentMethod: strings.ToLower(asset), PaymentProvider: PaymentProviderChainUSDT, CreateTime: now, Status: common.TopUpStatusPending}
			if err := subscription.insertTx(tx); err != nil {
				return err
			}
		}
		if plan != nil && plan.MaxPurchasePerUser > 0 {
			var purchased, pending int64
			if err := tx.Model(&UserSubscription{}).Where("user_id = ? AND plan_id = ?", userID, plan.Id).Count(&purchased).Error; err != nil {
				return err
			}
			if err := tx.Model(&SubscriptionOrder{}).Where("user_id = ? AND plan_id = ? AND status = ? AND create_time > ? AND trade_no <> ?", userID, plan.Id, common.TopUpStatusPending, now-SubscriptionPendingOrderTTLSeconds, subscription.TradeNo).Count(&pending).Error; err != nil {
				return err
			}
			if purchased+pending >= int64(plan.MaxPurchasePerUser) {
				return common.NewMessage("Purchase limit for this plan has been reached")
			}
		}
		if plan == nil {
			maxQuota, err := topUpQuotaMaxCurrent(quota)
			if err != nil {
				return err
			}
			if user.Quota > maxQuota {
				return ErrWalletQuotaLimitExceeded
			}
		}
		var slot ChainPaymentSlot
		found := false
		baseMillis := base.Shift(3).IntPart()
		for delta := int64(0); delta <= chainPaymentMaxAdjustmentMillis && baseMillis+delta <= 1000000; delta += chainPaymentAdjustmentStepMillis {
			candidate := baseMillis + delta
			slot = ChainPaymentSlot{}
			err := tx.Where("stream_id = ? AND pay_millis = ?", stream.ID, candidate).Take(&slot).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				slot = ChainPaymentSlot{StreamID: stream.ID, PayMillis: candidate}
				found = true
				break
			}
			if err != nil {
				return err
			}
			if slot.ProtectedUntil <= now {
				found = true
				break
			}
		}
		if !found {
			return ErrChainPaymentSlotsFull
		}
		amount := decimal.New(slot.PayMillis, -3)
		trade := asset + common.GetUUID()
		if subscription != nil {
			trade = subscription.TradeNo
		}
		topUp = TopUp{UserId: userID, Amount: creditCents, Money: amount.InexactFloat64(), TradeNo: trade, PaymentMethod: strings.ToLower(asset), PaymentProvider: PaymentProviderChainUSDT, CreateTime: now, Status: common.TopUpStatusPending}
		if err := tx.Create(&topUp).Error; err != nil {
			return err
		}
		order = ChainUSDTOrder{TopUpID: topUp.Id, MerchantStreamID: stream.ID, PlanID: planID, BasePayAmount: base.String(), Network: network, Asset: asset, Address: address, WalletBranchID: key, BEpusdtTradeID: ChainUSDTBEpusdtPending, PayAmount: amount.String(), PayCents: slot.PayMillis / 10, PayMillis: slot.PayMillis, Quota: quota, NextBlock: firstBlock, NextCheck: now}
		if err := tx.Create(&order).Error; err != nil {
			return err
		}
		slot.TopUpID = topUp.Id
		slot.ProtectedUntil = now + SubscriptionPendingOrderTTLSeconds + 24*3600
		if err := tx.Save(&slot).Error; err != nil {
			return err
		}
		if subscription != nil {
			if err := tx.Model(subscription).Update("money", topUp.Money).Error; err != nil {
				return err
			}
		}
		// Never discard events that predate this new checkout but have not finalized.
		return tx.Model(&stream).Update("next_check", now).Error
	})
	return &topUp, &order, err
}

func PendingChainMerchantOrder(ctx context.Context, userID, planID int, address, network, asset string) (*TopUp, *ChainUSDTOrder, error) {
	if network != "trc20" {
		address = strings.ToLower(address)
	}
	var topUp TopUp
	err := DB.WithContext(ctx).Model(&TopUp{}).Select("top_ups.*").Joins("JOIN chain_usdt_orders ON chain_usdt_orders.top_up_id = top_ups.id").Where("top_ups.user_id = ? AND top_ups.payment_provider = ? AND top_ups.status = ? AND top_ups.create_time > ? AND chain_usdt_orders.merchant_stream_id > 0 AND chain_usdt_orders.address = ? AND chain_usdt_orders.network = ? AND chain_usdt_orders.asset = ? AND chain_usdt_orders.plan_id = ?", userID, PaymentProviderChainUSDT, common.TopUpStatusPending, common.GetTimestamp()-SubscriptionPendingOrderTTLSeconds, address, network, asset, planID).Order("top_ups.id DESC").Take(&topUp).Error
	if err != nil {
		return nil, nil, err
	}
	var order ChainUSDTOrder
	if err := DB.WithContext(ctx).Take(&order, topUp.Id).Error; err != nil {
		return nil, nil, err
	}
	return &topUp, &order, nil
}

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
	err := DB.WithContext(ctx).Where("next_check > 0 AND next_check <= ?", now).Order("next_check ASC,id ASC").Limit(limit).Find(&streams).Error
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
			var receipt ChainUSDTReceipt
			err := tx.Where("network = ? AND tx_hash = ? AND log_index = ?", stream.Network, transfer.Hash, transfer.Index).Take(&receipt).Error
			if err == nil {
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
	subscription, err := CreateUserSubscriptionFromPlanTx(tx, order.UserId, plan, "order")
	if err != nil {
		return "", "", err
	}
	order.Status = common.TopUpStatusSuccess
	order.CompleteTime = common.GetTimestamp()
	if err := tx.Save(&order).Error; err != nil {
		return "", "", err
	}
	group := ""
	if subscription.PrevUserGroup != "" {
		group = strings.TrimSpace(subscription.UpgradeGroup)
	}
	return plan.Title, group, nil
}
