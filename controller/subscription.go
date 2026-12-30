package controller

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// saleWindowErrorMessage returns a user-facing message for a non-purchasable plan based on
// its sale window status. Returns empty string when the plan is open for purchase.
func saleWindowErrorMessage(plan *model.SubscriptionPlan) string {
	ok, status := plan.CheckSaleWindow()
	if ok {
		return ""
	}
	switch status {
	case model.SaleWindowNotYet:
		return "套餐尚未开售，请在开售时间后再试"
	case model.SaleWindowEnded:
		return "套餐促销已结束，无法下单"
	default:
		return "套餐不在销售时间范围内"
	}
}

// Preserve inventory messages without exposing database errors to the purchaser.
func subscriptionOrderCreationError(err error) error {
	var message *common.Message
	if errors.As(err, &message) {
		return message
	}
	return common.NewMessage("Failed to create order")
}

// ---- Shared types ----

type SubscriptionPlanDTO struct {
	MaxOrderQuantity    int                    `json:"max_order_quantity"`
	DiscountPriceCNY    float64                `json:"discount_price_cny"`
	DiscountPriceAmount float64                `json:"discount_price_amount"`
	RegularPriceCNY     float64                `json:"regular_price_cny"`
	RegularPriceAmount  float64                `json:"regular_price_amount"`
	Plan                model.SubscriptionPlan `json:"plan"`
	TotalAmountUSD      float64                `json:"total_amount_usd"`
	SoldCount           int64                  `json:"sold_count"`
	PaidCount           int64                  `json:"paid_count"`
	ReservedCount       int64                  `json:"reserved_count"`
	RemainingCount      int64                  `json:"remaining_count"`
	SoldOut             bool                   `json:"sold_out"`
	SalesUnavailable    bool                   `json:"sales_unavailable"`
}

func newSubscriptionPlanDTO(plan model.SubscriptionPlan, soldCount int64) SubscriptionPlanDTO {
	totalAmountUSD := 0.0
	if plan.TotalAmount > 0 && common.QuotaPerUnit > 0 {
		totalAmountUSD = float64(plan.TotalAmount) / common.QuotaPerUnit
	}
	discountCNY, discountAmount := plan.PromotionPrices()
	maxQuantity := model.MaxSubscriptionOrderQuantity
	if plan.MaxPurchasePerUser > 0 {
		maxQuantity = 1
	}
	return SubscriptionPlanDTO{
		MaxOrderQuantity:    maxQuantity,
		DiscountPriceCNY:    discountCNY,
		DiscountPriceAmount: discountAmount,
		RegularPriceCNY:     plan.PriceCNY,
		RegularPriceAmount:  plan.PriceAmount,
		Plan:                plan,
		TotalAmountUSD:      totalAmountUSD,
		SoldCount:           soldCount + max(0, plan.DisplaySoldCount),
	}
}

func buildSubscriptionPlanDTOs(plans []model.SubscriptionPlan) ([]SubscriptionPlanDTO, error) {
	planIds := make([]int, 0, len(plans))
	for _, p := range plans {
		if p.Id > 0 {
			planIds = append(planIds, p.Id)
		}
	}

	salesCounts, err := model.GetSubscriptionSalesCounts(planIds)
	if err != nil {
		return nil, err
	}
	result := make([]SubscriptionPlanDTO, 0, len(plans))
	for _, p := range plans {
		sales := salesCounts[p.Id]
		record := newSubscriptionPlanDTO(p, sales.Sold)
		record.PaidCount = sales.Sold
		record.ReservedCount = sales.Reserved
		if p.IsLimitedSale() {
			record.RemainingCount = max(0, int64(p.SalesLimit)-record.SoldCount-sales.Reserved)
			record.SoldOut = record.SoldCount >= int64(p.SalesLimit)
			record.SalesUnavailable = record.RemainingCount == 0
			record.MaxOrderQuantity = int(min(int64(record.MaxOrderQuantity), record.RemainingCount))
		}
		result = append(result, record)
	}
	return result, nil
}

