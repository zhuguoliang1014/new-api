package model

// Hupijiao top-up — local fork addition. Constants and code are kept here so
// upstream merges only touch the small hook points in topup.go.

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	PaymentMethodHupijiao   = "hupijiao"
	PaymentProviderHupijiao = "hupijiao"
)

// ListUnsettledHupijiaoTopUps pages through recoverable checkouts without
// letting old unpaid orders starve newer payments. The time window bounds
// automatic reconciliation; authenticated callbacks remain valid after it.
func ListUnsettledHupijiaoTopUps(ctx context.Context, minCreateTime, maxCreateTime int64, afterID, limit int) ([]TopUp, error) {
	var orders []TopUp
	err := DB.WithContext(ctx).
		Where("payment_provider = ? AND status IN ? AND open_order_id <> ?", PaymentProviderHupijiao, []string{common.TopUpStatusPending, common.TopUpStatusExpired, common.TopUpStatusCanceled}, "").
		Where("create_time >= ? AND create_time < ? AND id > ? AND payment_received_after_close = 0", minCreateTime, maxCreateTime, afterID).
		Order("id ASC").Limit(min(max(limit, 1), 100)).Find(&orders).Error
	return orders, err
}

func (t *TopUp) fiatCredit() decimal.Decimal {
	principal := decimal.NewFromInt(t.Amount)
	if t.PaymentProvider == PaymentProviderHupijiao {
		principal = principal.Shift(-2)
	}
	return principal.Add(decimal.New(t.BonusCents, -2))
}

// FiatCreditQuota is shared by checkout, webhooks and manual settlement. Never
// consult the current promotion when completing an existing payment.
func (t *TopUp) FiatCreditQuota() (int, error) {
	if (t.PaymentProvider != PaymentProviderHupijiao && t.PaymentProvider != PaymentProviderEpay) || t.Amount <= 0 || t.BonusCents < 0 || math.IsNaN(common.QuotaPerUnit) || math.IsInf(common.QuotaPerUnit, 0) || common.QuotaPerUnit <= 0 {
		return 0, ErrInvalidTopUpQuota
	}
	credit := t.fiatCredit()
	if decimal.New(t.BonusCents, -2).Mul(decimal.NewFromInt(2)).GreaterThan(credit) {
		return 0, ErrInvalidTopUpQuota
	}
	quota, err := common.WalletQuotaFromDecimalStrict(credit.Mul(decimal.NewFromFloat(common.QuotaPerUnit)))
	if err != nil || quota <= 0 {
		return 0, ErrInvalidTopUpQuota
	}
	return quota, nil
}

// inferHupijiaoPaymentCurrency reports CNY when the payment routes through
// Hupijiao. Returns (currency, true) when matched.
func inferHupijiaoPaymentCurrency(method, provider string) (string, bool) {
	if provider == PaymentProviderHupijiao || method == PaymentMethodHupijiao {
		return "CNY", true
	}
	return "", false
}

// RechargeByHupijiao processes Hupijiao payment callback and increases user quota
func RechargeByHupijiao(tradeNo string, amount float64) error {
	if tradeNo == "" {
		return errors.New("未提供订单号")
	}

	var topUp TopUp
	var quotaToAdd int
	closedPayment := false

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	err := DB.Transaction(func(tx *gorm.DB) error {
		err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(&topUp).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTopUpNotFound
			}
			return fmt.Errorf("查询订单失败: %w", err)
		}

		if topUp.PaymentProvider != PaymentProviderHupijiao {
			return ErrPaymentMethodMismatch
		}

		if topUp.Status == common.TopUpStatusSuccess {
			return nil
		}

		if math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 || math.IsNaN(topUp.Money) || math.IsInf(topUp.Money, 0) || topUp.Money <= 0 {
			return errors.New("无效的支付金额")
		}
		if amount < topUp.Money-0.01 {
			return fmt.Errorf("支付金额不足: 应付%.2f元, 实际支付%.2f元", topUp.Money, amount)
		}
		if amount > topUp.Money+1.0 {
			return fmt.Errorf("支付金额异常: 应付%.2f元, 实际支付%.2f元", topUp.Money, amount)
		}

		closed, err := rejectClosedTopUpPaymentTx(tx, &topUp)
		if err != nil {
			return err
		}
		if closed {
			closedPayment = true
			return nil
		}

		quotaToAdd, err = topUp.FiatCreditQuota()
		if err != nil {
			return err
		}

		topUp.CompleteTime = common.GetTimestamp()
		topUp.Status = common.TopUpStatusSuccess
		if err := tx.Save(&topUp).Error; err != nil {
			return fmt.Errorf("更新订单失败: %w", err)
		}

		return creditPaidTopUp(tx, &topUp, quotaToAdd, nil)
	})

	if err == nil && closedPayment {
		common.SysError("PAYMENT_REVIEW_REQUIRED: closed Hupijiao order received payment: " + tradeNo)
		return ErrSubscriptionPaymentClosed
	}
	if err != nil {
		common.SysError("hupijiao topup failed: " + err.Error())
		return fmt.Errorf("充值失败，请稍后重试: %w", err)
	}

	if quotaToAdd > 0 {
		syncCreditUserQuotaCache(topUp.UserId, quotaToAdd, "hupijiao topup")
		RecordTopupLog(topUp.UserId, common.NewMessage("Online top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}", map[string]any{"quota": logger.FormatQuota(quotaToAdd), "amount": fmt.Sprintf("%.2f", topUp.Money)}), "", topUp.PaymentMethod, PaymentMethodHupijiao)
		UpgradeUserGroupOnTopup(topUp.UserId)
	}

	return nil
}
