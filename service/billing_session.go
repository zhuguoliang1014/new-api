package service

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	hosttypes "github.com/QuantumNous/new-api/types"

	"github.com/bytedance/gopkg/util/gopool"
	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------------------
// BillingSession — 统一计费会话
// ---------------------------------------------------------------------------

// BillingSession 封装单次请求的预扣费/结算/退款生命周期。
// 实现 relaycommon.BillingSettler 接口。
type BillingSession struct {
	relayInfo        *relaycommon.RelayInfo
	funding          FundingSource
	preConsumedQuota int    // 实际预扣额度（信任用户可能为 0）
	tokenConsumed    int    // 令牌额度实际扣减量
	extraReserved    int    // 发送前补充预扣的额度（订阅退款时需要单独回滚）
	trusted          bool   // 是否命中信任额度旁路
	fundingSettled   bool   // funding.Settle 已成功，资金来源已提交
	settled          bool   // Settle 全部完成（资金 + 令牌）
	refunded         bool   // Refund 已调用
	lang             string // 请求声明的语言，为空表示未声明
	mu               sync.Mutex
}

// logBillingEvent records quota units and identifiers without credentials or request bodies.
func (s *BillingSession) logBillingEvent(event string, quota int, outcome string) {
	info := s.relayInfo
	common.SysLog(fmt.Sprintf("billing_audit event=%s request_id=%q user_id=%d model=%q funding=%s subscription_id=%d plan_id=%d group=%q effective_group_ratio=%g plan_rate=%t quota=%d reserved_quota=%d outcome=%s",
		event, info.RequestId, info.UserId, info.OriginModelName, s.funding.Source(), info.SubscriptionId, info.SubscriptionPlanId, info.UsingGroup,
		info.PriceData.GroupRatioInfo.GroupRatio, info.SubscriptionUsesPlanRatio, quota, s.preConsumedQuota, outcome))
}

// Settle 根据实际消耗额度进行结算。
// 资金来源和令牌额度分两步提交：若资金来源已提交但令牌调整失败，
// 会标记 fundingSettled 防止 Refund 对已提交的资金来源执行退款。
func (s *BillingSession) Settle(actualQuota int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.settled {
		return nil
	}
	delta := actualQuota - s.preConsumedQuota
	if delta == 0 {
		s.settled = true
		s.logBillingEvent("settled", actualQuota, "success")
		return nil
	}
	// 1) 调整资金来源（仅在尚未提交时执行，防止重复调用）
	if !s.fundingSettled {
		if err := s.funding.Settle(delta); err != nil {
			s.logBillingEvent("settled", actualQuota, "funding_failed")
			return err
		}
		s.fundingSettled = true
	}
	// 2) 调整令牌额度
	var tokenErr error
	if !s.relayInfo.IsPlayground {
		if delta > 0 {
			tokenErr = model.DecreaseTokenQuota(s.relayInfo.TokenId, s.relayInfo.TokenKey, delta)
		} else {
			tokenErr = model.IncreaseTokenQuota(s.relayInfo.TokenId, s.relayInfo.TokenKey, -delta)
		}
		if tokenErr != nil {
			// 资金来源已提交，令牌调整失败只能记录日志；标记 settled 防止 Refund 误退资金
			common.SysLog(common.LogText("error adjusting token quota after funding settled (userId=%d, tokenId=%d, delta=%d): %s",
				s.relayInfo.UserId, s.relayInfo.TokenId, delta, tokenErr.Error()))
		}
	}
	// 3) 更新 relayInfo 上的订阅 PostDelta（用于日志），按实际生效的差额计
	if sub, ok := s.funding.(*SubscriptionFunding); ok {
		s.relayInfo.SubscriptionPostDelta += sub.settledDelta
	}
	s.settled = true
	outcome := "success"
	if tokenErr != nil {
		outcome = "token_adjustment_failed"
	}
	s.logBillingEvent("settled", actualQuota, outcome)
	return tokenErr
}