type BillingPreferenceRequest struct {
	BillingPreference string `json:"billing_preference"`
}

type SubscriptionPriorityRequest struct {
	Items []model.SubscriptionPriorityItem `json:"items"`
}

func UpdateSubscriptionPriority(c *gin.Context) {
	userId := c.GetInt("id")
	var req SubscriptionPriorityRequest
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Items) == 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	if err := model.UpdateUserSubscriptionPriorities(userId, req.Items); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

type SubscriptionPayRequest struct {
	PlanId              int      `json:"plan_id"`
	Quantity            int      `json:"quantity,omitempty"`
	PaymentMethod       string   `json:"payment_method,omitempty"`
	ExpectedPriceAmount *float64 `json:"expected_price_amount,omitempty"`
	ExpectedPriceCNY    *float64 `json:"expected_price_cny,omitempty"`
}

func bindSubscriptionPayment(c *gin.Context) (*SubscriptionPayRequest, bool) {
	req := SubscriptionPayRequest{Quantity: 1}
	if err := c.ShouldBindJSON(&req); err != nil || req.PlanId <= 0 {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
		return nil, false
	}
	if req.Quantity < 1 || req.Quantity > model.MaxSubscriptionOrderQuantity {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid subscription quantity"))
		return nil, false
	}
	return &req, true
}

// Expected prices are always unit prices. Only the server computes a checkout total.
func subscriptionPaymentQuote(c *gin.Context, provider string) (*SubscriptionPayRequest, *model.SubscriptionPlan, float64) {
	req, ok := bindSubscriptionPayment(c)
	if !ok {
		return nil, nil, 0
	}
	plan, err := model.GetSubscriptionPurchasePlanById(req.PlanId)
	if err != nil {
		common.ApiError(c, err)
		return nil, nil, 0
	}
	if !plan.Enabled {
		common.ApiErrorT(c, "Subscription plan is not enabled")
		return nil, nil, 0
	}
	if msg := saleWindowErrorMessage(plan); msg != "" {
		common.ApiErrorMsg(c, msg)
		return nil, nil, 0
	}
	cny := provider == model.PaymentProviderEpay || provider == model.PaymentProviderHupijiao
	expected, unit := req.ExpectedPriceAmount, plan.PriceAmount
	if cny {
		expected, unit = req.ExpectedPriceCNY, plan.PriceCNY
		if provider == model.PaymentProviderEpay && unit == 0 {
			unit = plan.PriceAmount // Legacy plans without a CNY price.
		}
		if unit < 0.01 {
			common.ApiErrorT(c, "Plan amount is too low")
			return nil, nil, 0
		}
	}
	if err := plan.CheckExpectedPrice(expected, cny); err != nil {
		common.ApiError(c, err)
		return nil, nil, 0
	}
	total, err := plan.PurchaseTotal(unit, req.Quantity)
	if err != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, err)
		return nil, nil, 0
	}
	if plan.MaxPurchasePerUser > 0 {
		count, err := model.CountUserSubscriptionsByPlan(c.GetInt("id"), plan.Id)
		if err != nil {
			common.ApiError(c, err)
			return nil, nil, 0
		}
		if count >= int64(plan.MaxPurchasePerUser) {
			common.ApiErrorT(c, "Purchase limit for this plan has been reached")
			return nil, nil, 0
		}
	}
	return req, plan, total
}

func subscriptionReturnURL(tradeNo string) string {
	return paymentReturnPath("/my-wallet?tab=subscription&subscription_order=" + url.QueryEscape(tradeNo))
}

// ---- User APIs ----

func GetSubscriptionPlans(c *gin.Context) {
	if !operation_setting.IsPaymentComplianceConfirmed() {
		common.ApiSuccess(c, []SubscriptionPlanDTO{})
		return
	}

	var plans []model.SubscriptionPlan
	if err := model.DB.Where("enabled = ?", true).Order("sort_order desc, id desc").Find(&plans).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	for i := range plans {
		plans[i].NormalizeDefaults()
	}
	result, err := buildSubscriptionPlanDTOs(plans)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	for i := range result {
		result[i].Plan = result[i].Plan.PurchaseQuote(time.Now().Unix())
	}
	common.ApiSuccess(c, result)
}

