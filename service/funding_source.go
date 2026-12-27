package service

import (
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// ---------------------------------------------------------------------------
// FundingSource — 资金来源接口（钱包 or 订阅）
// ---------------------------------------------------------------------------

// FundingSource 抽象了预扣费的资金来源。
type FundingSource interface {
	// Source 返回资金来源标识："wallet" 或 "subscription"
	Source() string
	// PreConsume 从该资金来源预扣 amount 额度
	PreConsume(amount int) error
	// Settle 根据差额调整资金来源（正数补扣，负数退还）
	Settle(delta int) error
	// Refund 退还所有预扣费
	Refund() error
}

// ---------------------------------------------------------------------------
// WalletFunding — 钱包资金来源实现
// ---------------------------------------------------------------------------

// ErrInsufficientWalletQuota 钱包原子预扣失败（余额不足），未发生任何扣减。
// BillingSession 据此映射为 ErrorCodeInsufficientUserQuota，
// 在订阅均不可用时向调用方报告余额不足。
var ErrInsufficientWalletQuota = errors.New("wallet quota insufficient")

type WalletFunding struct {
	userId    int
	consumed  int // 实际预扣的用户额度
	requestID string
}

func (w *WalletFunding) Source() string { return BillingSourceWallet }

func (w *WalletFunding) PreConsume(amount int) error {
	if amount <= 0 {
		return nil
	}
	if w.requestID == "" {
		w.requestID = common.NewRequestId()
	}
	reserved, err := model.ConsumeWalletQuota(w.userId, w.requestID, amount, true)
	if err != nil {
		return err
	}
	if !reserved {
		return ErrInsufficientWalletQuota
	}
	// 发送前补扣会再次预扣，累加后退款才能退回全部预扣。
	w.consumed += amount
	return nil
}

func (w *WalletFunding) Settle(delta int) error {
	if delta == 0 {
		return nil
	}
	if delta > 0 {
		if w.requestID == "" {
			w.requestID = common.NewRequestId()
		}
		_, err := model.ConsumeWalletQuota(w.userId, w.requestID, delta, false)
		return err
	}
	return model.RefundWalletQuota(w.userId, w.requestID, -delta)
}

func (w *WalletFunding) Refund() error {
	if w.consumed <= 0 {
		return nil
	}
	// BillingSession owns the refund guard. The allocation also prevents
	// returning more gift-backed funds than this request consumed.
	return model.RefundWalletQuota(w.userId, w.requestID, w.consumed)
}

// ---------------------------------------------------------------------------
// SubscriptionFunding — 订阅资金来源实现
// ---------------------------------------------------------------------------

type SubscriptionFunding struct {
	purchaseBalanceUnitPrice *float64
	requestId                string
	userId                   int
	usingGroup               string
	userGroup                string
	walletGroupRatio         float64
	groupRates               map[string]float64
	groupBillingRules        map[string]string
	groupBillingRule         string
	purchaseUnitValue        *float64
	allowedGroups            []string
	quotaBeforeGroup         float64
	roundQuota               bool
	billingRatio             float64
	usePlanRatio             bool
	amount                   int64 // 通用套餐按分组倍率计算的预扣额度
	subscriptionId           int
	preConsumed              int64
	settlement               model.SubscriptionSettlement
	extraReserved            int
	pendingTask              bool
	// 以下字段在 PreConsume 成功后填充，供 RelayInfo 同步使用
	AmountTotal     int64
	AmountUsedAfter int64
	PlanId          int
	PlanTitle       string
}

func (s *SubscriptionFunding) Source() string { return BillingSourceSubscription }

func (s *SubscriptionFunding) PreConsume(_ int) error {
	// Resolve the plan ratio and reserve the corresponding quota atomically.
	res, err := model.PreConsumeUserSubscriptionWithPricing(s.requestId, s.userId, s.usingGroup, s.amount, s.quotaBeforeGroup, s.roundQuota, model.SubscriptionPricingContext{UserGroup: s.userGroup, WalletGroupRatio: s.walletGroupRatio})
	if err != nil {
		return err
	}
	s.allowedGroups = res.AllowedGroups
	s.usePlanRatio = res.UsePlanRatio
	s.billingRatio = res.BillingRatio
	s.groupRates = res.GroupRates
	s.groupBillingRules = res.GroupBillingRules
	s.groupBillingRule = res.GroupBillingRule
	s.purchaseUnitValue = res.PurchaseUnitValue
	s.purchaseBalanceUnitPrice = res.PurchaseBalanceUnitPrice
	s.subscriptionId = res.UserSubscriptionId
	s.preConsumed = res.PreConsumed
	s.AmountTotal = res.AmountTotal
	s.AmountUsedAfter = res.AmountUsedAfter
	// 获取订阅计划信息
	if planInfo, err := model.GetSubscriptionPlanInfoByUserSubscriptionId(res.UserSubscriptionId); err == nil && planInfo != nil {
		s.PlanId = planInfo.PlanId
		s.PlanTitle = planInfo.PlanTitle
	}
	return nil
}

func (s *SubscriptionFunding) Settle(delta int) error {
	requestID := s.requestId
	if s.pendingTask {
		requestID = ""
	}
	settlement, err := model.SettleSubscriptionReservation(requestID, s.subscriptionId, int64(delta))
	if err != nil {
		return err
	}
	s.settlement = settlement
	return nil
}

func (s *SubscriptionFunding) Refund() error {
	if s.subscriptionId <= 0 {
		return nil
	}
	return refundWithRetry(func() error {
		return model.RefundSubscriptionReservation(s.requestId, s.extraReserved)
	})
}

// refundWithRetry 尝试多次执行退款操作以提高成功率，只能用于基于事务的退款函数！！！！！！
// try to refund with retries, only for refund functions based on transactions!!!
func refundWithRetry(fn func() error) error {
	if fn == nil {
		return nil
	}
	const maxAttempts = 3
	var lastErr error
	for i := range maxAttempts {
		if err := fn(); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if i < maxAttempts-1 {
			time.Sleep(time.Duration(200*(i+1)) * time.Millisecond)
		}
	}
	return lastErr
}
