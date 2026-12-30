package model

// Hupijiao subscription payment — local fork addition. Constants and the
// completion handler live here so model/subscription.go stays close to upstream.

import (
	"errors"
	"fmt"
	"math"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

const (
	SubscriptionPaymentMethodHupijiao   = "hupijiao"
	SubscriptionPaymentProviderHupijiao = "hupijiao"
)

// CompleteHupijiaoSubscriptionOrder handles Hupijiao subscription payment callback
func CompleteHupijiaoSubscriptionOrder(tradeNo string, amount float64, providerPayload string) error {
	if tradeNo == "" {
		return errors.New("未提供订单号")
	}

	var order SubscriptionOrder
	closedPayment := false
	groupChanged := false

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	var orderInfo SubscriptionOrder
	if err := DB.Select("plan_id", "status", "payment_provider", "plan_snapshot", "trade_no").Where("trade_no = ?", tradeNo).First(&orderInfo).Error; err != nil {
		return ErrSubscriptionOrderNotFound
	}
	if orderInfo.PaymentProvider != SubscriptionPaymentProviderHupijiao {
		return ErrPaymentMethodMismatch
	}
	if orderInfo.Status == common.TopUpStatusSuccess {
		return nil
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		plan, err := lockSubscriptionOrderPlanTx(tx, &orderInfo)
		if err != nil {
			return err
		}
		// 锁定订单记录
		err = lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(&order).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSubscriptionOrderNotFound
			}
			return fmt.Errorf("查询订单失败: %w", err)
		}

		// 验证支付方式
		if order.PaymentProvider != SubscriptionPaymentProviderHupijiao {
			return fmt.Errorf("支付方式不匹配: %s", order.PaymentProvider)
		}

		// 幂等性检查
		if order.Status == common.TopUpStatusSuccess {
			return nil // 已成功，直接返回
		}

		if math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 || math.IsNaN(order.Money) || math.IsInf(order.Money, 0) || order.Money <= 0 {
			return errors.New("无效的支付金额")
		}
		// Retain the historical one-cent tolerance only for single purchases.
		if (order.Quantity > 1 && order.Money != amount) || order.Money < amount-0.01 || order.Money > amount+0.01 {
			return fmt.Errorf("金额不匹配: 期望%.2f, 实际%.2f", order.Money, amount)
		}

		closed, err := rejectClosedSubscriptionPaymentTx(tx, &order, amount, providerPayload)
		if err != nil {
			return err
		}
		if closed {
			closedPayment = true
			return nil
		}

		// 更新订单状态
		order.Status = common.TopUpStatusSuccess
		order.CompleteTime = common.GetTimestamp()
		order.ProviderPayload = providerPayload

		if err := tx.Save(&order).Error; err != nil {
			return fmt.Errorf("更新订单失败: %w", err)
		}

		// 创建用户订阅
		plan, err = subscriptionPlanFromSnapshot(order.PlanSnapshot, plan)
		if err != nil {
			return err
		}
		if err := lockForUpdate(tx).Select("id").First(&User{}, order.UserId).Error; err != nil {
			return err
		}
		sub, err := grantSubscriptionsTx(tx, order.UserId, plan, "hupijiao", order.Id, order.Quantity)
		if err != nil {
			return fmt.Errorf("创建订阅失败: %w", err)
		}

		groupChanged = sub.PrevUserGroup != ""
		if err := upsertSubscriptionTopUpTx(tx, &order); err != nil {
			return err
		}
		// Per-plan lottery_draws takes precedence over the global subscription order bonus rule.
		if order.Money > 0 && plan.LotteryDraws <= 0 {
			GrantOrderBonusDrawsTx(tx, order.UserId, "subscription", order.TradeNo, ComputeSubscriptionOrderAmountCNY(&order), order.CompleteTime)
		}

		return nil
	})

	if err == nil && closedPayment {
		common.SysError(fmt.Sprintf("PAYMENT_REVIEW_REQUIRED provider=hupijiao trade_no=%s: closed subscription received a payment; no entitlement issued", tradeNo))
		return ErrSubscriptionPaymentClosed
	}
	if err != nil {
		common.SysError("hupijiao subscription failed: " + err.Error())
		return err
	}

	if groupChanged {
		refreshSubscriptionUserGroupCache(order.UserId, "subscription payment completion")
	}
	return nil
}