func GetSubscriptionSelf(c *gin.Context) {
	userId := c.GetInt("id")
	user, err := model.GetUserById(userId, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pref := common.NormalizeBillingPreference(user.GetSetting().BillingPreference)

	// Get all subscriptions (including expired)
	allSubscriptions, err := model.GetAllUserSubscriptions(userId)
	if err != nil {
		allSubscriptions = []model.SubscriptionSummary{}
	}

	// Only include subscriptions with available quota in the deduction list.
	activeSubscriptions, err := model.GetAllActiveUserSubscriptions(userId)
	if err != nil {
		activeSubscriptions = []model.SubscriptionSummary{}
	}

	common.ApiSuccess(c, gin.H{
		"billing_preference": pref,
		"subscriptions":      activeSubscriptions,
		"all_subscriptions":  allSubscriptions, // all subscriptions including expired
		"freeze_cards":       user.FreezeCards,
		"freeze_policy":      model.GetSubscriptionFreezePolicy(common.GetTimestamp()),
	})
}

func SetSubscriptionFrozen(c *gin.Context) {
	subId, err := strconv.Atoi(c.Param("id"))
	var req struct {
		Frozen        *bool `json:"frozen" binding:"required"`
		UseFreezeCard bool  `json:"use_freeze_card"`
	}
	if err != nil || subId <= 0 || c.ShouldBindJSON(&req) != nil || req.Frozen == nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	userId := c.GetInt("id")
	sub, err := model.SetUserSubscriptionFrozen(userId, subId, *req.Frozen, req.UseFreezeCard)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordLog(userId, model.LogTypeSystem, common.NewMessage("Subscription freeze state updated: subscription {{id}}, status {{status}}", map[string]any{"id": sub.Id, "status": sub.Status}))
	common.ApiSuccess(c, sub)
}

func GetSubscriptionHistory(c *gin.Context) {
	userId := c.GetInt("id")
	pageInfo := common.GetPageQuery(c)

	summaries, total, err := model.GetInactiveUserSubscriptionsPaginated(userId, pageInfo)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(summaries)
	common.ApiSuccess(c, pageInfo)
}

func UpdateSubscriptionPreference(c *gin.Context) {
	userId := c.GetInt("id")
	var req BillingPreferenceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	pref := req.BillingPreference
	if pref != "subscription_first" && pref != "wallet_first" {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}

	user, err := model.GetUserById(userId, true)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	current := user.GetSetting()
	current.BillingPreference = pref
	if err := model.UpdateUserSetting(user.Id, current); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"billing_preference": pref})
}

func SubscriptionRequestBalancePay(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}

	userId := c.GetInt("id")
	req, ok := bindSubscriptionPayment(c)
	if !ok {
		return
	}
	tradeNo, err := model.PurchaseSubscriptionsWithBalance(userId, req.PlanId, req.Quantity, req.ExpectedPriceAmount)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"trade_no": tradeNo})
}

// ---- Admin APIs ----

func AdminListSubscriptionPlans(c *gin.Context) {
	var plans []model.SubscriptionPlan
	if err := model.DB.Order("sort_order desc, id desc").Find(&plans).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	for i := range plans {
		plans[i].NormalizeDefaults()
	}
	result, err := buildSubscriptionPlanDTOs(plans)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, result)
}

type AdminUpsertSubscriptionPlanRequest struct {
	Plan model.SubscriptionPlan `json:"plan"`
}