// Refund 退还所有预扣费，幂等安全，异步执行。
func (s *BillingSession) Refund(c *gin.Context) {
	s.mu.Lock()
	if s.settled || s.refunded || !s.needsRefundLocked() {
		s.mu.Unlock()
		return
	}
	s.refunded = true
	s.mu.Unlock()

	logger.LogInfo(c, common.LogText("user %d request failed, refunding the pre-consumed quota (token_quota=%s, funding=%s)",
		s.relayInfo.UserId,
		logger.FormatQuota(s.tokenConsumed),
		s.funding.Source(),
	))

	// 复制需要的值到闭包中
	tokenId := s.relayInfo.TokenId
	tokenKey := s.relayInfo.TokenKey
	isPlayground := s.relayInfo.IsPlayground
	tokenConsumed := s.tokenConsumed
	extraReserved := s.extraReserved
	subscriptionId := s.relayInfo.SubscriptionId
	funding := s.funding

	gopool.Go(func() {
		outcome := "success"
		// 1) 退还资金来源
		if err := funding.Refund(); err != nil {
			outcome = "funding_refund_failed"
			common.SysLog(common.LogText("error refunding billing source: %s", err.Error()))
		}
		if extraReserved > 0 && funding.Source() == BillingSourceSubscription && subscriptionId > 0 {
			if err := model.PostConsumeUserSubscriptionDelta(subscriptionId, -int64(extraReserved)); err != nil {
				outcome = "extra_reservation_refund_failed"
				common.SysLog(common.LogText("error refunding subscription extra reserved quota: %s", err.Error()))
			}
		}
		// 2) 退还令牌额度
		if tokenConsumed > 0 && !isPlayground {
			if err := model.IncreaseTokenQuota(tokenId, tokenKey, tokenConsumed); err != nil {
				outcome = "token_refund_failed"
				common.SysLog(common.LogText("error refunding token quota: %s", err.Error()))
			}
		}
		s.logBillingEvent("refunded", tokenConsumed, outcome)
	})
}

// NeedsRefund 返回是否存在需要退还的预扣状态。
func (s *BillingSession) NeedsRefund() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.needsRefundLocked()
}

func (s *BillingSession) needsRefundLocked() bool {
	if s.settled || s.refunded || s.fundingSettled {
		// fundingSettled 时资金来源已提交结算，不能再退预扣费
		return false
	}
	if s.tokenConsumed > 0 {
		return true
	}
	// 订阅可能在 tokenConsumed=0 时仍预扣了额度
	if sub, ok := s.funding.(*SubscriptionFunding); ok && sub.preConsumed > 0 {
		return true
	}
	return false
}

// GetPreConsumedQuota 返回实际预扣的额度。
func (s *BillingSession) GetPreConsumedQuota() int {
	return s.preConsumedQuota
}

func (s *BillingSession) Reserve(targetQuota int) error {
	return s.reserve(targetQuota, false)
}

// ReserveBeforeSubmit 在发起上游请求前补扣，钱包余额必须覆盖差额。
func (s *BillingSession) ReserveBeforeSubmit(targetQuota int) error {
	return s.reserve(targetQuota, true)
}

func (s *BillingSession) reserve(targetQuota int, requireAvailableQuota bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.relayInfo != nil {
		_, imageRequest := s.relayInfo.Request.(*dto.ImageRequest)
		requireAvailableQuota = requireAvailableQuota || imageRequest || s.relayInfo.ImageRequestCount > 0
	}
	if s.settled || s.refunded || s.trusted && !requireAvailableQuota || targetQuota <= s.preConsumedQuota {
		return nil
	}

	delta := targetQuota - s.preConsumedQuota
	if delta <= 0 {
		return nil
	}

	if err := s.reserveFunding(delta, requireAvailableQuota); err != nil {
		return err
	}
	if err := s.reserveToken(delta); err != nil {
		s.rollbackFundingReserve(delta)
		return err
	}

	s.preConsumedQuota += delta
	s.tokenConsumed += delta
	s.extraReserved += delta
	if requireAvailableQuota {
		s.trusted = false
	}
	s.syncRelayInfo()
	s.logBillingEvent("reservation_increased", targetQuota, "success")
	return nil
}

// ---------------------------------------------------------------------------
// PreConsume — 统一预扣费入口（含信任额度旁路）
// ---------------------------------------------------------------------------

