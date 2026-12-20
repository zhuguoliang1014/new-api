package model

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/chainpay"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// ChainRechargeCredit separates the wallet entitlement from the on-chain payment.
// The exact quota (including any bonus) is the only amount used at settlement.
type ChainRechargeCredit struct {
	TotalCents int64
	BonusCents int64
	Quota      int
}

func (o ChainUSDTOrder) USDTCheckout(tradeNo string) chainpay.USDTCheckout {
	return chainpay.USDTCheckout{
		Network: o.Network, Address: o.Address, CNY: decimal.New(o.FiatCents, -2),
		Amount: o.PaymentAmount(), OrderID: tradeNo, TradeID: o.BEpusdtTradeID,
	}
}

// ReserveUSDTRecharge locks the user's pending-order budget before contacting
// the gateway. Only the creator may issue the external order. Identical retries
// reuse the original entitlement and never restart its expiration clock.
func ReserveUSDTRecharge(ctx context.Context, userID int, checkout chainpay.USDTCheckout, base decimal.Decimal, credit ChainRechargeCredit) (*TopUp, *ChainUSDTOrder, bool, error) {
	if !slices.Contains(chainpay.USDTNetworks(), checkout.Network) || !chainpay.ValidDepositAddress(checkout.Network, checkout.Address) || !base.IsPositive() ||
		checkout.CNY.LessThan(decimal.NewFromInt(1)) || !checkout.CNY.LessThan(decimal.NewFromInt(1000000)) || !checkout.CNY.Equal(checkout.CNY.Truncate(2)) ||
		credit.BonusCents < 0 || credit.TotalCents != checkout.CNY.Shift(2).IntPart()+credit.BonusCents {
		return nil, nil, false, ErrInvalidTopUpQuota
	}
	maxQuota, err := topUpQuotaMaxCurrent(credit.Quota)
	if err != nil {
		return nil, nil, false, err
	}
	var topUp TopUp
	var order ChainUSDTOrder
	created := false
	err = DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user User
		if err := lockForUpdate(tx).Select("id", "quota", "status").Take(&user, userID).Error; err != nil {
			return err
		}
		if user.Status != common.UserStatusEnabled {
			return ErrTopUpStatusInvalid
		}
		now := common.GetTimestamp()
		address := strings.ToLower(checkout.Address)
		fiatCents := checkout.CNY.Shift(2).IntPart()
		pending := func() *gorm.DB {
			return tx.Model(&TopUp{}).Where("top_ups.user_id = ? AND top_ups.payment_provider = ? AND top_ups.status = ? AND top_ups.create_time > ?", userID, PaymentProviderChainUSDT, common.TopUpStatusPending, now-SubscriptionPendingOrderTTLSeconds)
		}
		err := pending().Select("top_ups.*").Joins("JOIN chain_usdt_orders AS c ON c.top_up_id = top_ups.id").Where("c.network = ? AND c.address = ? AND c.fiat_cents = ?", checkout.Network, address, fiatCents).Take(&topUp).Error
		if err == nil {
			return tx.Take(&order, topUp.Id).Error
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var count int64
		if err := pending().Count(&count).Error; err != nil {
			return err
		}
		if count >= 3 {
			return ErrChainPaymentPending
		}
		if user.Quota > maxQuota {
			return ErrWalletQuotaLimitExceeded
		}
		topUp = TopUp{UserId: userID, Amount: credit.TotalCents, TradeNo: "USDT" + common.GetUUID(), PaymentMethod: PaymentMethodUSDT, PaymentProvider: PaymentProviderChainUSDT, CreateTime: now, Status: common.TopUpStatusPending}
		if err := tx.Create(&topUp).Error; err != nil {
			return err
		}
		order = ChainUSDTOrder{TopUpID: topUp.Id, Network: checkout.Network, Address: address, Asset: chainpay.AssetUSDT, FiatCents: fiatCents, BonusCents: credit.BonusCents, Quota: credit.Quota, BasePayAmount: base.String(), BEpusdtTradeID: ChainUSDTBEpusdtPending, NextCheck: now + SubscriptionPendingOrderTTLSeconds}
		created = true
		return tx.Create(&order).Error
	})
	return &topUp, &order, created, err
}

// BindUSDTRecharge publishes the address and the exact amount together. An
// unbound order never exposes a payment instruction or accepts a transfer.
func BindUSDTRecharge(ctx context.Context, topUp *TopUp, order *ChainUSDTOrder, checkout chainpay.USDTCheckout) error {
	now := common.GetTimestamp()
	if order.FiatCents <= 0 || order.TopUpID != topUp.Id || checkout.OrderID != topUp.TradeNo || checkout.Network != order.Network || !strings.EqualFold(checkout.Address, order.Address) || !checkout.CNY.Equal(decimal.New(order.FiatCents, -2)) || !checkout.Amount.IsPositive() || checkout.TradeID == "" || checkout.TradeID == ChainUSDTBEpusdtPending {
		return ErrPaymentMethodMismatch
	}
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&ChainUSDTOrder{}).Where("top_up_id = ? AND fiat_cents = ? AND bepusdt_trade_id = ?", topUp.Id, order.FiatCents, ChainUSDTBEpusdtPending).Updates(map[string]any{"bepusdt_trade_id": checkout.TradeID, "pay_amount": checkout.Amount.String(), "next_check": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrTopUpStatusInvalid
		}
		result = tx.Model(&TopUp{}).Where("id = ? AND trade_no = ? AND status = ? AND create_time > ?", topUp.Id, checkout.OrderID, common.TopUpStatusPending, now-SubscriptionPendingOrderTTLSeconds).Update("money", checkout.Amount.InexactFloat64())
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrTopUpStatusInvalid
		}
		return nil
	})
	if err == nil {
		order.BEpusdtTradeID, order.PayAmount, order.NextCheck = checkout.TradeID, checkout.Amount.String(), now
		topUp.Money = checkout.Amount.InexactFloat64()
	}
	return err
}

// CloseUSDTRecharge cannot overwrite a concurrent successful settlement or a
// newer gateway binding. It also retires abandoned, unbound reservations.
func CloseUSDTRecharge(ctx context.Context, snapshot ChainUSDTOrder, status string) error {
	switch status {
	case common.TopUpStatusExpired, common.TopUpStatusFailed, common.TopUpStatusCanceled:
	default:
		return ErrTopUpStatusInvalid
	}
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&ChainUSDTOrder{}).Where("top_up_id = ? AND fiat_cents > 0 AND bepusdt_trade_id = ? AND next_check > 0", snapshot.TopUpID, snapshot.BEpusdtTradeID).Update("next_check", 0)
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		return tx.Model(&TopUp{}).Where("id = ? AND payment_provider = ? AND status = ?", snapshot.TopUpID, PaymentProviderChainUSDT, common.TopUpStatusPending).Updates(map[string]any{"status": status, "complete_time": common.GetTimestamp()}).Error
	})
}