func AdminCreateSubscriptionPlan(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}

	var req AdminUpsertSubscriptionPlanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	req.Plan.Id = 0
	if strings.TrimSpace(req.Plan.Title) == "" {
		common.ApiErrorT(c, "Subscription plan title cannot be empty")
		return
	}
	if req.Plan.PriceAmount < 0 {
		common.ApiErrorT(c, "Price cannot be negative")
		return
	}
	if req.Plan.PriceAmount > 9999 {
		common.ApiErrorT(c, "Price cannot exceed 9999")
		return
	}
	if req.Plan.PriceCNY <= 0 {
		common.ApiErrorMsg(c, "人民币价格必须大于0")
		return
	}
	if req.Plan.PriceCNY > 999999 {
		common.ApiErrorMsg(c, "人民币价格不能超过999999")
		return
	}
	if req.Plan.Currency == "" {
		req.Plan.Currency = "USD"
	}
	req.Plan.Currency = "USD"
	if req.Plan.AllowBalancePay == nil {
		req.Plan.AllowBalancePay = common.GetPointer(true)
	}
	if req.Plan.AllowWalletOverflow == nil {
		req.Plan.AllowWalletOverflow = common.GetPointer(true)
	}
	if req.Plan.DurationUnit == "" {
		req.Plan.DurationUnit = model.SubscriptionDurationMonth
	}
	if req.Plan.DurationValue <= 0 && req.Plan.DurationUnit != model.SubscriptionDurationCustom {
		req.Plan.DurationValue = 1
	}
	if req.Plan.SalesLimit < 0 || req.Plan.SalesLimit > 2147483647 {
		common.ApiErrorT(c, "Sales limit must be an integer between 0 and 2147483647")
		return
	}
	if err := req.Plan.ValidateFreezeCards(); err != nil {
		common.ApiError(c, err)
		return
	}
	if err := req.Plan.ValidateLotteryDraws(); err != nil {
		common.ApiError(c, err)
		return
	}
	if req.Plan.DisplaySoldCount < 0 || req.Plan.DisplaySoldCount > 2147483647 {
		common.ApiErrorT(c, "Display sold count must be an integer between 0 and 2147483647")
		return
	}
	if req.Plan.IsLimitedSale() && req.Plan.DisplaySoldCount > int64(req.Plan.SalesLimit) {
		common.ApiError(c, model.ErrSubscriptionSalesLimitTooLow)
		return
	}
	if req.Plan.MaxPurchasePerUser < 0 {
		common.ApiErrorT(c, "Purchase limit cannot be negative")
		return
	}
	if req.Plan.TotalAmount < 0 {
		common.ApiErrorT(c, "Total quota cannot be negative")
		return
	}
	req.Plan.UpgradeGroup = strings.TrimSpace(req.Plan.UpgradeGroup)
	if req.Plan.UpgradeGroup != "" {
		if _, ok := ratio_setting.GetGroupRatioCopy()[req.Plan.UpgradeGroup]; !ok {
			common.ApiErrorT(c, "Upgrade group does not exist")
			return
		}
	}
	req.Plan.DowngradeGroup = strings.TrimSpace(req.Plan.DowngradeGroup)
	if req.Plan.DowngradeGroup != "" {
		if _, ok := ratio_setting.GetGroupRatioCopy()[req.Plan.DowngradeGroup]; !ok {
			common.ApiErrorT(c, "Downgrade group does not exist")
			return
		}
	}
	if err := req.Plan.ValidatePromotion(); err != nil {
		common.ApiError(c, err)
		return
	}
	if _, err := req.Plan.EffectiveBillingRatio(); err != nil {
		common.ApiError(c, err)
		return
	}
	groups, groupErr := model.NormalizeSubscriptionGroups(req.Plan.AllowedGroups)
	if groupErr != nil {
		common.ApiError(c, groupErr)
		return
	}
	req.Plan.AllowedGroups = groups
	if err := req.Plan.ValidateGroupBillingRules(); err != nil {
		common.ApiError(c, err)
		return
	}
	req.Plan.PurchaseUnitValue = nil
	req.Plan.PurchaseBalanceUnitPrice = nil
	req.Plan.PurchaseUnitValueStatus = ""
	req.Plan.QuotaResetPeriod = model.NormalizeResetPeriod(req.Plan.QuotaResetPeriod)
	if req.Plan.QuotaResetPeriod == model.SubscriptionResetCustom && req.Plan.QuotaResetCustomSeconds <= 0 {
		common.ApiErrorT(c, "Custom reset cycle must be greater than 0 seconds")
		return
	}
	enabled := req.Plan.Enabled
	err := model.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&req.Plan).Error; err != nil {
			return err
		}
		// GORM's default:true tag replaces a zero bool during creation. Honor
		// an explicitly disabled draft before the transaction is visible.
		if !enabled {
			if err := tx.Model(&req.Plan).UpdateColumn("enabled", false).Error; err != nil {
				return err
			}
			req.Plan.Enabled = false
		}
		return nil
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	model.InvalidateSubscriptionPlanCache(req.Plan.Id)
	common.ApiSuccess(c, req.Plan)
}

