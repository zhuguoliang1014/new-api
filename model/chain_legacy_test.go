package model

// These builders reproduce pre-upgrade rows for migration, reconciliation and
// replay tests. The live application must never issue legacy USD, USDC, TRON or
// subscription checkouts through either historical allocation algorithm.
import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/chainpay"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrChainPaymentSlotsFull   = common.NewMessage("No matching payment amount is available. Please choose another network or try later.")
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

func CreateChainUSDTOrder(ctx context.Context, userID int, payCents, creditCents int64, quota int, firstBlock int64, xpub string, useBEpusdt bool) (*TopUp, *ChainUSDTOrder, error) {
	if payCents < 1 || payCents > 100000 {
		return nil, nil, ErrInvalidTopUpQuota
	}
	return CreateChainUSDTOrderForNetwork(ctx, userID, payCents*10, creditCents, quota, firstBlock, xpub, useBEpusdt, "bep20")
}

func CreateChainUSDTOrderForNetwork(ctx context.Context, userID int, payMillis, creditCents int64, quota int, firstBlock int64, xpub string, useBEpusdt bool, network string) (*TopUp, *ChainUSDTOrder, error) {
	return CreateChainAssetOrder(ctx, userID, decimal.New(payMillis, -3), creditCents, quota, firstBlock, xpub, useBEpusdt, network, "USDT")
}

func CreateChainAssetOrder(ctx context.Context, userID int, payAmount decimal.Decimal, creditCents int64, quota int, firstBlock int64, xpub string, useBEpusdt bool, network, asset string) (*TopUp, *ChainUSDTOrder, error) {
	network, err := chainUSDTNetwork(network)
	if err != nil {
		return nil, nil, err
	}
	asset, err = chainPaymentAsset(network, asset)
	if err != nil {
		return nil, nil, err
	}
	if payAmount.LessThan(decimal.New(1, -3)) || payAmount.GreaterThan(decimal.NewFromInt(1000)) || !payAmount.Equal(payAmount.Truncate(3)) || creditCents < 0 {
		return nil, nil, ErrInvalidTopUpQuota
	}
	now := common.GetTimestamp()
	topUp := &TopUp{
		UserId: userID, Amount: creditCents, Money: payAmount.InexactFloat64(),
		TradeNo: asset + common.GetUUID(), PaymentMethod: strings.ToLower(asset), PaymentProvider: PaymentProviderChainUSDT,
		CreateTime: now, Status: common.TopUpStatusPending,
	}
	order := &ChainUSDTOrder{Network: network, Asset: asset, PayAmount: payAmount.String(), PayCents: payAmount.Shift(2).IntPart(), PayMillis: payAmount.Shift(3).IntPart(), Quota: quota, NextBlock: firstBlock, NextCheck: now, WalletBranchID: fmt.Sprintf("%x", sha256.Sum256([]byte(xpub)))}
	if useBEpusdt {
		order.BEpusdtTradeID = ChainUSDTBEpusdtPending
	}
	err = DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user User
		if err := lockForUpdate(tx).Select("id", "quota", "status").Take(&user, userID).Error; err != nil {
			return err
		}
		if user.Status != common.UserStatusEnabled {
			return ErrTopUpStatusInvalid
		}
		previous, previousOrder, err := latestChainAssetOrder(tx, userID, network, asset)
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
		address, err := chainpay.DepositAddressForNetwork(xpub, uint32(topUp.Id), network)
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