// preConsume reserves subscriptions first to determine their actual rate;
// wallet reservations retain the token-first order.
// 任一步骤失败时原子回滚已完成的步骤。
func (s *BillingSession) preConsume(c *gin.Context, quota int) *types.NewAPIError {
	effectiveQuota := quota

	// ---- 信任额度旁路 ----
	if s.shouldTrust(c) {
		s.trusted = true
		effectiveQuota = 0
		logger.LogInfo(c, common.LogText("user %d has enough quota, trusted without pre-consume (funding=%s)", s.relayInfo.UserId, s.funding.Source()))
	}

	sub, isSubscription := s.funding.(*SubscriptionFunding)
	if isSubscription {
		if apiErr := s.preConsumeFunding(effectiveQuota); apiErr != nil {
			return apiErr
		}
		effectiveQuota = int(sub.preConsumed)
	}

	if !s.trusted && effectiveQuota > 0 {
		logger.LogInfo(c, common.LogText("user %d needs pre-consume %s (funding=%s)", s.relayInfo.UserId, logger.FormatQuota(effectiveQuota), s.funding.Source()))
	}

	// ---- 1) 预扣令牌额度 ----
	if effectiveQuota > 0 {
		if err := PreConsumeTokenQuota(s.relayInfo, effectiveQuota); err != nil {
			if isSubscription {
				if refundErr := sub.Refund(); refundErr != nil {
					common.SysLog(fmt.Sprintf("billing_audit event=reservation_rollback request_id=%q user_id=%d subscription_id=%d quota=%d outcome=failed reason=token_reservation_failed", s.relayInfo.RequestId, s.relayInfo.UserId, sub.subscriptionId, sub.preConsumed))
					return types.NewError(fmt.Errorf("token reservation failed: %v; subscription rollback failed: %w", err, refundErr), types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
				}
				common.SysLog(fmt.Sprintf("billing_audit event=reservation_rollback request_id=%q user_id=%d subscription_id=%d quota=%d outcome=success reason=token_reservation_failed", s.relayInfo.RequestId, s.relayInfo.UserId, sub.subscriptionId, sub.preConsumed))
			}
			return types.NewErrorWithStatusCode(err, types.ErrorCodePreConsumeTokenQuotaFailed, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		s.tokenConsumed = effectiveQuota
	}

	if !isSubscription {
		if apiErr := s.preConsumeFunding(effectiveQuota); apiErr != nil {
			return apiErr
		}
	}

	s.preConsumedQuota = effectiveQuota

	// ---- 同步 RelayInfo 兼容字段 ----
	s.syncRelayInfo()
	s.logBillingEvent("reserved", effectiveQuota, "success")

	return nil
}

// preConsumeFunding also rolls back any token reservation if funding fails.
func (s *BillingSession) preConsumeFunding(quota int) *types.NewAPIError {
	if err := s.funding.PreConsume(quota); err != nil {
		// 预扣费失败，回滚令牌额度
		if s.tokenConsumed > 0 && !s.relayInfo.IsPlayground {
			if rollbackErr := model.IncreaseTokenQuota(s.relayInfo.TokenId, s.relayInfo.TokenKey, s.tokenConsumed); rollbackErr != nil {
				common.SysLog(common.LogText("error rolling back token quota (userId=%d, tokenId=%d, amount=%d, fundingErr=%s): %s",
					s.relayInfo.UserId, s.relayInfo.TokenId, s.tokenConsumed, err.Error(), rollbackErr.Error()))
			}
			s.tokenConsumed = 0
		}
		// TODO: model 层应定义哨兵错误（如 ErrNoActiveSubscription），用 errors.Is 替代字符串匹配
		if errors.Is(err, ErrInsufficientWalletQuota) {
			userQuota, quotaErr := model.GetUserQuota(s.relayInfo.UserId, false)
			if quotaErr != nil {
				userQuota = 0
			}
			return types.NewErrorWithStatusCode(
				errors.New(i18n.Translate(s.lang, i18n.MsgQuotaUserInsufficient, map[string]any{"Remaining": logger.FormatQuota(userQuota)})),
				types.ErrorCodeInsufficientUserQuota, http.StatusForbidden,
				types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		errMsg := err.Error()
		if strings.Contains(errMsg, "no active subscription") || strings.Contains(errMsg, "subscription quota insufficient") {
			return types.NewErrorWithStatusCode(errors.New(i18n.Translate(s.lang, i18n.MsgQuotaSubscriptionInsufficient, map[string]any{"Error": errMsg})), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		return types.NewError(err, types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
	}

	return nil
}

func (s *BillingSession) reserveFunding(delta int, requireAvailableQuota bool) error {
	switch funding := s.funding.(type) {
	case *WalletFunding:
		if requireAvailableQuota {
			// Image quantities and task retry prices are known before
			// submission. Reserve atomically instead of admitting wallet debt.
			if err := funding.PreConsume(delta); err != nil {
				if errors.Is(err, ErrInsufficientWalletQuota) {
					return types.NewErrorWithStatusCode(err, types.ErrorCodeInsufficientUserQuota, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
				}
				return types.NewError(err, types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
			}
			return nil
		}
		// 与结算补扣（SettleBilling 正差额 → WalletFunding.Settle）语义一致：
		// 全额无条件扣减，余额不足的部分记为欠费（余额可为负），不中断请求，
		// 保证日志记录的预扣额度与用户余额的实际变动始终对账一致。
		// Gift and permanent deductions commit together with their refund allocation.
		if err := funding.Settle(delta); err != nil {
			return types.NewError(err, types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
		}
		funding.consumed += delta
		return nil
	case *SubscriptionFunding:
		if err := model.PostConsumeUserSubscriptionDelta(funding.subscriptionId, int64(delta)); err != nil {
			return types.NewErrorWithStatusCode(
				errors.New(i18n.Translate(s.lang, i18n.MsgQuotaSubscriptionInsufficient, map[string]any{"Error": err.Error()})),
				types.ErrorCodeInsufficientUserQuota,
				http.StatusForbidden,
				types.ErrOptionWithSkipRetry(),
				types.ErrOptionWithNoRecordErrorLog(),
			)
		}
		return nil
	default:
		return types.NewError(fmt.Errorf("unsupported funding source: %s", s.funding.Source()), types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
	}
}

func (s *BillingSession) rollbackFundingReserve(delta int) {
	switch funding := s.funding.(type) {
	case *WalletFunding:
		if err := model.RefundWalletQuota(funding.userId, funding.requestID, delta); err != nil {
			common.SysLog(common.LogText("error rolling back wallet funding reserve: %s", err.Error()))
		} else {
			funding.consumed -= delta
		}
	case *SubscriptionFunding:
		if err := model.PostConsumeUserSubscriptionDelta(funding.subscriptionId, -int64(delta)); err != nil {
			common.SysLog(common.LogText("error rolling back subscription funding reserve: %s", err.Error()))
		}
	}
}

func (s *BillingSession) reserveToken(delta int) error {
	if delta <= 0 || s.relayInfo.IsPlayground {
		return nil
	}
	if err := PreConsumeTokenQuota(s.relayInfo, delta); err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodePreConsumeTokenQuotaFailed, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
	}
	return nil
}

// shouldTrust 统一信任额度检查，适用于钱包和订阅。
func (s *BillingSession) shouldTrust(c *gin.Context) bool {
	// 异步任务（ForcePreConsume=true）必须预扣全额，不允许信任旁路
	if s.relayInfo.ForcePreConsume {
		return false
	}

	trustQuota := operation_setting.GetQuotaSetting().TrustQuotaUSD * common.QuotaPerUnit
	if trustQuota <= 0 || math.IsNaN(trustQuota) || math.IsInf(trustQuota, 0) {
		return false
	}

	// 检查令牌是否充足
	tokenTrusted := s.relayInfo.TokenUnlimited
	if !tokenTrusted {
		tokenQuota := c.GetInt("token_quota")
		tokenTrusted = float64(tokenQuota) > trustQuota
	}
	if !tokenTrusted {
		return false
	}

	switch s.funding.Source() {
	case BillingSourceWallet:
		return float64(s.relayInfo.UserQuota) > trustQuota
	case BillingSourceSubscription:
		// 订阅不能启用信任旁路。原因：
		// 1. 订阅需要在事务内选择套餐并创建预扣记录
		// 2. SubscriptionFunding.PreConsume 按套餐类型选择实际预扣金额
		// 3. 若信任旁路将 effectiveQuota 设为 0，会导致 preConsumedQuota 与实际订阅预扣不一致
		return false
	default:
		return false
	}
}

// syncRelayInfo 将 BillingSession 的状态同步到 RelayInfo 的兼容字段上。
func (s *BillingSession) syncRelayInfo() {
	info := s.relayInfo
	info.FinalPreConsumedQuota = s.preConsumedQuota
	info.BillingSource = s.funding.Source()

	if sub, ok := s.funding.(*SubscriptionFunding); ok {
		info.SubscriptionUsesPlanRatio = sub.usePlanRatio
		info.SubscriptionBillingRatio = sub.billingRatio
		info.SubscriptionGroupBillingRule = sub.groupBillingRule
		info.SubscriptionPurchaseUnitValue = sub.purchaseUnitValue
		info.SubscriptionPurchaseBalanceUnitPrice = sub.purchaseBalanceUnitPrice
		if sub.usePlanRatio {
			info.PriceData.GroupRatioInfo = hosttypes.GroupRatioInfo{GroupRatio: sub.billingRatio, GroupSpecialRatio: -1}
			info.PriceData.FreeModel = false
			info.PriceData.QuotaToPreConsume = s.preConsumedQuota
			info.PriceData.Quota = s.preConsumedQuota
			if snap := info.TieredBillingSnapshot; snap != nil {
				snap.GroupRatio = sub.billingRatio
				snap.EstimatedQuotaAfterGroup = s.preConsumedQuota
			}
		}
		info.SubscriptionId = sub.subscriptionId
		info.SubscriptionPreConsumed = sub.preConsumed + int64(s.extraReserved)
		info.SubscriptionPostDelta = 0
		info.SubscriptionAmountTotal = sub.AmountTotal
		info.SubscriptionAmountUsedAfterPreConsume = sub.AmountUsedAfter + int64(s.extraReserved)
		info.SubscriptionPlanId = sub.PlanId
		info.SubscriptionPlanTitle = sub.PlanTitle
	} else {
		info.SubscriptionUsesPlanRatio = false
		info.SubscriptionBillingRatio = 0
		info.SubscriptionGroupBillingRule = ""
		info.SubscriptionPurchaseUnitValue = nil
		info.SubscriptionPurchaseBalanceUnitPrice = nil
		info.SubscriptionId = 0
		info.SubscriptionPreConsumed = 0
	}
}

// ---------------------------------------------------------------------------
// NewBillingSession — user-selected source preference with balance fallback
// ---------------------------------------------------------------------------

// NewBillingSession honors the preferred source and falls back only on insufficient quota.
// Eligible subscriptions are tried in the user-defined priority order.
func NewBillingSession(c *gin.Context, relayInfo *relaycommon.RelayInfo, preConsumedQuota int) (*BillingSession, *types.NewAPIError) {
	if relayInfo == nil {
		return nil, types.NewError(fmt.Errorf("relayInfo is nil"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}
	if relayInfo.RequestId == "" {
		relayInfo.RequestId = common.NewRequestId()
	}

	relayInfo.UserSetting.BillingPreference = common.NormalizeBillingPreference(relayInfo.UserSetting.BillingPreference)

	// 钱包路径需要先检查用户额度
	tryWallet := func() (*BillingSession, *types.NewAPIError) {
		if relayInfo.PriceData.FreeModel && preConsumedQuota == 0 {
			return nil, nil
		}
		userQuota, err := model.GetUserQuota(relayInfo.UserId, false)
		if err != nil {
			return nil, types.NewError(err, types.ErrorCodeQueryDataError, types.ErrOptionWithSkipRetry())
		}
		if userQuota <= 0 {
			return nil, types.NewErrorWithStatusCode(
				errors.New(i18n.T(c, i18n.MsgQuotaUserInsufficient, map[string]any{"Remaining": logger.FormatQuota(userQuota)})),
				types.ErrorCodeInsufficientUserQuota, http.StatusForbidden,
				types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		if userQuota-preConsumedQuota < 0 {
			return nil, types.NewErrorWithStatusCode(
				errors.New(i18n.T(c, i18n.MsgQuotaPreConsumeInsufficient, map[string]any{"Remaining": logger.FormatQuota(userQuota), "Required": logger.FormatQuota(preConsumedQuota)})),
				types.ErrorCodeInsufficientUserQuota, http.StatusForbidden,
				types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		relayInfo.UserQuota = userQuota

		session := &BillingSession{
			relayInfo: relayInfo,
			funding:   &WalletFunding{userId: relayInfo.UserId, requestID: relayInfo.RequestId},
			lang:      i18n.StatedLang(c),
		}
		if apiErr := session.preConsume(c, preConsumedQuota); apiErr != nil {
			return nil, apiErr
		}
		return session, nil
	}

	trySubscription := func() (*BillingSession, *types.NewAPIError) {
		subConsume := int64(preConsumedQuota)
		if subConsume <= 0 && !relayInfo.PriceData.FreeModel {
			subConsume = 1
		}
		quotaBeforeGroup := float64(preConsumedQuota)
		roundQuota := false
		if snap := relayInfo.TieredBillingSnapshot; snap != nil {
			quotaBeforeGroup = snap.EstimatedQuotaBeforeGroup
			roundQuota = true
		} else if beforeGroup := relayInfo.PriceData.PreConsumeQuotaBeforeGroup; beforeGroup != nil {
			quotaBeforeGroup = *beforeGroup
		}
		session := &BillingSession{
			relayInfo: relayInfo,
			lang:      i18n.StatedLang(c),
			funding: &SubscriptionFunding{
				requestId:        relayInfo.RequestId,
				userId:           relayInfo.UserId,
				usingGroup:       relayInfo.UsingGroup,
				userGroup:        relayInfo.UserGroup,
				walletGroupRatio: relayInfo.PriceData.GroupRatioInfo.GroupRatio,
				amount:           subConsume,
				quotaBeforeGroup: quotaBeforeGroup,
				roundQuota:       roundQuota,
			},
		}
		// preConsume uses the amount actually reserved by the selected plan
		// for the token reservation and final billing-session state.
		if apiErr := session.preConsume(c, int(subConsume)); apiErr != nil {
			return nil, apiErr
		}
		return session, nil
	}

	// Image generation is paid from the wallet even when a matching plan has
	// quota. Select the source before a plan can replace the group's price.
	if imageGenerationRequiresWallet(c, relayInfo) {
		logger.LogInfo(c, fmt.Sprintf("billing_audit event=wallet_only request_id=%q user_id=%d model=%q reason=image_generation", relayInfo.RequestId, relayInfo.UserId, relayInfo.OriginModelName))
		return tryWallet()
	}

	var walletErr *types.NewAPIError
	if relayInfo.UserSetting.BillingPreference == "wallet_first" {
		session, apiErr := tryWallet()
		if apiErr == nil || apiErr.GetErrorCode() != types.ErrorCodeInsufficientUserQuota {
			return session, apiErr
		}
		walletErr = apiErr
	}

	hasSubscription, err := model.HasActiveUserSubscription(relayInfo.UserId)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeQueryDataError, types.ErrOptionWithSkipRetry())
	}
	if !hasSubscription {
		if walletErr != nil {
			return nil, walletErr
		}
		logger.LogInfo(c, fmt.Sprintf("billing_audit event=wallet_fallback request_id=%q user_id=%d model=%q reason=no_active_subscription", relayInfo.RequestId, relayInfo.UserId, relayInfo.OriginModelName))
		return tryWallet()
	}
	session, apiErr := trySubscription()
	if apiErr == nil {
		return session, nil
	}
	if apiErr.GetErrorCode() != types.ErrorCodeInsufficientUserQuota {
		return nil, apiErr
	}
	if walletErr != nil {
		return nil, walletErr
	}
	logger.LogInfo(c, fmt.Sprintf("billing_audit event=wallet_fallback request_id=%q user_id=%d model=%q reason=no_eligible_subscription_with_sufficient_quota", relayInfo.RequestId, relayInfo.UserId, relayInfo.OriginModelName))
	return tryWallet()
}

// imageGenerationRequiresWallet recognizes output generation, not image inputs
// in ordinary vision requests. Tool-enabled requests reserve wallet funds before
// the upstream decides whether to invoke image generation.
func imageGenerationRequiresWallet(c *gin.Context, info *relaycommon.RelayInfo) bool {
	if value, ok := c.Get(jsplugin.ContextKeyPinnedEndpoint); ok {
		if pinned, ok := value.(jsplugin.PinnedEndpoint); ok && pinned.Protocol == jsplugin.ProtocolOpenAIImage {
			return true
		}
	}
	if info.RelayFormat == types.RelayFormatOpenAIImage || info.ImageRequestCount > 0 ||
		common.IsImageGenerationModel(info.OriginModelName) || common.IsImageGenerationModel(info.GetUpstreamModelName()) {
		return true
	}
	switch request := info.Request.(type) {
	case *dto.ImageRequest:
		return true
	case *dto.OpenAIResponsesRequest:
		for _, tool := range request.GetToolsMap() {
			if tool["type"] == "image_generation" {
				return true
			}
		}
	case *dto.GeminiChatRequest:
		for _, modality := range request.GenerationConfig.ResponseModalities {
			if strings.EqualFold(modality, "image") {
				return true
			}
		}
	case *dto.GeneralOpenAIRequest:
		var modalities []string
		if common.Unmarshal(request.Modalities, &modalities) == nil {
			for _, modality := range modalities {
				if strings.EqualFold(modality, "image") {
					return true
				}
			}
		}
	}
	return false
}