func AdminUpdateSubscriptionPlan(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}

	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 {
		common.ApiErrorT(c, "Invalid ID")
		return
	}
	var req AdminUpsertSubscriptionPlanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if strings.TrimSpace(req.Plan.Title) == "" {
		common.ApiErrorT(c, "Subscription plan title cannot be empty")
		return
	}
	if req.Plan.PriceAmount < 0 {
		common.ApiErrorT(c, "Price cannot be negative")
		return
	}
	if req.Plan.PriceAmount > 9999 {
		common.ApiErrorT(c, "Price cannot exceed 9999")
		return
	}
	if req.Plan.PriceCNY <= 0 {
		common.ApiErrorMsg(c, "人民币价格必须大于0")
		return
	}
	if req.Plan.PriceCNY > 999999 {
		common.ApiErrorMsg(c, "人民币价格不能超过999999")
		return
	}
	req.Plan.Id = id
	if req.Plan.Currency == "" {
		req.Plan.Currency = "USD"
	}
	req.Plan.Currency = "USD"
	if req.Plan.DurationUnit == "" {
		req.Plan.DurationUnit = model.SubscriptionDurationMonth
	}
	if req.Plan.DurationValue <= 0 && req.Plan.DurationUnit != model.SubscriptionDurationCustom {
		req.Plan.DurationValue = 1
	}
	if req.Plan.SalesLimit < 0 || req.Plan.SalesLimit > 2147483647 {
		common.ApiErrorT(c, "Sales limit must be an integer between 0 and 2147483647")
		return
	}
	if err := req.Plan.ValidateFreezeCards(); err != nil {
		common.ApiError(c, err)
		return
	}
	if err := req.Plan.ValidateLotteryDraws(); err != nil {
		common.ApiError(c, err)
		return
	}
	if req.Plan.DisplaySoldCount < 0 || req.Plan.DisplaySoldCount > 2147483647 {
		common.ApiErrorT(c, "Display sold count must be an integer between 0 and 2147483647")
		return
	}
	if req.Plan.MaxPurchasePerUser < 0 {
		common.ApiErrorT(c, "Purchase limit cannot be negative")
		return
	}
	if req.Plan.TotalAmount < 0 {
		common.ApiErrorT(c, "Total quota cannot be negative")
		return
	}
	req.Plan.UpgradeGroup = strings.TrimSpace(req.Plan.UpgradeGroup)
	if req.Plan.UpgradeGroup != "" {
		if _, ok := ratio_setting.GetGroupRatioCopy()[req.Plan.UpgradeGroup]; !ok {
			common.ApiErrorT(c, "Upgrade group does not exist")
			return
		}
	}
	req.Plan.DowngradeGroup = strings.TrimSpace(req.Plan.DowngradeGroup)
	if req.Plan.DowngradeGroup != "" {
		if _, ok := ratio_setting.GetGroupRatioCopy()[req.Plan.DowngradeGroup]; !ok {
			common.ApiErrorT(c, "Downgrade group does not exist")
			return
		}
	}
	if err := req.Plan.ValidatePromotion(); err != nil {
		common.ApiError(c, err)
		return
	}
	if _, err := req.Plan.EffectiveBillingRatio(); err != nil {
		common.ApiError(c, err)
		return
	}
	groups, groupErr := model.NormalizeSubscriptionGroups(req.Plan.AllowedGroups)
	if groupErr != nil {
		common.ApiError(c, groupErr)
		return
	}
	req.Plan.AllowedGroups = groups
	if err := req.Plan.ValidateGroupBillingRules(); err != nil {
		common.ApiError(c, err)
		return
	}
	req.Plan.PurchaseUnitValue = nil
	req.Plan.PurchaseBalanceUnitPrice = nil
	req.Plan.PurchaseUnitValueStatus = ""
	req.Plan.QuotaResetPeriod = model.NormalizeResetPeriod(req.Plan.QuotaResetPeriod)
	if req.Plan.QuotaResetPeriod == model.SubscriptionResetCustom && req.Plan.QuotaResetCustomSeconds <= 0 {
		common.ApiErrorT(c, "Custom reset cycle must be greater than 0 seconds")
		return
	}

	err := model.DB.Transaction(func(tx *gorm.DB) error {
		if err := model.ValidateSubscriptionSalesLimitTx(tx, id, req.Plan.SalesLimit, req.Plan.DisplaySoldCount, req.Plan.LimitedSale); err != nil {
			return err
		}
		if err := model.SnapshotLegacySubscriptionPlanTx(tx, id); err != nil {
			return err
		}
		// Older clients do not send this field. They must not erase an existing
		// wallet rule and silently restore a cheaper plan rate. An explicit {}
		// remains the administrator's way to clear the relation.
		if req.Plan.GroupBillingRules == nil {
			var current model.SubscriptionPlan
			if err := tx.First(&current, id).Error; err != nil {
				return err
			}
			req.Plan.GroupBillingRules = current.GroupBillingRules
			if err := req.Plan.ValidateGroupBillingRules(); err != nil {
				return err
			}
		}
		// Map updates need the serialized TEXT value, rather than a SQL slice.
		groupsJSON, err := common.Marshal(req.Plan.AllowedGroups)
		if err != nil {
			return err
		}
		rulesJSON, err := common.Marshal(req.Plan.GroupBillingRules)
		if err != nil {
			return err
		}
		// update plan (allow zero values updates with map)
		updateMap := map[string]any{
			"title":                      req.Plan.Title,
			"subtitle":                   req.Plan.Subtitle,
			"price_amount":               req.Plan.PriceAmount,
			"price_cny":                  req.Plan.PriceCNY,
			"discount_rate":              req.Plan.DiscountRate,
			"minimum_effective_ratio":    req.Plan.MinimumEffectiveRatio,
			"discount_starts_at":         req.Plan.DiscountStartsAt,
			"discount_ends_at":           req.Plan.DiscountEndsAt,
			"currency":                   req.Plan.Currency,
			"duration_unit":              req.Plan.DurationUnit,
			"duration_value":             req.Plan.DurationValue,
			"custom_seconds":             req.Plan.CustomSeconds,
			"enabled":                    req.Plan.Enabled,
			"sort_order":                 req.Plan.SortOrder,
			"stripe_price_id":            req.Plan.StripePriceId,
			"creem_product_id":           req.Plan.CreemProductId,
			"waffo_pancake_product_id":   req.Plan.WaffoPancakeProductId,
			"max_purchase_per_user":      req.Plan.MaxPurchasePerUser,
			"sales_limit":                req.Plan.SalesLimit,
			"limited_sale":               req.Plan.LimitedSale,
			"allowed_groups":             string(groupsJSON),
			"group_billing_rules":        string(rulesJSON),
			"billing_ratio":              req.Plan.BillingRatio,
			"total_amount":               req.Plan.TotalAmount,
			"upgrade_group":              req.Plan.UpgradeGroup,
			"downgrade_group":            req.Plan.DowngradeGroup,
			"quota_reset_period":         req.Plan.QuotaResetPeriod,
			"quota_reset_custom_seconds": req.Plan.QuotaResetCustomSeconds,
			"starts_at":                  req.Plan.StartsAt,
			"expires_at":                 req.Plan.ExpiresAt,
			"display_sold_count":         req.Plan.DisplaySoldCount,
			"freeze_cards":               req.Plan.FreezeCards,
			"lottery_draws":              req.Plan.LotteryDraws,
			"updated_at":                 common.GetTimestamp(),
		}
		if req.Plan.AllowBalancePay != nil {
			updateMap["allow_balance_pay"] = *req.Plan.AllowBalancePay
		}
		if req.Plan.AllowWalletOverflow != nil {
			updateMap["allow_wallet_overflow"] = *req.Plan.AllowWalletOverflow
		}
		if err := tx.Model(&model.SubscriptionPlan{}).Where("id = ?", id).Updates(updateMap).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	model.InvalidateSubscriptionPlanCache(id)
	common.ApiSuccess(c, nil)
}

type AdminUpdateSubscriptionPlanStatusRequest struct {
	Enabled *bool `json:"enabled"`
}

func AdminUpdateSubscriptionPlanStatus(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}

	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 {
		common.ApiErrorT(c, "Invalid ID")
		return
	}
	var req AdminUpdateSubscriptionPlanStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Enabled == nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if err := model.DB.Model(&model.SubscriptionPlan{}).Where("id = ?", id).Update("enabled", *req.Enabled).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	model.InvalidateSubscriptionPlanCache(id)
	common.ApiSuccess(c, nil)
}

type AdminBindSubscriptionRequest struct {
	UserId int `json:"user_id"`
	PlanId int `json:"plan_id"`
}

func AdminBindSubscription(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}

	var req AdminBindSubscriptionRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.UserId <= 0 || req.PlanId <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	msg, err := model.AdminBindSubscription(req.UserId, req.PlanId, "")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	subscriptionChangeSuccess(c, msg)
}

// subscriptionChangeSuccess replies to an admin subscription change. notice
// tells the admin how the user's group changes, when it does.
func subscriptionChangeSuccess(c *gin.Context, notice *common.Message) {
	if notice == nil {
		common.ApiSuccess(c, nil)
		return
	}
	data := notice.Fields()
	data["message"] = notice.Error()
	common.ApiSuccess(c, data)
}

// ---- Admin: user subscription management ----

func AdminListUserSubscriptions(c *gin.Context) {
	userId, _ := strconv.Atoi(c.Param("id"))
	if userId <= 0 {
		common.ApiErrorT(c, "Invalid user ID")
		return
	}
	subs, err := model.GetAllUserSubscriptions(userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, subs)
}

type AdminCreateUserSubscriptionRequest struct {
	PlanId int `json:"plan_id"`
}

type AdminResetSubscriptionRequest struct {
	PlanId           int   `json:"plan_id"`
	AdvanceResetTime *bool `json:"advance_reset_time"`
}

func resolveAdvanceResetTime(value *bool) bool {
	if value == nil {
		return true
	}
	return *value
}

func recordSubscriptionResetUserLogs(c *gin.Context, result *model.SubscriptionResetResult, adminInfo *model.AuditAdminInfo) {
	if result == nil || result.ResetCount == 0 {
		return
	}
	const action = "subscription.user_quota_reset"
	params := map[string]any{"plan_id": result.PlanId, "plan_title": result.PlanTitle}
	operation := model.AuditOperation{Action: action, Params: params}
	content := auditContentEN(action, params)
	for _, userId := range result.AffectedUserIds {
		model.RecordLogWithAdminInfo(userId, model.LogTypeManage, content, adminInfo, &operation, c)
	}
}

// AdminCreateUserSubscription creates a new user subscription from a plan (no payment).
func AdminCreateUserSubscription(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}

	userId, _ := strconv.Atoi(c.Param("id"))
	if userId <= 0 {
		common.ApiErrorT(c, "Invalid user ID")
		return
	}
	var req AdminCreateUserSubscriptionRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.PlanId <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	msg, err := model.AdminBindSubscription(userId, req.PlanId, "")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	subscriptionChangeSuccess(c, msg)
}

func AdminResetUserSubscriptionsByPlan(c *gin.Context) {
	userId, _ := strconv.Atoi(c.Param("id"))
	if userId <= 0 {
		common.ApiErrorT(c, "Invalid user ID")
		return
	}
	var req AdminResetSubscriptionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if req.PlanId <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	advanceResetTime := resolveAdvanceResetTime(req.AdvanceResetTime)
	result, err := model.AdminResetUserSubscriptionsByPlan(userId, req.PlanId, advanceResetTime)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordSubscriptionResetUserLogs(c, result, auditOperatorInfo(c))
	recordManageAuditFor(c, userId, "subscription.user_plan_reset", map[string]any{
		"target_user_id":     userId,
		"plan_id":            result.PlanId,
		"plan_title":         result.PlanTitle,
		"reset_count":        result.ResetCount,
		"user_count":         result.UserCount,
		"advance_reset_time": result.AdvanceResetTime,
	})
	common.ApiSuccess(c, result)
}

func AdminResetPlanSubscriptions(c *gin.Context) {
	planId, _ := strconv.Atoi(c.Param("id"))
	if planId <= 0 {
		common.ApiErrorT(c, "Invalid ID")
		return
	}
	var req AdminResetSubscriptionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	advanceResetTime := resolveAdvanceResetTime(req.AdvanceResetTime)
	result, err := model.AdminResetPlanSubscriptions(planId, advanceResetTime)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordSubscriptionResetUserLogs(c, result, auditOperatorInfo(c))
	common.SysLog(common.LogText("admin reset subscription plan %d quota: reset_count=%d user_count=%d advance_reset_time=%t",
		result.PlanId, result.ResetCount, result.UserCount, result.AdvanceResetTime))
	recordManageAudit(c, "subscription.plan_reset", map[string]any{
		"plan_id":            result.PlanId,
		"plan_title":         result.PlanTitle,
		"reset_count":        result.ResetCount,
		"user_count":         result.UserCount,
		"advance_reset_time": result.AdvanceResetTime,
	})
	common.ApiSuccess(c, result)
}

// AdminInvalidateUserSubscription cancels a user subscription immediately.
func AdminInvalidateUserSubscription(c *gin.Context) {
	subId, _ := strconv.Atoi(c.Param("id"))
	if subId <= 0 {
		common.ApiErrorT(c, "Invalid subscription ID")
		return
	}
	msg, err := model.AdminInvalidateUserSubscription(subId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	subscriptionChangeSuccess(c, msg)
}

// AdminDeleteUserSubscription hard-deletes a user subscription.
func AdminDeleteUserSubscription(c *gin.Context) {
	subId, _ := strconv.Atoi(c.Param("id"))
	if subId <= 0 {
		common.ApiErrorT(c, "Invalid subscription ID")
		return
	}
	msg, err := model.AdminDeleteUserSubscription(subId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	subscriptionChangeSuccess(c, msg)
}

func FreezeSubscriptionOrder(c *gin.Context) {
	var req struct {
		SubscriptionIDs []int `json:"subscription_ids" binding:"required,min=1,dive,gt=0"`
		UseFreezeCard   bool  `json:"use_freeze_card"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.SubscriptionIDs) > model.MaxSubscriptionOrderQuantity {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
		return
	}
	userID := c.GetInt("id")
	if err := model.FreezeSubscriptionOrder(userID, c.Param("trade_no"), req.SubscriptionIDs, req.UseFreezeCard); err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordLog(userID, model.LogTypeSystem, common.NewMessage("Subscription freeze state updated: subscription {{id}}, status {{status}}", map[string]any{"id": req.SubscriptionIDs, "status": "frozen"}))
	common.ApiSuccess(c, nil)
}
