package model

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/cachex"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/samber/hot"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// Subscription duration units
const (
	SubscriptionDurationYear   = "year"
	SubscriptionDurationMonth  = "month"
	SubscriptionDurationDay    = "day"
	SubscriptionDurationHour   = "hour"
	SubscriptionDurationCustom = "custom"
)

// Subscription quota reset period
const (
	SubscriptionResetNever   = "never"
	SubscriptionResetDaily   = "daily"
	SubscriptionResetWeekly  = "weekly"
	SubscriptionResetMonthly = "monthly"
	SubscriptionResetCustom  = "custom"
)

const (
	SubscriptionPaymentMethodAlipay = "alipay"
)

var (
	ErrSubscriptionOrderNotFound      = errors.New("subscription order not found")
	ErrSubscriptionOrderStatusInvalid = errors.New("subscription order status invalid")
)

const (
	subscriptionPlanCacheNamespace     = "new-api:subscription_plan:v1"
	subscriptionPlanInfoCacheNamespace = "new-api:subscription_plan_info:v1"
)

var (
	subscriptionPlanCacheOnce     sync.Once
	subscriptionPlanInfoCacheOnce sync.Once

	subscriptionPlanCache     *cachex.HybridCache[SubscriptionPlan]
	subscriptionPlanInfoCache *cachex.HybridCache[SubscriptionPlanInfo]
)

func subscriptionPlanCacheTTL() time.Duration {
	ttlSeconds := common.GetEnvOrDefault("SUBSCRIPTION_PLAN_CACHE_TTL", 300)
	if ttlSeconds <= 0 {
		ttlSeconds = 300
	}
	return time.Duration(ttlSeconds) * time.Second
}

func subscriptionPlanInfoCacheTTL() time.Duration {
	ttlSeconds := common.GetEnvOrDefault("SUBSCRIPTION_PLAN_INFO_CACHE_TTL", 120)
	if ttlSeconds <= 0 {
		ttlSeconds = 120
	}
	return time.Duration(ttlSeconds) * time.Second
}

func subscriptionPlanCacheCapacity() int {
	capacity := common.GetEnvOrDefault("SUBSCRIPTION_PLAN_CACHE_CAP", 5000)
	if capacity <= 0 {
		capacity = 5000
	}
	return capacity
}

func subscriptionPlanInfoCacheCapacity() int {
	capacity := common.GetEnvOrDefault("SUBSCRIPTION_PLAN_INFO_CACHE_CAP", 10000)
	if capacity <= 0 {
		capacity = 10000
	}
	return capacity
}

func getSubscriptionPlanCache() *cachex.HybridCache[SubscriptionPlan] {
	subscriptionPlanCacheOnce.Do(func() {
		ttl := subscriptionPlanCacheTTL()
		subscriptionPlanCache = cachex.NewHybridCache[SubscriptionPlan](cachex.HybridCacheConfig[SubscriptionPlan]{
			Namespace: cachex.Namespace(subscriptionPlanCacheNamespace),
			Redis:     common.RDB,
			RedisEnabled: func() bool {
				return common.RedisEnabled && common.RDB != nil
			},
			RedisCodec: cachex.JSONCodec[SubscriptionPlan]{},
			Memory: func() *hot.HotCache[string, SubscriptionPlan] {
				return hot.NewHotCache[string, SubscriptionPlan](hot.LRU, subscriptionPlanCacheCapacity()).
					WithTTL(ttl).
					WithJanitor().
					Build()
			},
		})
	})
	return subscriptionPlanCache
}

func getSubscriptionPlanInfoCache() *cachex.HybridCache[SubscriptionPlanInfo] {
	subscriptionPlanInfoCacheOnce.Do(func() {
		ttl := subscriptionPlanInfoCacheTTL()
		subscriptionPlanInfoCache = cachex.NewHybridCache[SubscriptionPlanInfo](cachex.HybridCacheConfig[SubscriptionPlanInfo]{
			Namespace: cachex.Namespace(subscriptionPlanInfoCacheNamespace),
			Redis:     common.RDB,
			RedisEnabled: func() bool {
				return common.RedisEnabled && common.RDB != nil
			},
			RedisCodec: cachex.JSONCodec[SubscriptionPlanInfo]{},
			Memory: func() *hot.HotCache[string, SubscriptionPlanInfo] {
				return hot.NewHotCache[string, SubscriptionPlanInfo](hot.LRU, subscriptionPlanInfoCacheCapacity()).
					WithTTL(ttl).
					WithJanitor().
					Build()
			},
		})
	})
	return subscriptionPlanInfoCache
}

func subscriptionPlanCacheKey(id int) string {
	if id <= 0 {
		return ""
	}
	return strconv.Itoa(id)
}

// InvalidateSubscriptionPlanCache drops a plan written on this node from the
// cache and tells the other nodes to drop their copies.
func InvalidateSubscriptionPlanCache(planId int) {
	if planId <= 0 {
		return
	}
	cache := getSubscriptionPlanCache()
	_, _ = cache.DeleteMany([]string{subscriptionPlanCacheKey(planId)})
	infoCache := getSubscriptionPlanInfoCache()
	_ = infoCache.Purge()
	BumpSyncTopic(SyncTopicSubscriptionPlans)
}

// PurgeSubscriptionPlanCache drops every cached plan, so the next reads load
// them from the database.
func PurgeSubscriptionPlanCache() error {
	if err := getSubscriptionPlanCache().Purge(); err != nil {
		return err
	}
	return getSubscriptionPlanInfoCache().Purge()
}

// Subscription plan
type SubscriptionPlan struct {
	Id int `json:"id"`

	// Bonus cards issued once per successful purchase, using the order snapshot.
	FreezeCards int `json:"freeze_cards" gorm:"type:int;not null;default:0"`
	// Bonus lottery draw chances issued once per successful purchase, using the order snapshot.
	LotteryDraws int `json:"lottery_draws" gorm:"type:int;not null;default:0"`

	Title    string `json:"title" gorm:"type:varchar(128);not null"`
	Subtitle string `json:"subtitle" gorm:"type:varchar(255);default:''"`

	// Display money amount (follow existing code style: float64 for money)
	PriceAmount float64 `json:"price_amount" gorm:"type:decimal(10,6);not null;default:0"`
	PriceCNY    float64 `json:"price_cny" gorm:"type:decimal(10,2);not null;default:0"`
	Currency    string  `json:"currency" gorm:"type:varchar(8);not null;default:'USD'"`

	// Promotion changes purchase prices only; quota and billing terms stay fixed.
	MinimumEffectiveRatio *float64 `json:"minimum_effective_ratio"`
	DiscountRate          *float64 `json:"discount_rate"`
	DiscountStartsAt      int64    `json:"discount_starts_at" gorm:"type:bigint;not null;default:0"`
	DiscountEndsAt        int64    `json:"discount_ends_at" gorm:"type:bigint;not null;default:0"`

	DurationUnit  string `json:"duration_unit" gorm:"type:varchar(16);not null;default:'month'"`
	DurationValue int    `json:"duration_value" gorm:"type:int;not null;default:1"`
	CustomSeconds int64  `json:"custom_seconds" gorm:"type:bigint;not null;default:0"`

	Enabled   bool `json:"enabled" gorm:"default:true"`
	SortOrder int  `json:"sort_order" gorm:"type:int;default:0"`

	AllowBalancePay *bool `json:"allow_balance_pay"`

	// Allow falling back to wallet balance after subscription quota is exhausted (empty = true)
	AllowWalletOverflow *bool `json:"allow_wallet_overflow"`

	StripePriceId         string `json:"stripe_price_id" gorm:"type:varchar(128);default:''"`
	CreemProductId        string `json:"creem_product_id" gorm:"type:varchar(128);default:''"`
	WaffoPancakeProductId string `json:"waffo_pancake_product_id" gorm:"type:varchar(128);default:''"`

	// Max purchases per user (0 = unlimited)
	MaxPurchasePerUser int `json:"max_purchase_per_user" gorm:"type:int;default:0"`
	// Lifetime stock cap; zero is unlimited unless LimitedSale is enabled.
	LimitedSale bool `json:"limited_sale" gorm:"not null;default:false"`
	SalesLimit  int  `json:"sales_limit" gorm:"type:int;not null;default:0"`

	// AllowedGroups matches the resolved API key group. Missing legacy values
	// use DefaultSubscriptionGroup, including purchased plan snapshots.
	AllowedGroups     []string          `json:"allowed_groups" gorm:"serializer:json;type:text"`
	GroupBillingRules map[string]string `json:"group_billing_rules" gorm:"serializer:json;type:text"`

	// Receipt-only fields: persisted inside PlanSnapshot, never catalog columns.
	PurchaseUnitValue        *float64 `json:"purchase_unit_value,omitempty" gorm:"-"`
	PurchaseBalanceUnitPrice *float64 `json:"purchase_balance_unit_price,omitempty" gorm:"-"`
	PurchaseUnitValueStatus  string   `json:"purchase_unit_value_status,omitempty" gorm:"-"`

	// Deprecated: retained for legacy snapshots and their billing-rate semantics.
	// Model-provider restrictions no longer control subscription eligibility.
	AllowedChannelTypes string `json:"allowed_channel_types" gorm:"type:varchar(512);default:''"`

	// BillingRatio applies to group-restricted plans. NULL preserves the legacy rate.
	BillingRatio *float64 `json:"billing_ratio"`

	// Upgrade user group after purchase (empty = no change)
	UpgradeGroup string `json:"upgrade_group" gorm:"type:varchar(64);default:''"`

	// Downgrade user group on expiry (empty = revert to the group held before purchase)
	DowngradeGroup string `json:"downgrade_group" gorm:"type:varchar(64);default:''"`

	// Total quota (amount in quota units, 0 = unlimited)
	TotalAmount int64 `json:"total_amount" gorm:"type:bigint;not null;default:0"`

	// Quota reset period for plan
	QuotaResetPeriod        string `json:"quota_reset_period" gorm:"type:varchar(16);default:'never'"`
	QuotaResetCustomSeconds int64  `json:"quota_reset_custom_seconds" gorm:"type:bigint;default:0"`

	// Sale window (Unix timestamps, 0 = no restriction)
	StartsAt  int64 `json:"starts_at"  gorm:"type:bigint;not null;default:0"`
	ExpiresAt int64 `json:"expires_at" gorm:"type:bigint;not null;default:0"`

	// Added to paid sales for display and limited stock; never creates an order.
	DisplaySoldCount int64 `json:"display_sold_count" gorm:"type:bigint;not null;default:0"`

	CreatedAt int64 `json:"created_at" gorm:"bigint"`
	UpdatedAt int64 `json:"updated_at" gorm:"bigint"`
}

// IsWithinSaleWindow reports whether the plan is currently purchasable.
func (p *SubscriptionPlan) IsWithinSaleWindow() bool {
	ok, _ := p.CheckSaleWindow()
	return ok
}

// SaleWindowStatus represents the current state of a plan's sale window.
type SaleWindowStatus int

const (
	SaleWindowOpen   SaleWindowStatus = iota // 正在销售
	SaleWindowNotYet                         // 未到开售时间
	SaleWindowEnded                          // 已过结束时间
)

// CheckSaleWindow reports whether the plan is currently purchasable.
// When not purchasable, it also returns the reason so the caller can produce a specific error message.
func (p *SubscriptionPlan) CheckSaleWindow() (bool, SaleWindowStatus) {
	now := time.Now().Unix()
	if p.StartsAt > 0 && now < p.StartsAt {
		return false, SaleWindowNotYet
	}
	if p.ExpiresAt > 0 && now >= p.ExpiresAt {
		return false, SaleWindowEnded
	}
	return true, SaleWindowOpen
}

func (p *SubscriptionPlan) BeforeCreate(tx *gorm.DB) error {
	now := common.GetTimestamp()
	p.CreatedAt = now
	p.UpdatedAt = now
	return nil
}

func (p *SubscriptionPlan) BeforeUpdate(tx *gorm.DB) error {
	p.UpdatedAt = common.GetTimestamp()
	return nil
}

func (p *SubscriptionPlan) NormalizeDefaults() {
	if p.AllowBalancePay == nil {
		p.AllowBalancePay = common.GetPointer(true)
	}
	if p.AllowWalletOverflow == nil {
		p.AllowWalletOverflow = common.GetPointer(true)
	}
}

// Subscription order (payment -> webhook -> create UserSubscription)
type SubscriptionOrder struct {
	PlanSnapshot string            `json:"-" gorm:"type:text"`
	QuotedPlan   *SubscriptionPlan `json:"-" gorm:"-"`
	Id           int               `json:"id"`
	UserId       int               `json:"user_id" gorm:"index"`
	PlanId       int               `json:"plan_id" gorm:"index"`
	Quantity     int               `json:"quantity" gorm:"type:int;not null;default:1"`
	Money        float64           `json:"money"`

	TradeNo         string `json:"trade_no" gorm:"unique;type:varchar(255);index"`
	PaymentMethod   string `json:"payment_method" gorm:"type:varchar(50)"`
	PaymentProvider string `json:"payment_provider" gorm:"type:varchar(50);default:''"`
	Status          string `json:"status"`
	CreateTime      int64  `json:"create_time"`
	CompleteTime    int64  `json:"complete_time"`

	ProviderPayload string `json:"provider_payload" gorm:"type:text"`
}

func (o *SubscriptionOrder) Insert() error {
	if o.CreateTime == 0 {
		o.CreateTime = common.GetTimestamp()
	}
	return DB.Transaction(o.insertTx)
}

func (o *SubscriptionOrder) insertTx(tx *gorm.DB) error {
	if o.Quantity == 0 { // Legacy internal callers create one subscription.
		o.Quantity = 1
	}
	plan, err := lockSubscriptionSalePlanTx(tx, o.PlanId)
	if err != nil {
		return err
	}
	if err := plan.ValidatePromotion(); err != nil {
		return err
	}
	quoteTime := common.GetTimestamp()
	if o.QuotedPlan != nil {
		if err := validateSubscriptionQuote(plan, o.QuotedPlan, quoteTime); err != nil {
			return err
		}
	}
	if !plan.Enabled {
		return common.NewMessage("Subscription plan is not enabled")
	}
	if ok, _ := plan.CheckSaleWindow(); !ok {
		return common.NewMessage("Subscription plan is outside its sale window")
	}
	if err := checkSubscriptionSaleCapacityTx(tx, plan, o.Quantity); err != nil {
		return err
	}
	quote := plan.PurchaseQuote(quoteTime)
	if quote.DiscountFactor(quoteTime) < 1 && (o.PaymentProvider == PaymentProviderStripe || o.PaymentProvider == PaymentProviderCreem) {
		return common.NewMessage("Scheduled discounts require a payment method with dynamic pricing")
	}
	unitPrice := o.Money
	if o.Quantity > 1 {
		unitPrice = quote.PriceAmount
		if (o.PaymentProvider == PaymentProviderEpay || o.PaymentProvider == PaymentProviderHupijiao) && quote.PriceCNY > 0 {
			unitPrice = quote.PriceCNY
		}
		total, err := quote.PurchaseTotal(unitPrice, o.Quantity)
		if err != nil || total != o.Money {
			return common.NewMessage("Subscription plan changed. Please refresh and try again.")
		}
	}
	if o.PaymentProvider == PaymentProviderChainUSDT {
		// Freeze the plan's CNY purchase value; a token quote and collision
		// increment are payment routing amounts, not entitlement value.
		quote.freezePurchaseUnitValue(PaymentProviderEpay, quote.PriceCNY)
	} else {
		quote.freezePurchaseUnitValue(o.PaymentProvider, unitPrice)
	}
	if err := quote.validatePurchaseGroupPricing(); err != nil {
		return err
	}
	o.PlanSnapshot, err = encodeSubscriptionPlan(&quote)
	if err != nil {
		return err
	}
	return tx.Create(o).Error
}

func (o *SubscriptionOrder) Update() error {
	return DB.Save(o).Error
}

func GetSubscriptionOrderByTradeNo(tradeNo string) *SubscriptionOrder {
	if tradeNo == "" {
		return nil
	}
	var order SubscriptionOrder
	if err := DB.Where("trade_no = ?", tradeNo).First(&order).Error; err != nil {
		return nil
	}
	return &order
}

// User subscription instance
type UserSubscription struct {
	SubscriptionOrderId int    `json:"-" gorm:"index;not null;default:0"`
	PlanSnapshot        string `json:"-" gorm:"type:text"`
	Id                  int    `json:"id"`
	UserId              int    `json:"user_id" gorm:"index;index:idx_user_sub_active,priority:1"`
	PlanId              int    `json:"plan_id" gorm:"index"`

	// Transactional receipt counters; spending is independent of the granting plan.
	FreezeCardsGranted int `json:"freeze_cards_granted" gorm:"type:int;not null;default:0"`
	FreezeCardsUsed    int `json:"freeze_cards_used" gorm:"type:int;not null;default:0"`

	AmountTotal int64 `json:"amount_total" gorm:"type:bigint;not null;default:0"`
	AmountUsed  int64 `json:"amount_used" gorm:"type:bigint;not null;default:0"`

	StartTime int64  `json:"start_time" gorm:"bigint"`
	EndTime   int64  `json:"end_time" gorm:"bigint;index;index:idx_user_sub_active,priority:3"`
	Status    string `json:"status" gorm:"type:varchar(32);index;index:idx_user_sub_active,priority:2"` // active/frozen/expired/cancelled
	FrozenAt  int64  `json:"frozen_at" gorm:"type:bigint;not null;default:0"`

	Source string `json:"source" gorm:"type:varchar(32);default:'order'"` // order/admin

	LastResetTime int64 `json:"last_reset_time" gorm:"type:bigint;default:0"`
	NextResetTime int64 `json:"next_reset_time" gorm:"type:bigint;default:0;index"`

	UpgradeGroup  string `json:"upgrade_group" gorm:"type:varchar(64);default:''"`
	PrevUserGroup string `json:"prev_user_group" gorm:"type:varchar(64);default:''"`

	// Downgrade target group on expiry (snapshot from plan; empty = revert to PrevUserGroup)
	DowngradeGroup string `json:"downgrade_group" gorm:"type:varchar(64);default:''"`

	// Whether wallet fallback is allowed after this subscription's quota is exhausted (snapshot from plan)
	AllowWalletOverflow bool `json:"allow_wallet_overflow"`

	// UserPriority is set by the user to control deduction order (higher = deducted first).
	UserPriority int `json:"user_priority" gorm:"not null;default:0"`

	CreatedAt int64 `json:"created_at" gorm:"bigint"`
	UpdatedAt int64 `json:"updated_at" gorm:"bigint"`
}

func (s *UserSubscription) BeforeCreate(tx *gorm.DB) error {
	now := common.GetTimestamp()
	s.CreatedAt = now
	s.UpdatedAt = now
	return nil
}

func (s *UserSubscription) BeforeUpdate(tx *gorm.DB) error {
	s.UpdatedAt = common.GetTimestamp()
	return nil
}

type SubscriptionSummary struct {
	Subscription             *UserSubscription `json:"subscription"`
	PlanTitle                string            `json:"plan_title,omitempty"`
	Plan                     *SubscriptionPlan `json:"-"`
	AllowedGroups            []string          `json:"allowed_groups"`
	GroupBillingRules        map[string]string `json:"group_billing_rules"`
	PurchaseUnitValue        *float64          `json:"purchase_unit_value,omitempty"`
	PurchaseUnitValueStatus  string            `json:"purchase_unit_value_status"`
	PurchaseBalanceUnitPrice *float64          `json:"purchase_balance_unit_price,omitempty"`
}

type SubscriptionResetResult struct {
	PlanId           int    `json:"plan_id"`
	MatchedCount     int    `json:"matched_count"`
	ResetCount       int    `json:"reset_count"`
	UserCount        int    `json:"user_count"`
	AdvanceResetTime bool   `json:"advance_reset_time"`
	PlanTitle        string `json:"-"`
	AffectedUserIds  []int  `json:"-"`
}

func calcPlanEndTime(start time.Time, plan *SubscriptionPlan) (int64, error) {
	if plan == nil {
		return 0, errors.New("plan is nil")
	}
	if plan.DurationValue <= 0 && plan.DurationUnit != SubscriptionDurationCustom {
		return 0, errors.New("duration_value must be > 0")
	}
	switch plan.DurationUnit {
	case SubscriptionDurationYear:
		return start.AddDate(plan.DurationValue, 0, 0).Unix(), nil
	case SubscriptionDurationMonth:
		return start.AddDate(0, plan.DurationValue, 0).Unix(), nil
	case SubscriptionDurationDay:
		return start.Add(time.Duration(plan.DurationValue) * 24 * time.Hour).Unix(), nil
	case SubscriptionDurationHour:
		return start.Add(time.Duration(plan.DurationValue) * time.Hour).Unix(), nil
	case SubscriptionDurationCustom:
		if plan.CustomSeconds <= 0 {
			return 0, errors.New("custom_seconds must be > 0")
		}
		return start.Add(time.Duration(plan.CustomSeconds) * time.Second).Unix(), nil
	default:
		return 0, fmt.Errorf("invalid duration_unit: %s", plan.DurationUnit)
	}
}

func NormalizeResetPeriod(period string) string {
	switch strings.TrimSpace(period) {
	case SubscriptionResetDaily, SubscriptionResetWeekly, SubscriptionResetMonthly, SubscriptionResetCustom:
		return strings.TrimSpace(period)
	default:
		return SubscriptionResetNever
	}
}

func calcNextResetTime(base time.Time, plan *SubscriptionPlan, endUnix int64) int64 {
	if plan == nil {
		return 0
	}
	period := NormalizeResetPeriod(plan.QuotaResetPeriod)
	if period == SubscriptionResetNever {
		return 0
	}
	var next time.Time
	switch period {
	case SubscriptionResetDaily:
		next = time.Date(base.Year(), base.Month(), base.Day(), 0, 0, 0, 0, base.Location()).
			AddDate(0, 0, 1)
	case SubscriptionResetWeekly:
		// Align to next Monday 00:00
		weekday := int(base.Weekday()) // Sunday=0
		// Convert to Monday=1..Sunday=7
		if weekday == 0 {
			weekday = 7
		}
		daysUntil := 8 - weekday
		next = time.Date(base.Year(), base.Month(), base.Day(), 0, 0, 0, 0, base.Location()).
			AddDate(0, 0, daysUntil)
	case SubscriptionResetMonthly:
		// Align to first day of next month 00:00
		next = time.Date(base.Year(), base.Month(), 1, 0, 0, 0, 0, base.Location()).
			AddDate(0, 1, 0)
	case SubscriptionResetCustom:
		if plan.QuotaResetCustomSeconds <= 0 {
			return 0
		}
		next = base.Add(time.Duration(plan.QuotaResetCustomSeconds) * time.Second)
	default:
		return 0
	}
	if endUnix > 0 && next.Unix() > endUnix {
		return 0
	}
	return next.Unix()
}

func GetSubscriptionPlanById(id int) (*SubscriptionPlan, error) {
	return getSubscriptionPlanByIdTx(nil, id)
}

func getSubscriptionPlanByIdTx(tx *gorm.DB, id int) (*SubscriptionPlan, error) {
	if id <= 0 {
		return nil, errors.New("invalid plan id")
	}
	key := subscriptionPlanCacheKey(id)
	if key != "" {
		if cached, found, err := getSubscriptionPlanCache().Get(key); err == nil && found {
			cached.NormalizeDefaults()
			return &cached, nil
		}
	}
	var plan SubscriptionPlan
	query := DB
	if tx != nil {
		query = tx
	}
	if err := query.Where("id = ?", id).First(&plan).Error; err != nil {
		return nil, err
	}
	plan.NormalizeDefaults()
	_ = getSubscriptionPlanCache().SetWithTTL(key, plan, subscriptionPlanCacheTTL())
	return &plan, nil
}

func CountUserSubscriptionsByPlan(userId int, planId int) (int64, error) {
	if userId <= 0 || planId <= 0 {
		return 0, errors.New("invalid userId or planId")
	}
	var count int64
	if err := DB.Model(&UserSubscription{}).
		Where("user_id = ? AND plan_id = ?", userId, planId).
		Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

func getUserGroupByIdTx(tx *gorm.DB, userId int) (string, error) {
	if userId <= 0 {
		return "", errors.New("invalid userId")
	}
	if tx == nil {
		tx = DB
	}
	var group string
	if err := lockForUpdate(tx).Model(&User{}).Where("id = ?", userId).Select(commonGroupCol).Find(&group).Error; err != nil {
		return "", err
	}
	return group, nil
}

func downgradeUserGroupForSubscriptionTx(tx *gorm.DB, sub *UserSubscription, now int64) (string, error) {
	if tx == nil || sub == nil {
		return "", errors.New("invalid downgrade args")
	}
	downgradeGroup := strings.TrimSpace(sub.DowngradeGroup)
	upgradeGroup := strings.TrimSpace(sub.UpgradeGroup)
	// Nothing to do if neither an explicit downgrade target nor an upgrade snapshot exists.
	if downgradeGroup == "" && upgradeGroup == "" {
		return "", nil
	}
	currentGroup, err := getUserGroupByIdTx(tx, sub.UserId)
	if err != nil {
		return "", err
	}
	// If another active upgraded subscription exists, keep the current group.
	var activeSub UserSubscription
	activeQuery := tx.Where("user_id = ? AND status = ? AND end_time > ? AND id <> ? AND upgrade_group <> ''",
		sub.UserId, "active", now, sub.Id).
		Order("end_time desc, id desc").
		Limit(1).
		Find(&activeSub)
	if activeQuery.Error == nil && activeQuery.RowsAffected > 0 {
		return "", nil
	}
	// Determine the downgrade target: an explicit downgrade group takes precedence,
	// otherwise revert to the group held before purchase (legacy behavior).
	target := downgradeGroup
	if target == "" {
		// Legacy behavior: only revert when the subscription actually elevated the user.
		if currentGroup != upgradeGroup {
			return "", nil
		}
		target = strings.TrimSpace(sub.PrevUserGroup)
	}
	if target == "" || target == currentGroup {
		return "", nil
	}
	if err := tx.Model(&User{}).Where("id = ?", sub.UserId).
		Update("group", target).Error; err != nil {
		return "", err
	}
	return target, nil
}

// GrantLotterySubscriptionTx grants a subscription prize with source="lottery"
// (counted as 0 cash-equivalent consumption) inside the caller's transaction.
// Deduplicates by the draw record's idempotency key.
func GrantLotterySubscriptionTx(tx *gorm.DB, userId int, planId int, idempotencyKey string) (*UserSubscription, error) {
	if tx == nil {
		return nil, errors.New("tx is nil")
	}
	if userId <= 0 || planId <= 0 {
		return nil, errors.New("invalid userId or planId")
	}
	if strings.TrimSpace(idempotencyKey) != "" {
		var existing LotteryDrawRecord
		if err := tx.Where("idempotency_key = ? AND fulfillment_ref <> ''", idempotencyKey).First(&existing).Error; err == nil {
			if subIdStr, ok := strings.CutPrefix(existing.FulfillmentRef, "subscription:"); ok {
				var existingSub UserSubscription
				if err := tx.First(&existingSub, subIdStr).Error; err == nil {
					return &existingSub, nil
				}
			}
		}
	}
	var plan SubscriptionPlan
	if err := tx.First(&plan, planId).Error; err != nil {
		return nil, err
	}
	return grantSubscriptionsTx(tx, userId, &plan, "lottery", 0, 1)
}

// CreateUserSubscriptionFromPlanTx creates one UserSubscription from a plan.
func CreateUserSubscriptionFromPlanTx(tx *gorm.DB, userId int, plan *SubscriptionPlan, source string) (*UserSubscription, error) {
	return grantSubscriptionsTx(tx, userId, plan, source, 0, 1)
}

// Each copy has independent quota and freeze state but shares a purchase
// snapshot, start time and pre-upgrade group. Return the first for cache updates.
func grantSubscriptionsTx(tx *gorm.DB, userId int, plan *SubscriptionPlan, source string, orderId, quantity int) (*UserSubscription, error) {
	if tx == nil {
		return nil, errors.New("tx is nil")
	}
	if plan == nil || plan.Id == 0 {
		return nil, errors.New("invalid plan")
	}
	if userId <= 0 {
		return nil, errors.New("invalid user id")
	}
	if err := plan.ValidateFreezeCards(); err != nil {
		return nil, err
	}
	if err := plan.ValidateLotteryDraws(); err != nil {
		return nil, err
	}
	if err := plan.ValidatePurchaseQuantity(quantity); err != nil {
		return nil, err
	}
	if source != "lottery" && plan.MaxPurchasePerUser > 0 {
		var count int64
		if err := tx.Model(&UserSubscription{}).
			Where("user_id = ? AND plan_id = ?", userId, plan.Id).
			Count(&count).Error; err != nil {
			return nil, err
		}
		if count >= int64(plan.MaxPurchasePerUser) {
			return nil, common.NewMessage("Purchase limit for this plan has been reached")
		}
	}
	nowUnix := getDBTimestampTx(tx)
	now := time.Unix(nowUnix, 0)
	endUnix, err := calcPlanEndTime(now, plan)
	if err != nil {
		return nil, err
	}
	resetBase := now
	nextReset := calcNextResetTime(resetBase, plan, endUnix)
	lastReset := int64(0)
	if nextReset > 0 {
		lastReset = now.Unix()
	}
	upgradeGroup := strings.TrimSpace(plan.UpgradeGroup)
	prevGroup := ""
	if upgradeGroup != "" {
		currentGroup, err := getUserGroupByIdTx(tx, userId)
		if err != nil {
			return nil, err
		}
		if currentGroup != upgradeGroup {
			prevGroup = currentGroup
			if err := tx.Model(&User{}).Where("id = ?", userId).
				Update("group", upgradeGroup).Error; err != nil {
				return nil, err
			}
		}
	}
	allowWalletOverflow := true
	if plan.AllowWalletOverflow != nil {
		allowWalletOverflow = *plan.AllowWalletOverflow
	}
	snapshotPlan := *plan
	if source == "admin" || source == "lottery" {
		snapshotPlan.PurchaseUnitValue = nil
		snapshotPlan.PurchaseBalanceUnitPrice = nil
		snapshotPlan.PurchaseUnitValueStatus = "gift"
	}
	snapshot, err := encodeSubscriptionPlan(&snapshotPlan)
	if err != nil {
		return nil, err
	}
	sub := &UserSubscription{
		SubscriptionOrderId: orderId,
		PlanSnapshot:        snapshot,
		UserId:              userId,
		PlanId:              plan.Id,
		AmountTotal:         plan.TotalAmount,
		AmountUsed:          0,
		StartTime:           now.Unix(),
		EndTime:             endUnix,
		Status:              "active",
		Source:              source,
		LastResetTime:       lastReset,
		NextResetTime:       nextReset,
		UpgradeGroup:        upgradeGroup,
		PrevUserGroup:       prevGroup,
		DowngradeGroup:      strings.TrimSpace(plan.DowngradeGroup),
		AllowWalletOverflow: allowWalletOverflow,
		CreatedAt:           common.GetTimestamp(),
		UpdatedAt:           common.GetTimestamp(),
	}
	// Both purchases and admin grants issue the configured cards in the same
	// transaction as the subscription. Wallet top-ups never use this path.
	if plan.FreezeCards > 0 && (source == "order" || source == "hupijiao" || source == PaymentMethodBalance || source == "admin") {
		cards := plan.FreezeCards * quantity
		result := tx.Model(&User{}).Where("id = ? AND freeze_cards <= ?", userId, math.MaxInt32-cards).
			UpdateColumn("freeze_cards", gorm.Expr("freeze_cards + ?", cards))
		if result.Error != nil {
			return nil, result.Error
		}
		if result.RowsAffected != 1 {
			return nil, errors.New("冻结卡数量超出有效范围或用户不存在")
		}
		sub.FreezeCardsGranted = plan.FreezeCards
	}
	subs := make([]UserSubscription, quantity)
	for i := range subs {
		subs[i] = *sub
	}
	if err := tx.CreateInBatches(&subs, 25).Error; err != nil {
		return nil, err
	}
	// Grant per-plan bonus lottery draws for externally paid subscription orders only.
	// Balance purchases, lottery-won, and admin-bound subscriptions never grant extra draws.
	if plan.LotteryDraws > 0 && orderId > 0 && (source == "order" || source == "hupijiao") {
		GrantPlanBonusDrawsTx(tx, userId, plan.Id, plan.Title, orderId, quantity, plan.LotteryDraws*quantity, nowUnix)
	}
	if orderId > 0 {
		queueCustomerEventTx(tx, userId, strconv.Itoa(orderId), WalletCreditEmailSnapshot{
			Kind: EmailSubscriptionPurchased, PlanTitle: plan.Title, PlanID: plan.Id,
			Quantity: quantity, GrantedAt: nowUnix, ExpiresAt: endUnix,
		})
	}
	return &subs[0], nil
}

func refreshSubscriptionUserGroupCache(userId int, operation string) {
	if err := RefreshUserGroupCache(userId); err != nil {
		common.SysError(common.LogText("failed to refresh user group cache after %s for user %d: %v", operation, userId, err))
	}
}

// CompleteSubscriptionOrder issues each purchased copy once from the saved plan.
// expectedPaymentProvider guards against cross-gateway callback attacks (empty skips the check).
// actualPaymentMethod updates the order's PaymentMethod to reflect the real payment type used (empty skips update).
// Gateways that report the number of paid units must match the locked order.
func CompleteSubscriptionOrder(tradeNo string, providerPayload string, expectedPaymentProvider string, actualPaymentMethod string, paidQuantity ...int) error {
	if tradeNo == "" {
		return errors.New("tradeNo is empty")
	}
	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}
	var logUserId int
	var logPlanTitle string
	var logMoney float64
	var logPaymentMethod string
	var upgradeGroup string
	closedPayment := false
	var orderInfo SubscriptionOrder
	if err := DB.Select("plan_id", "status", "payment_provider", "plan_snapshot", "trade_no").Where("trade_no = ?", tradeNo).First(&orderInfo).Error; err != nil {
		return ErrSubscriptionOrderNotFound
	}
	if expectedPaymentProvider != "" && orderInfo.PaymentProvider != expectedPaymentProvider {
		return ErrPaymentMethodMismatch
	}
	if orderInfo.Status == common.TopUpStatusSuccess {
		return nil
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		// All sales paths acquire the plan before order/user locks. Completion
		// converts an existing reservation; it must not reserve a second place.
		plan, err := lockSubscriptionOrderPlanTx(tx, &orderInfo)
		if err != nil {
			return err
		}
		var order SubscriptionOrder
		if err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(&order).Error; err != nil {
			return ErrSubscriptionOrderNotFound
		}
		if expectedPaymentProvider != "" && order.PaymentProvider != expectedPaymentProvider {
			return ErrPaymentMethodMismatch
		}
		if order.Status == common.TopUpStatusSuccess {
			return nil
		}
		if len(paidQuantity) > 0 && paidQuantity[0] != order.Quantity {
			return common.NewMessage("Invalid subscription quantity")
		}
		closed, err := rejectClosedSubscriptionPaymentTx(tx, &order, order.Money, providerPayload)
		if err != nil {
			return err
		}
		if closed {
			closedPayment = true
			return nil
		}
		plan, err = subscriptionPlanFromSnapshot(order.PlanSnapshot, plan)
		if err != nil {
			return err
		}
		// 锁定用户行：并发完成同一用户的不同订单（包括多实例部署下）时，
		// 使 CreateUserSubscriptionFromPlanTx 的 MaxPurchasePerUser 检查按用户串行。
		var userRow User
		if err := lockForUpdate(tx).Select("id").Where("id = ?", order.UserId).First(&userRow).Error; err != nil {
			return err
		}
		subscription, err := grantSubscriptionsTx(tx, order.UserId, plan, "order", order.Id, order.Quantity)
		if err != nil {
			return err
		}
		if subscription.PrevUserGroup != "" {
			upgradeGroup = strings.TrimSpace(subscription.UpgradeGroup)
		}
		if err := upsertSubscriptionTopUpTx(tx, &order); err != nil {
			return err
		}
		order.Status = common.TopUpStatusSuccess
		order.CompleteTime = common.GetTimestamp()
		if providerPayload != "" {
			order.ProviderPayload = providerPayload
		}
		if actualPaymentMethod != "" && order.PaymentMethod != actualPaymentMethod {
			order.PaymentMethod = actualPaymentMethod
		}
		if err := tx.Save(&order).Error; err != nil {
			return err
		}
		// Per-plan lottery_draws takes precedence over the global subscription order bonus rule.
		if order.PaymentProvider != PaymentProviderBalance && order.Money > 0 && plan.LotteryDraws <= 0 {
			GrantOrderBonusDrawsTx(tx, order.UserId, "subscription", order.TradeNo, ComputeSubscriptionOrderAmountCNY(&order), order.CompleteTime)
		}
		logUserId = order.UserId
		logPlanTitle = plan.Title
		logMoney = order.Money
		logPaymentMethod = order.PaymentMethod
		return nil
	})
	if err == nil && closedPayment {
		common.SysError(fmt.Sprintf("PAYMENT_REVIEW_REQUIRED provider=%s trade_no=%s: closed subscription received a payment; no entitlement issued", expectedPaymentProvider, tradeNo))
		return ErrSubscriptionPaymentClosed
	}
	if err != nil {
		return err
	}
	if upgradeGroup != "" && logUserId > 0 {
		refreshSubscriptionUserGroupCache(logUserId, common.LogText("subscription payment completion"))
	}
	if logUserId > 0 {
		RecordLog(logUserId, LogTypeTopup, common.NewMessage("Subscription purchased, plan: {{plan}}, payment amount: {{amount}}, payment method: {{method}}", map[string]any{
			"plan":   logPlanTitle,
			"amount": fmt.Sprintf("%.2f", logMoney),
			"method": logPaymentMethod,
		}))
	}
	return nil
}

func upsertSubscriptionTopUpTx(tx *gorm.DB, order *SubscriptionOrder) error {
	if tx == nil || order == nil {
		return errors.New("invalid subscription order")
	}
	now := common.GetTimestamp()
	var topup TopUp
	if err := tx.Where("trade_no = ?", order.TradeNo).First(&topup).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			topup = TopUp{
				UserId:          order.UserId,
				Amount:          0,
				Money:           order.Money,
				TradeNo:         order.TradeNo,
				PaymentMethod:   order.PaymentMethod,
				PaymentProvider: order.PaymentProvider,
				CreateTime:      order.CreateTime,
				CompleteTime:    now,
				Status:          common.TopUpStatusSuccess,
			}
			if err := tx.Create(&topup).Error; err != nil {
				return err
			}
			return creditPaymentReferralTx(tx, &topup)
		}
		return err
	}
	topup.Money = order.Money
	if topup.PaymentMethod == "" {
		topup.PaymentMethod = order.PaymentMethod
	} else if topup.PaymentMethod != order.PaymentMethod {
		return ErrPaymentMethodMismatch
	}
	if topup.PaymentProvider == "" {
		topup.PaymentProvider = order.PaymentProvider
	} else if order.PaymentProvider != "" && topup.PaymentProvider != order.PaymentProvider {
		return ErrPaymentMethodMismatch
	}
	if topup.CreateTime == 0 {
		topup.CreateTime = order.CreateTime
	}
	topup.CompleteTime = now
	topup.Status = common.TopUpStatusSuccess
	if err := tx.Save(&topup).Error; err != nil {
		return err
	}
	return creditPaymentReferralTx(tx, &topup)
}

func ExpireSubscriptionOrder(tradeNo string, expectedPaymentProvider string) error {
	if tradeNo == "" {
		return errors.New("tradeNo is empty")
	}
	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}
	var info SubscriptionOrder
	if err := DB.Select("plan_id").Where("trade_no = ?", tradeNo).First(&info).Error; err != nil {
		return ErrSubscriptionOrderNotFound
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if _, err := lockSubscriptionSalePlanTx(tx, info.PlanId); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var order SubscriptionOrder
		if err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(&order).Error; err != nil {
			return ErrSubscriptionOrderNotFound
		}
		if expectedPaymentProvider != "" && order.PaymentProvider != expectedPaymentProvider {
			return ErrPaymentMethodMismatch
		}
		if order.Status != common.TopUpStatusPending {
			return nil
		}
		order.Status = common.TopUpStatusExpired
		order.CompleteTime = common.GetTimestamp()
		if err := tx.Save(&order).Error; err != nil {
			return err
		}
		return tx.Model(&TopUp{}).Where("trade_no = ? AND payment_provider = ? AND status = ?", tradeNo, order.PaymentProvider, common.TopUpStatusPending).Updates(map[string]any{"status": order.Status, "complete_time": order.CompleteTime}).Error
	})
}

func CancelSubscriptionOrder(tradeNo string, expectedPaymentProvider string) error {
	if tradeNo == "" {
		return errors.New("tradeNo is empty")
	}
	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}
	var info SubscriptionOrder
	if err := DB.Select("plan_id").Where("trade_no = ?", tradeNo).First(&info).Error; err != nil {
		return ErrSubscriptionOrderNotFound
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if _, err := lockSubscriptionSalePlanTx(tx, info.PlanId); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var order SubscriptionOrder
		if err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(&order).Error; err != nil {
			return ErrSubscriptionOrderNotFound
		}
		if expectedPaymentProvider != "" && order.PaymentProvider != expectedPaymentProvider {
			return ErrPaymentMethodMismatch
		}
		if order.Status != common.TopUpStatusPending {
			return nil
		}
		order.Status = common.TopUpStatusCanceled
		order.CompleteTime = common.GetTimestamp()
		if err := tx.Save(&order).Error; err != nil {
			return err
		}
		return tx.Model(&TopUp{}).Where("trade_no = ? AND payment_provider = ? AND status = ?", tradeNo, order.PaymentProvider, common.TopUpStatusPending).Updates(map[string]any{"status": order.Status, "complete_time": order.CompleteTime}).Error
	})
}

// Admin bind (no payment). Creates a UserSubscription from a plan.
func AdminBindSubscription(userId int, planId int, sourceNote string) (*common.Message, error) {
	if userId <= 0 || planId <= 0 {
		return nil, errors.New("invalid userId or planId")
	}
	var plan *SubscriptionPlan
	groupChanged := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		var err error
		plan, err = lockSubscriptionSalePlanTx(tx, planId)
		if err != nil {
			return err
		}
		// 与 CompleteSubscriptionOrder 一致：先锁用户行，再做购买次数检查。
		var userRow User
		if err := lockForUpdate(tx).Select("id").Where("id = ?", userId).First(&userRow).Error; err != nil {
			return err
		}
		subscription, err := CreateUserSubscriptionFromPlanTx(tx, userId, plan, "admin")
		if err == nil {
			groupChanged = subscription.PrevUserGroup != ""
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if groupChanged {
		refreshSubscriptionUserGroupCache(userId, common.LogText("admin subscription creation"))
		return common.NewMessage("User group will be upgraded to {{group}}", map[string]any{"group": plan.UpgradeGroup}), nil
	}
	return nil, nil
}

func calcSubscriptionBalanceQuota(priceAmount float64, quantity int) (int, error) {
	if priceAmount <= 0 {
		return 0, nil
	}
	if common.QuotaPerUnit <= 0 {
		return 0, common.NewMessage("Quota unit is misconfigured")
	}
	quota := decimal.NewFromFloat(priceAmount).
		Mul(decimal.NewFromFloat(common.QuotaPerUnit)).
		Ceil().Mul(decimal.NewFromInt(int64(quantity)))
	return common.WalletQuotaFromDecimalStrict(quota)
}

// PurchaseSubscriptionWithBalance creates a subscription by deducting the user's wallet quota.
func PurchaseSubscriptionWithBalance(userId int, planId int, expectedPrice ...*float64) error {
	var expected *float64
	if len(expectedPrice) > 0 {
		expected = expectedPrice[0]
	}
	_, err := PurchaseSubscriptionsWithBalance(userId, planId, 1, expected)
	return err
}

func PurchaseSubscriptionsWithBalance(userId, planId, quantity int, expectedPrice *float64) (string, error) {
	if userId <= 0 || planId <= 0 {
		return "", errors.New("invalid userId or planId")
	}

	var logPlanTitle string
	var order SubscriptionOrder
	var chargedQuota int
	var expiredGift bool
	var upgradeGroup string
	err := DB.Transaction(func(tx *gorm.DB) error {
		plan, err := lockSubscriptionSalePlanTx(tx, planId)
		if err != nil {
			return err
		}
		if err := plan.ValidatePromotion(); err != nil {
			return err
		}
		if !plan.Enabled {
			return common.NewMessage("Subscription plan is not enabled")
		}
		if plan.PriceAmount < 0 {
			return common.NewMessage("Price cannot be negative")
		}
		if plan.AllowBalancePay != nil && !*plan.AllowBalancePay {
			return common.NewMessage("This plan does not allow balance redemption")
		}
		if err := checkSubscriptionSaleCapacityTx(tx, plan, quantity); err != nil {
			return err
		}

		if ok, _ := plan.CheckSaleWindow(); !ok {
			return common.NewMessage("Subscription plan is outside its sale window")
		}
		quote := plan.PurchaseQuote(common.GetTimestamp())
		quote.freezePurchaseUnitValue(PaymentProviderBalance, quote.PriceAmount)
		if err := quote.validatePurchaseGroupPricing(); err != nil {
			return err
		}
		plan = &quote
		if err := plan.CheckExpectedPrice(expectedPrice, false); err != nil {
			return err
		}
		total, err := plan.PurchaseTotal(plan.PriceAmount, quantity)
		if err != nil {
			return err
		}
		requiredQuota, err := calcSubscriptionBalanceQuota(plan.PriceAmount, quantity)
		if err != nil {
			return err
		}

		var user User
		if err := lockForUpdate(tx).Where("id = ?", userId).First(&user).Error; err != nil {
			return err
		}
		if requiredQuota > 0 {
			ok, giftBlocked, expired, err := consumePaidWalletQuotaTx(tx, &user, requiredQuota)
			if err != nil {
				return err
			}
			if !ok {
				if giftBlocked {
					return common.NewMessage("Insufficient paid balance; gift balance cannot be used to purchase subscriptions")
				}
				return common.NewMessage("Insufficient balance")
			}
			expiredGift = expired
		}

		snapshot, err := encodeSubscriptionPlan(plan)
		if err != nil {
			return err
		}

		now := common.GetTimestamp()
		tradeNo := fmt.Sprintf("SUBBALUSR%dNO%s%d", userId, common.GetRandomString(6), time.Now().UnixNano())
		order = SubscriptionOrder{
			PlanSnapshot:    snapshot,
			Quantity:        quantity,
			UserId:          userId,
			PlanId:          plan.Id,
			Money:           total,
			TradeNo:         tradeNo,
			PaymentMethod:   PaymentMethodBalance,
			PaymentProvider: PaymentProviderBalance,
			Status:          common.TopUpStatusSuccess,
			CreateTime:      now,
			CompleteTime:    now,
			ProviderPayload: fmt.Sprintf("charged_quota=%d", requiredQuota),
		}
		if err := tx.Create(&order).Error; err != nil {
			return err
		}

		subscription, err := grantSubscriptionsTx(tx, userId, plan, PaymentMethodBalance, order.Id, quantity)
		if err != nil {
			return err
		}
		logPlanTitle = plan.Title
		chargedQuota = requiredQuota
		if subscription.PrevUserGroup != "" {
			upgradeGroup = strings.TrimSpace(subscription.UpgradeGroup)
		}
		return nil
	})
	if err != nil {
		return "", err
	}

	if expiredGift {
		if err := invalidateUserCache(userId); err != nil {
			common.SysLog(common.LogText("failed to invalidate user cache after subscription balance purchase: %s", err.Error()))
		}
		if logErr := FlushGiftQuotaLogsForUser(userId, 100); logErr != nil {
			common.SysError(common.LogText("failed to write gift quota log: %s", logErr))
		}
	} else if chargedQuota > 0 {
		if err := cacheDecrUserQuota(userId, int64(chargedQuota)); err != nil {
			common.SysLog(common.LogText("failed to decrease user quota cache after subscription balance purchase: %s", err.Error()))
		}
	}
	if upgradeGroup != "" {
		refreshSubscriptionUserGroupCache(userId, common.LogText("subscription balance purchase"))
	}
	RecordLog(userId, LogTypeTopup, common.NewMessage("Subscription purchased with balance, plan: {{plan}}, payment amount: {{amount}}, quota deducted: {{quota}}", map[string]any{
		"plan":   logPlanTitle,
		"amount": fmt.Sprintf("%.2f", order.Money),
		"quota":  chargedQuota,
	}))
	return order.TradeNo, nil
}

// Exhaustion affects availability, not the stored status: a reset or refund
// can restore the quota of a still-active subscription.
const subscriptionHasQuotaSQL = "(amount_total <= 0 OR amount_used < amount_total)"

func (s *UserSubscription) hasRemainingQuota() bool {
	return s.AmountTotal <= 0 || s.AmountUsed < s.AmountTotal
}

// GetAllActiveUserSubscriptions lists the user's currently usable subscriptions.
func GetAllActiveUserSubscriptions(userId int) ([]SubscriptionSummary, error) {
	if userId <= 0 {
		return nil, errors.New("invalid userId")
	}
	now := common.GetTimestamp()
	var subs []UserSubscription
	err := DB.Where("user_id = ? AND status = ? AND end_time > ?", userId, "active", now).
		Where(subscriptionHasQuotaSQL).
		Order("end_time desc, id desc").
		Find(&subs).Error
	if err != nil {
		return nil, err
	}
	return buildSubscriptionSummaries(subs), nil
}

// HasActiveUserSubscription returns whether the user has any active subscription.
// This is a lightweight existence check to avoid heavy pre-consume transactions.
func HasActiveUserSubscription(userId int) (bool, error) {
	if userId <= 0 {
		return false, errors.New("invalid userId")
	}
	now := common.GetTimestamp()
	var count int64
	if err := DB.Model(&UserSubscription{}).
		Where("user_id = ? AND status = ? AND end_time > ?", userId, "active", now).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// UserActiveSubscriptionsAllowWalletOverflow returns whether wallet balance may be used
// after the user's subscription quota is exhausted. A single active subscription that
// disallows wallet overflow (allow_wallet_overflow = false) blocks the fallback.
func UserActiveSubscriptionsAllowWalletOverflow(userId int) (bool, error) {
	if userId <= 0 {
		return false, errors.New("invalid userId")
	}
	now := common.GetTimestamp()
	var strictCount int64
	if err := DB.Model(&UserSubscription{}).
		Where("user_id = ? AND status = ? AND end_time > ? AND allow_wallet_overflow = ?",
			userId, "active", now, false).
		Count(&strictCount).Error; err != nil {
		return false, err
	}
	return strictCount == 0, nil
}

// GetAllUserSubscriptions returns all subscriptions (active and expired) for a user.
func GetAllUserSubscriptions(userId int) ([]SubscriptionSummary, error) {
	if userId <= 0 {
		return nil, errors.New("invalid userId")
	}
	var subs []UserSubscription
	err := DB.Where("user_id = ?", userId).
		Order("end_time desc, id desc").
		Find(&subs).Error
	if err != nil {
		return nil, err
	}
	return buildSubscriptionSummaries(subs), nil
}

func buildSubscriptionSummaries(subs []UserSubscription) []SubscriptionSummary {
	return buildSubscriptionSummariesWithDB(DB, subs)
}

func buildSubscriptionSummariesWithDB(db *gorm.DB, subs []UserSubscription) []SubscriptionSummary {
	if len(subs) == 0 {
		return []SubscriptionSummary{}
	}
	if db == nil {
		db = DB
	}
	planIds := make([]int, 0, len(subs))
	seen := make(map[int]struct{}, len(subs))
	for _, sub := range subs {
		if _, ok := seen[sub.PlanId]; ok {
			continue
		}
		seen[sub.PlanId] = struct{}{}
		planIds = append(planIds, sub.PlanId)
	}
	planMap := make(map[int]SubscriptionPlan, len(planIds))
	if len(planIds) > 0 {
		var plans []SubscriptionPlan
		if err := db.Where("id IN ?", planIds).Find(&plans).Error; err == nil {
			for _, plan := range plans {
				planMap[plan.Id] = plan
			}
		}
	}
	result := make([]SubscriptionSummary, 0, len(subs))
	for _, sub := range subs {
		subCopy := sub
		planCopy, hasPlan := planMap[sub.PlanId]
		var plan *SubscriptionPlan
		if hasPlan {
			plan = &planCopy
		}
		if snapshotPlan, err := subscriptionPlanFromSnapshot(sub.PlanSnapshot, plan); err == nil && snapshotPlan != nil {
			plan = snapshotPlan
		}
		summary := SubscriptionSummary{Subscription: &subCopy, Plan: plan}
		if plan != nil {
			summary.PlanTitle = plan.Title
			summary.AllowedGroups = plan.EffectiveAllowedGroups()
		}
		value, status := sub.purchasedUnitValue(db)
		summary.PurchaseUnitValueStatus = status
		if status == "valid" {
			summary.PurchaseUnitValue = &value
		}
		if sub.PlanSnapshot != "" && plan != nil {
			summary.GroupBillingRules = plan.GroupBillingRules
			summary.PurchaseBalanceUnitPrice = plan.PurchaseBalanceUnitPrice
		}
		result = append(result, summary)
	}
	return result
}

// GetInactiveUserSubscriptionsPaginated lists expired, cancelled and exhausted
// subscriptions. A paused subscription with quota stays in the frozen list.
func GetInactiveUserSubscriptionsPaginated(userId int, pageInfo *common.PageInfo) ([]SubscriptionSummary, int64, error) {
	if userId <= 0 {
		return nil, 0, errors.New("invalid userId")
	}
	now := common.GetTimestamp()
	query := DB.Model(&UserSubscription{}).
		Where("user_id = ?", userId).
		Where("NOT ((status = ? OR (status = ? AND end_time > ?)) AND "+subscriptionHasQuotaSQL+")", "frozen", "active", now)

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []SubscriptionSummary{}, 0, nil
	}

	var subs []UserSubscription
	err := query.Order("end_time desc, id desc").
		Offset(pageInfo.GetStartIdx()).
		Limit(pageInfo.GetPageSize()).
		Find(&subs).Error
	if err != nil {
		return nil, 0, err
	}
	return buildSubscriptionSummaries(subs), total, nil
}

// AdminInvalidateUserSubscription marks a user subscription as cancelled and ends it immediately.
func AdminInvalidateUserSubscription(userSubscriptionId int) (*common.Message, error) {
	if userSubscriptionId <= 0 {
		return nil, errors.New("invalid userSubscriptionId")
	}
	now := common.GetTimestamp()
	cacheGroup := ""
	downgradeGroup := ""
	var userId int
	err := DB.Transaction(func(tx *gorm.DB) error {
		var sub UserSubscription
		if err := lockForUpdate(tx).
			Where("id = ?", userSubscriptionId).First(&sub).Error; err != nil {
			return err
		}
		userId = sub.UserId
		if err := tx.Model(&sub).Updates(map[string]any{
			"status":     "cancelled",
			"end_time":   now,
			"updated_at": now,
		}).Error; err != nil {
			return err
		}
		target, err := downgradeUserGroupForSubscriptionTx(tx, &sub, now)
		if err != nil {
			return err
		}
		if target != "" {
			cacheGroup = target
			downgradeGroup = target
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if cacheGroup != "" && userId > 0 {
		refreshSubscriptionUserGroupCache(userId, common.LogText("admin subscription update"))
	}
	if downgradeGroup != "" {
		return common.NewMessage("User group will be reverted to {{group}}", map[string]any{"group": downgradeGroup}), nil
	}
	return nil, nil
}

// AdminDeleteUserSubscription hard-deletes a user subscription.
func AdminDeleteUserSubscription(userSubscriptionId int) (*common.Message, error) {
	if userSubscriptionId <= 0 {
		return nil, errors.New("invalid userSubscriptionId")
	}
	now := common.GetTimestamp()
	cacheGroup := ""
	downgradeGroup := ""
	var userId int
	err := DB.Transaction(func(tx *gorm.DB) error {
		var sub UserSubscription
		if err := lockForUpdate(tx).
			Where("id = ?", userSubscriptionId).First(&sub).Error; err != nil {
			return err
		}
		userId = sub.UserId
		target, err := downgradeUserGroupForSubscriptionTx(tx, &sub, now)
		if err != nil {
			return err
		}
		if target != "" {
			cacheGroup = target
			downgradeGroup = target
		}
		if err := tx.Where("id = ?", userSubscriptionId).Delete(&UserSubscription{}).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if cacheGroup != "" && userId > 0 {
		refreshSubscriptionUserGroupCache(userId, common.LogText("admin subscription deletion"))
	}
	if downgradeGroup != "" {
		return common.NewMessage("User group will be reverted to {{group}}", map[string]any{"group": downgradeGroup}), nil
	}
	return nil, nil
}

func resetUserSubscriptionTx(tx *gorm.DB, sub *UserSubscription, plan *SubscriptionPlan, now int64, advanceResetTime bool) error {
	if tx == nil || sub == nil || plan == nil {
		return errors.New("invalid reset args")
	}
	purchasedPlan, err := subscriptionPlanFromSnapshot(sub.PlanSnapshot, plan)
	if err != nil {
		return err
	}
	plan = purchasedPlan
	sub.AmountUsed = 0
	if advanceResetTime {
		nextReset := calcNextResetTime(time.Unix(now, 0), plan, sub.EndTime)
		sub.NextResetTime = nextReset
		if nextReset > 0 {
			sub.LastResetTime = now
		} else {
			sub.LastResetTime = 0
		}
	}
	return tx.Save(sub).Error
}

func buildSubscriptionResetResult(plan *SubscriptionPlan, subs []UserSubscription, advanceResetTime bool) *SubscriptionResetResult {
	userIds := make([]int, 0, len(subs))
	seenUsers := make(map[int]struct{}, len(subs))
	for _, sub := range subs {
		if _, ok := seenUsers[sub.UserId]; ok {
			continue
		}
		seenUsers[sub.UserId] = struct{}{}
		userIds = append(userIds, sub.UserId)
	}
	return &SubscriptionResetResult{
		PlanId:           plan.Id,
		MatchedCount:     len(subs),
		ResetCount:       len(subs),
		UserCount:        len(userIds),
		AdvanceResetTime: advanceResetTime,
		PlanTitle:        plan.Title,
		AffectedUserIds:  userIds,
	}
}

func adminResetUserSubscriptionsByPlanTx(tx *gorm.DB, userId int, plan *SubscriptionPlan, now int64, advanceResetTime bool) (*SubscriptionResetResult, error) {
	if tx == nil || plan == nil {
		return nil, errors.New("invalid reset args")
	}
	var subs []UserSubscription
	if err := lockForUpdate(tx).
		Where("user_id = ? AND plan_id = ? AND status = ? AND end_time > ?", userId, plan.Id, "active", now).
		Order("end_time asc, id asc").
		Find(&subs).Error; err != nil {
		return nil, err
	}
	if len(subs) == 0 {
		return nil, common.NewMessage("This user has no active subscription to this plan")
	}
	for i := range subs {
		if err := resetUserSubscriptionTx(tx, &subs[i], plan, now, advanceResetTime); err != nil {
			return nil, err
		}
	}
	return buildSubscriptionResetResult(plan, subs, advanceResetTime), nil
}

func adminResetPlanSubscriptionsTx(tx *gorm.DB, plan *SubscriptionPlan, now int64, advanceResetTime bool) (*SubscriptionResetResult, error) {
	if tx == nil || plan == nil {
		return nil, errors.New("invalid reset args")
	}
	var subs []UserSubscription
	if err := lockForUpdate(tx).
		Where("plan_id = ? AND status = ? AND end_time > ?", plan.Id, "active", now).
		Order("user_id asc, end_time asc, id asc").
		Find(&subs).Error; err != nil {
		return nil, err
	}
	for i := range subs {
		if err := resetUserSubscriptionTx(tx, &subs[i], plan, now, advanceResetTime); err != nil {
			return nil, err
		}
	}
	return buildSubscriptionResetResult(plan, subs, advanceResetTime), nil
}

func AdminResetUserSubscriptionsByPlan(userId int, planId int, advanceResetTime bool) (*SubscriptionResetResult, error) {
	if userId <= 0 || planId <= 0 {
		return nil, errors.New("invalid userId or planId")
	}
	var result *SubscriptionResetResult
	now := GetDBTimestamp()
	err := DB.Transaction(func(tx *gorm.DB) error {
		plan, err := getSubscriptionResetPlanTx(tx, planId, userId)
		if err != nil {
			return err
		}
		result, err = adminResetUserSubscriptionsByPlanTx(tx, userId, plan, now, advanceResetTime)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func AdminResetPlanSubscriptions(planId int, advanceResetTime bool) (*SubscriptionResetResult, error) {
	if planId <= 0 {
		return nil, errors.New("invalid planId")
	}
	var result *SubscriptionResetResult
	now := GetDBTimestamp()
	err := DB.Transaction(func(tx *gorm.DB) error {
		plan, err := getSubscriptionResetPlanTx(tx, planId, 0)
		if err != nil {
			return err
		}
		result, err = adminResetPlanSubscriptionsTx(tx, plan, now, advanceResetTime)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

type SubscriptionPreConsumeResult struct {
	PurchaseBalanceUnitPrice *float64
	GroupBillingRules        map[string]string
	GroupRates               map[string]float64
	GroupBillingRule         string
	PurchaseUnitValue        *float64
	AllowedGroups            []string
	UsePlanRatio             bool
	BillingRatio             float64
	UserSubscriptionId       int
	PreConsumed              int64
	AmountTotal              int64
	AmountUsedBefore         int64
	AmountUsedAfter          int64
}

// ExpireDueSubscriptions marks expired subscriptions and handles group downgrade.
func ExpireDueSubscriptions(limit int) (int, error) {
	if limit <= 0 {
		limit = 200
	}
	now := GetDBTimestamp()
	var subs []UserSubscription
	if err := DB.Where("status = ? AND end_time > 0 AND end_time <= ?", "active", now).
		Order("end_time asc, id asc").
		Limit(limit).
		Find(&subs).Error; err != nil {
		return 0, err
	}
	if len(subs) == 0 {
		return 0, nil
	}
	expiredCount := 0
	userIds := make(map[int]struct{}, len(subs))
	for _, sub := range subs {
		if sub.UserId > 0 {
			userIds[sub.UserId] = struct{}{}
		}
	}
	for userId := range userIds {
		cacheGroup := ""
		err := DB.Transaction(func(tx *gorm.DB) error {
			// The update covers all due copies for this user, including any
			// outside the discovery batch. Only notify recent transitions.
			var ending []UserSubscription
			if err := lockForUpdate(tx).Where("user_id = ? AND status = ? AND end_time > ? AND end_time <= ?", userId, "active", now-noticeMaxLag, now).Find(&ending).Error; err != nil {
				return err
			}
			res := tx.Model(&UserSubscription{}).
				Where("user_id = ? AND status = ? AND end_time > 0 AND end_time <= ?", userId, "active", now).
				Updates(map[string]any{
					"status":     "expired",
					"updated_at": common.GetTimestamp(),
				})
			if res.Error != nil {
				return res.Error
			}
			expiredCount += int(res.RowsAffected)
			for i := range ending {
				sub := &ending[i]
				queueCustomerEventTx(tx, userId, subscriptionNoticeKey(sub, sub.EndTime), subscriptionNotice(tx, EmailSubscriptionExpired, sub))
			}

			// If there's an active upgraded subscription, keep current group.
			var activeSub UserSubscription
			activeQuery := tx.Where("user_id = ? AND status = ? AND end_time > ? AND upgrade_group <> ''",
				userId, "active", now).
				Order("end_time desc, id desc").
				Limit(1).
				Find(&activeSub)
			if activeQuery.Error == nil && activeQuery.RowsAffected > 0 {
				return nil
			}

			// Find the most recently expired subscription that defines a group transition
			// (an explicit downgrade target or an upgrade snapshot to revert).
			var lastExpired UserSubscription
			expiredQuery := tx.Where("user_id = ? AND status = ? AND (downgrade_group <> '' OR upgrade_group <> '')",
				userId, "expired").
				Order("end_time desc, id desc").
				Limit(1).
				Find(&lastExpired)
			if expiredQuery.Error != nil || expiredQuery.RowsAffected == 0 {
				return nil
			}
			currentGroup, err := getUserGroupByIdTx(tx, userId)
			if err != nil {
				return err
			}
			// An explicit downgrade group takes precedence; otherwise revert to the
			// group held before purchase (legacy behavior, only when the subscription
			// actually elevated the user).
			target := strings.TrimSpace(lastExpired.DowngradeGroup)
			if target == "" {
				upgradeGroup := strings.TrimSpace(lastExpired.UpgradeGroup)
				prevGroup := strings.TrimSpace(lastExpired.PrevUserGroup)
				if upgradeGroup == "" || prevGroup == "" {
					return nil
				}
				if currentGroup != upgradeGroup {
					return nil
				}
				target = prevGroup
			}
			if target == "" || target == currentGroup {
				return nil
			}
			if err := tx.Model(&User{}).Where("id = ?", userId).
				Update("group", target).Error; err != nil {
				return err
			}
			cacheGroup = target
			return nil
		})
		if err != nil {
			return expiredCount, err
		}
		if cacheGroup != "" {
			refreshSubscriptionUserGroupCache(userId, common.LogText("subscription expiration"))
		}
	}
	return expiredCount, nil
}

// SubscriptionPreConsumeRecord stores idempotent pre-consume operations per request.
type SubscriptionPreConsumeRecord struct {
	PurchaseBalanceUnitPrice *float64 `json:"purchase_balance_unit_price"`
	Id                       int      `json:"id"`
	RequestId                string   `json:"request_id" gorm:"type:varchar(64);uniqueIndex"`
	UserId                   int      `json:"user_id" gorm:"index"`
	UserSubscriptionId       int      `json:"user_subscription_id" gorm:"index"`
	PreConsumed              int64    `json:"pre_consumed" gorm:"type:bigint;not null;default:0"`
	// NULL is an older reservation; zero marks a new reservation using the API group.
	BillingRatio      *float64           `json:"billing_ratio"`
	UsingGroup        string             `json:"using_group" gorm:"type:varchar(128)"`
	GroupBillingRule  string             `json:"group_billing_rule" gorm:"type:varchar(16)"`
	GroupRates        map[string]float64 `json:"group_rates" gorm:"serializer:json;type:text"`
	PurchaseUnitValue *float64           `json:"purchase_unit_value"`
	Status            string             `json:"status" gorm:"type:varchar(32);index"` // reserved/settled/refunded; legacy consumed
	CreatedAt         int64              `json:"created_at" gorm:"bigint"`
	UpdatedAt         int64              `json:"updated_at" gorm:"bigint;index"`
}

func (r *SubscriptionPreConsumeRecord) BeforeCreate(tx *gorm.DB) error {
	now := common.GetTimestamp()
	r.CreatedAt = now
	r.UpdatedAt = now
	return nil
}

func (r *SubscriptionPreConsumeRecord) BeforeUpdate(tx *gorm.DB) error {
	r.UpdatedAt = common.GetTimestamp()
	return nil
}

func maybeResetUserSubscriptionWithPlanTx(tx *gorm.DB, sub *UserSubscription, plan *SubscriptionPlan, now int64) error {
	if tx == nil || sub == nil || plan == nil {
		return errors.New("invalid reset args")
	}
	if sub.Status == "frozen" {
		return nil
	}
	if sub.NextResetTime > 0 && sub.NextResetTime > now {
		return nil
	}
	if NormalizeResetPeriod(plan.QuotaResetPeriod) == SubscriptionResetNever {
		return nil
	}
	baseUnix := sub.LastResetTime
	if baseUnix <= 0 {
		baseUnix = sub.StartTime
	}
	base := time.Unix(baseUnix, 0)
	// A frozen subscription can resume with a postponed reset deadline that
	// no longer falls on the usual calendar boundary. Honor that persisted
	// deadline for the first reset, then calculate subsequent periods.
	next := sub.NextResetTime
	if next <= 0 {
		next = calcNextResetTime(base, plan, sub.EndTime)
	}
	advanced := false
	for next > 0 && next <= now {
		advanced = true
		base = time.Unix(next, 0)
		next = calcNextResetTime(base, plan, sub.EndTime)
	}
	if !advanced {
		if sub.NextResetTime == 0 && next > 0 {
			sub.NextResetTime = next
			sub.LastResetTime = base.Unix()
			return tx.Save(sub).Error
		}
		return nil
	}
	sub.AmountUsed = 0
	sub.LastResetTime = base.Unix()
	sub.NextResetTime = next
	if err := tx.Save(sub).Error; err != nil {
		return err
	}
	if sub.AmountTotal > 0 && sub.EndTime > now && sub.LastResetTime > now-noticeMaxLag {
		queueCustomerEventTx(tx, sub.UserId, subscriptionNoticeKey(sub, sub.LastResetTime), WalletCreditEmailSnapshot{
			Kind: EmailSubscriptionReset, PlanID: sub.PlanId, PlanTitle: plan.Title, GrantedAt: sub.LastResetTime,
		})
	}
	return nil
}

// PreConsumeUserSubscription pre-consumes from any active subscription total quota.
// Plans are matched against the resolved API key group.
// The last argument is retained for compatibility and is intentionally ignored.
func PreConsumeUserSubscription(requestId string, userId int, usingGroup string, quotaType int, amount int64, _ int) (*SubscriptionPreConsumeResult, error) {
	if amount <= 0 {
		return nil, errors.New("amount must be > 0")
	}
	return PreConsumeUserSubscriptionWithGroupQuota(requestId, userId, usingGroup, amount, amount)
}

// PreConsumeUserSubscriptionWithGroupQuota selects and reserves in one transaction.
// Restricted plans apply their configured ratio; unrestricted plans retain the group discount.
func PreConsumeUserSubscriptionWithGroupQuota(requestId string, userId int, usingGroup string, groupAmount, unitAmount int64) (*SubscriptionPreConsumeResult, error) {
	if unitAmount <= 0 {
		return nil, errors.New("unit amount must be positive")
	}
	return PreConsumeUserSubscriptionWithPricing(requestId, userId, usingGroup, groupAmount, float64(unitAmount), false)
}

// PreConsumeUserSubscriptionWithPricing applies the selected plan ratio before quota rounding.
func PreConsumeUserSubscriptionWithPricing(requestId string, userId int, usingGroup string, groupAmount int64, quotaBeforeGroup float64, roundQuota bool, pricing ...SubscriptionPricingContext) (*SubscriptionPreConsumeResult, error) {
	if userId <= 0 {
		return nil, errors.New("invalid userId")
	}
	if strings.TrimSpace(requestId) == "" {
		return nil, errors.New("requestId is empty")
	}
	if groupAmount < 0 || quotaBeforeGroup < 0 || math.IsNaN(quotaBeforeGroup) || math.IsInf(quotaBeforeGroup, 0) {
		return nil, errors.New("subscription reservation amounts must be finite and non-negative")
	}
	now := GetDBTimestamp()

	returnValue := &SubscriptionPreConsumeResult{}

	err := DB.Transaction(func(tx *gorm.DB) error {
		var existing SubscriptionPreConsumeRecord
		query := tx.Where("request_id = ?", requestId).Limit(1).Find(&existing)
		if query.Error != nil {
			return query.Error
		}
		if query.RowsAffected > 0 {
			if existing.Status == "refunded" {
				return errors.New("subscription pre-consume already refunded")
			}
			var sub UserSubscription
			if err := tx.Where("id = ?", existing.UserSubscriptionId).First(&sub).Error; err != nil {
				return err
			}
			plan, err := getUserSubscriptionPlanTx(tx, &sub)
			if err != nil {
				return err
			}
			if sub.UserId != userId || !plan.AllowsGroup(usingGroup) {
				return errors.New("subscription group mismatch")
			}
			if existing.UsingGroup != "" && existing.UsingGroup != usingGroup {
				return errors.New("subscription reservation group mismatch")
			}
			reservationGroups, err := subscriptionReservationGroups(plan, &existing, usingGroup)
			if err != nil {
				return err
			}
			returnValue.UsePlanRatio = plan.UsesPlanBillingRatio()
			returnValue.BillingRatio = 1
			if existing.BillingRatio != nil {
				returnValue.UsePlanRatio = *existing.BillingRatio > 0 || existing.GroupBillingRule == SubscriptionGroupBillingWallet
				returnValue.BillingRatio = *existing.BillingRatio
			}
			returnValue.GroupBillingRules = plan.GroupBillingRules
			returnValue.GroupRates = existing.GroupRates
			returnValue.GroupBillingRule = existing.GroupBillingRule
			returnValue.PurchaseUnitValue = existing.PurchaseUnitValue
			returnValue.PurchaseBalanceUnitPrice = existing.PurchaseBalanceUnitPrice
			returnValue.AllowedGroups = reservationGroups
			returnValue.UserSubscriptionId = sub.Id
			returnValue.PreConsumed = existing.PreConsumed
			returnValue.AmountTotal = sub.AmountTotal
			returnValue.AmountUsedBefore = sub.AmountUsed
			returnValue.AmountUsedAfter = sub.AmountUsed
			return nil
		}

		var subs []UserSubscription
		if err := lockForUpdate(tx).
			Where("user_id = ? AND status = ? AND end_time > ?", userId, "active", now).
			Order("user_priority desc, end_time asc, id asc").
			Find(&subs).Error; err != nil {
			return err
		}
		if len(subs) == 0 {
			return errors.New("no active subscription")
		}
		for _, candidate := range subs {
			sub := candidate
			plan, err := getUserSubscriptionPlanTx(tx, &sub)
			if err != nil {
				return err
			}
			if !plan.AllowsGroup(usingGroup) {
				common.SysLog(fmt.Sprintf("billing_audit event=subscription_skipped request_id=%q user_id=%d group=%q subscription_id=%d plan_id=%d reason=group_mismatch", requestId, userId, usingGroup, sub.Id, plan.Id))
				continue
			}
			if err := maybeResetUserSubscriptionWithPlanTx(tx, &sub, plan, now); err != nil {
				return err
			}
			walletRatio := ratio_setting.GetGroupRatio(usingGroup)
			if len(pricing) > 0 {
				walletRatio = pricing[0].WalletGroupRatio
			}
			// Missing purchase snapshots cannot acquire new wallet rules from today's catalog.
			if sub.PlanSnapshot == "" && len(plan.GroupBillingRules) > 0 {
				continue
			}
			billingRatio, usePlanRatio, rateErr := plan.subscriptionGroupRate(&sub, usingGroup, walletRatio, tx)
			if rateErr != nil {
				common.SysLog(fmt.Sprintf("billing_audit event=subscription_skipped request_id=%q subscription_id=%d reason=pricing_unavailable", requestId, sub.Id))
				continue
			}
			var groupRates map[string]float64
			if len(plan.GroupBillingRules) > 0 {
				groupRates = make(map[string]float64)
				for _, group := range plan.EffectiveAllowedGroups() {
					resolved := ratio_setting.GetGroupRatio(group)
					if len(pricing) > 0 {
						if special, ok := ratio_setting.GetGroupGroupRatio(pricing[0].UserGroup, group); ok {
							resolved = special
						}
					}
					if group == usingGroup {
						resolved = walletRatio
					}
					rate, useRate, err := plan.subscriptionGroupRate(&sub, group, resolved, tx)
					if err == nil && useRate {
						groupRates[group] = rate
					}
				}
			}
			amount := groupAmount
			if usePlanRatio {
				quota := quotaBeforeGroup * billingRatio
				convert := common.QuotaFromFloatStrict
				if roundQuota {
					convert = common.QuotaRoundStrict
				}
				reserved, err := convert(quota)
				if err != nil {
					return err
				}
				// An explicit zero group price is free, never a one-quota charge.
				amount = int64(reserved)
				if billingRatio > 0 && quotaBeforeGroup > 0 {
					amount = int64(max(reserved, 1))
				}
			}
			returnValue.GroupBillingRules = plan.GroupBillingRules
			returnValue.GroupRates = groupRates
			returnValue.GroupBillingRule = plan.GroupBillingRules[usingGroup]
			if value, status := sub.purchasedUnitValue(tx); status == "valid" {
				returnValue.PurchaseUnitValue = &value
				returnValue.PurchaseBalanceUnitPrice = plan.PurchaseBalanceUnitPrice
			}
			usedBefore := sub.AmountUsed
			if sub.AmountTotal > 0 {
				remain := sub.AmountTotal - usedBefore
				if remain < amount {
					common.SysLog(fmt.Sprintf("billing_audit event=subscription_skipped request_id=%q user_id=%d group=%q subscription_id=%d plan_id=%d reason=quota_insufficient required_quota=%d remaining_quota=%d plan_rate=%t", requestId, userId, usingGroup, sub.Id, plan.Id, amount, remain, usePlanRatio))
					continue
				}
			}
			returnValue.UsePlanRatio = usePlanRatio
			returnValue.BillingRatio = billingRatio
			record := &SubscriptionPreConsumeRecord{
				RequestId:                requestId,
				UserId:                   userId,
				UserSubscriptionId:       sub.Id,
				PreConsumed:              amount,
				BillingRatio:             &billingRatio,
				UsingGroup:               usingGroup,
				GroupBillingRule:         returnValue.GroupBillingRule,
				GroupRates:               groupRates,
				PurchaseUnitValue:        returnValue.PurchaseUnitValue,
				PurchaseBalanceUnitPrice: returnValue.PurchaseBalanceUnitPrice,
				Status:                   "reserved",
			}
			if err := tx.Create(record).Error; err != nil {
				var dup SubscriptionPreConsumeRecord
				if err2 := tx.Where("request_id = ?", requestId).First(&dup).Error; err2 == nil {
					if dup.Status == "refunded" {
						return errors.New("subscription pre-consume already refunded")
					}
					sub = UserSubscription{}
					if err := tx.Where("id = ?", dup.UserSubscriptionId).First(&sub).Error; err != nil {
						return err
					}
					plan, err := getUserSubscriptionPlanTx(tx, &sub)
					if err != nil {
						return err
					}
					if sub.UserId != userId || !plan.AllowsGroup(usingGroup) {
						return errors.New("subscription group mismatch")
					}
					if dup.UsingGroup != "" && dup.UsingGroup != usingGroup {
						return errors.New("subscription reservation group mismatch")
					}
					reservationGroups, err := subscriptionReservationGroups(plan, &dup, usingGroup)
					if err != nil {
						return err
					}
					if dup.BillingRatio != nil {
						returnValue.UsePlanRatio = *dup.BillingRatio > 0 || dup.GroupBillingRule == SubscriptionGroupBillingWallet
						returnValue.BillingRatio = *dup.BillingRatio
					} else {
						returnValue.UsePlanRatio = plan.UsesPlanBillingRatio()
						returnValue.BillingRatio = 1
					}
					returnValue.GroupBillingRules = plan.GroupBillingRules
					returnValue.GroupRates = dup.GroupRates
					returnValue.GroupBillingRule = dup.GroupBillingRule
					returnValue.PurchaseUnitValue = dup.PurchaseUnitValue
					returnValue.PurchaseBalanceUnitPrice = dup.PurchaseBalanceUnitPrice
					returnValue.AllowedGroups = reservationGroups
					returnValue.UserSubscriptionId = sub.Id
					returnValue.PreConsumed = dup.PreConsumed
					returnValue.AmountTotal = sub.AmountTotal
					returnValue.AmountUsedBefore = sub.AmountUsed
					returnValue.AmountUsedAfter = sub.AmountUsed
					return nil
				}
				return err
			}
			sub.AmountUsed += amount
			if err := tx.Save(&sub).Error; err != nil {
				return err
			}
			if amount > 0 {
				if cashDelta := subscriptionCashEquivalentQuota(tx, &sub, amount); cashDelta > 0 {
					AddLotteryDailyConsumptionTx(tx, sub.UserId, common.GetTimestamp(), 0, cashDelta)
				}
			}
			returnValue.AllowedGroups = append([]string(nil), plan.EffectiveAllowedGroups()...)
			returnValue.UserSubscriptionId = sub.Id
			returnValue.PreConsumed = amount
			returnValue.AmountTotal = sub.AmountTotal
			returnValue.AmountUsedBefore = usedBefore
			returnValue.AmountUsedAfter = sub.AmountUsed
			return nil
		}
		return fmt.Errorf("subscription quota insufficient, group=%d before_group=%g", groupAmount, quotaBeforeGroup)
	})
	if err != nil {
		return nil, err
	}
	return returnValue, nil
}

// RefundSubscriptionPreConsume is idempotent and refunds pre-consumed subscription quota by requestId.
func RefundSubscriptionPreConsume(requestId string) error {
	return RefundSubscriptionReservation(requestId, 0)
}

// RefundSubscriptionReservation releases additional reservations before making
// the subscription eligible for a remainder transfer, in the same transaction.
func RefundSubscriptionReservation(requestId string, extraReserved int) error {
	if extraReserved < 0 {
		return errors.New("negative subscription reservation")
	}
	if strings.TrimSpace(requestId) == "" {
		return errors.New("requestId is empty")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var record SubscriptionPreConsumeRecord
		if err := lockForUpdate(tx).
			Where("request_id = ?", requestId).First(&record).Error; err != nil {
			return err
		}
		if record.Status == "refunded" || record.Status == "settled" {
			return nil
		}
		if record.PreConsumed < 0 || record.PreConsumed > math.MaxInt64-int64(extraReserved) {
			return errors.New("invalid subscription reservation amount")
		}
		if amount := record.PreConsumed + int64(extraReserved); amount > 0 {
			if err := postConsumeUserSubscriptionDeltaTx(tx, record.UserSubscriptionId, -amount); err != nil {
				return err
			}
			var sub UserSubscription
			if err := tx.First(&sub, record.UserSubscriptionId).Error; err == nil {
				if cashDelta := subscriptionCashEquivalentQuota(tx, &sub, -amount); cashDelta < 0 {
					basisUnix := record.CreatedAt
					if basisUnix <= 0 {
						basisUnix = common.GetTimestamp()
					}
					AddLotteryDailyConsumptionTx(tx, sub.UserId, basisUnix, 0, cashDelta)
				}
			}
		}
		record.Status = "refunded"
		return tx.Save(&record).Error
	})
}

// ResetDueSubscriptions resets subscriptions whose next_reset_time has passed.
func ResetDueSubscriptions(limit int) (int, error) {
	if limit <= 0 {
		limit = 200
	}
	now := GetDBTimestamp()
	var subs []UserSubscription
	if err := DB.Where("next_reset_time > 0 AND next_reset_time <= ? AND status = ?", now, "active").
		Order("next_reset_time asc").
		Limit(limit).
		Find(&subs).Error; err != nil {
		return 0, err
	}
	if len(subs) == 0 {
		return 0, nil
	}
	resetCount := 0
	for _, sub := range subs {
		subCopy := sub
		plan, err := getUserSubscriptionPlanTx(nil, &sub)
		if err != nil || plan == nil {
			continue
		}
		err = DB.Transaction(func(tx *gorm.DB) error {
			var locked UserSubscription
			if err := lockForUpdate(tx).
				Where("id = ? AND status = ? AND next_reset_time > 0 AND next_reset_time <= ?", subCopy.Id, "active", now).
				First(&locked).Error; err != nil {
				return nil
			}
			if err := maybeResetUserSubscriptionWithPlanTx(tx, &locked, plan, now); err != nil {
				return err
			}
			resetCount++
			return nil
		})
		if err != nil {
			return resetCount, err
		}
	}
	return resetCount, nil
}

// CleanupSubscriptionPreConsumeRecords removes old idempotency records to keep table small.
func CleanupSubscriptionPreConsumeRecords(olderThanSeconds int64) (int64, error) {
	if olderThanSeconds <= 0 {
		olderThanSeconds = 7 * 24 * 3600
	}
	cutoff := GetDBTimestamp() - olderThanSeconds
	res := DB.Where("updated_at < ?", cutoff).Delete(&SubscriptionPreConsumeRecord{})
	return res.RowsAffected, res.Error
}

type SubscriptionPlanInfo struct {
	PlanId    int
	PlanTitle string
}

func GetSubscriptionPlanInfoByUserSubscriptionId(userSubscriptionId int) (*SubscriptionPlanInfo, error) {
	if userSubscriptionId <= 0 {
		return nil, errors.New("invalid userSubscriptionId")
	}
	cacheKey := fmt.Sprintf("sub:%d", userSubscriptionId)
	if cached, found, err := getSubscriptionPlanInfoCache().Get(cacheKey); err == nil && found {
		return &cached, nil
	}
	var sub UserSubscription
	if err := DB.Where("id = ?", userSubscriptionId).First(&sub).Error; err != nil {
		return nil, err
	}
	plan, err := getUserSubscriptionPlanTx(nil, &sub)
	if err != nil {
		return nil, err
	}
	info := &SubscriptionPlanInfo{
		PlanId:    sub.PlanId,
		PlanTitle: plan.Title,
	}
	_ = getSubscriptionPlanInfoCache().SetWithTTL(cacheKey, *info, subscriptionPlanInfoCacheTTL())
	return info, nil
}

// Update subscription used amount by delta (positive consume more, negative refund).
func PostConsumeUserSubscriptionDelta(userSubscriptionId int, delta int64) error {
	if userSubscriptionId <= 0 {
		return errors.New("invalid userSubscriptionId")
	}
	if delta == 0 {
		return nil
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		return postConsumeUserSubscriptionDeltaTx(tx, userSubscriptionId, delta)
	})
}

func postConsumeUserSubscriptionDeltaTx(tx *gorm.DB, userSubscriptionId int, delta int64) error {
	var sub UserSubscription
	if err := lockForUpdate(tx).
		Where("id = ?", userSubscriptionId).
		First(&sub).Error; err != nil {
		return err
	}
	newUsed := max(sub.AmountUsed+delta, 0)
	if sub.AmountTotal > 0 && newUsed > sub.AmountTotal {
		return fmt.Errorf("subscription used exceeds total, used=%d total=%d", newUsed, sub.AmountTotal)
	}
	sub.AmountUsed = newUsed
	return tx.Save(&sub).Error
}

// CountUserPendingSubscriptionOrders 统计用户指定支付方式的待支付订阅订单数量（防刷单）
func CountUserPendingSubscriptionOrders(userId int, paymentProvider string) (int64, error) {
	var count int64
	err := DB.Model(&SubscriptionOrder{}).
		Where("user_id = ? AND payment_provider = ? AND status = ? AND create_time > ?", userId, paymentProvider, common.TopUpStatusPending, common.GetTimestamp()-SubscriptionPendingOrderTTLSeconds).
		Count(&count).Error
	return count, err
}

// SubscriptionPriorityItem is one entry in a bulk-priority update request.
type SubscriptionPriorityItem struct {
	Id       int `json:"id"`
	Priority int `json:"priority"`
}

// UpdateUserSubscriptionPriorities atomically sets the order of the user's active subscriptions.
// A stale or invalid item rejects the entire batch instead of reporting a partial save.
func UpdateUserSubscriptionPriorities(userId int, items []SubscriptionPriorityItem) error {
	if userId <= 0 || len(items) == 0 {
		return common.NewMessage("Invalid parameters")
	}
	ids := make([]int, 0, len(items))
	seen := make(map[int]bool, len(items))
	for _, item := range items {
		if item.Id <= 0 || seen[item.Id] {
			return common.NewMessage("Invalid parameters")
		}
		seen[item.Id] = true
		ids = append(ids, item.Id)
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var subs []UserSubscription
		if err := lockForUpdate(tx).Select("id").
			Where("id IN ? AND user_id = ? AND status = ? AND end_time > ?", ids, userId, "active", getDBTimestampTx(tx)).
			Order("id").Find(&subs).Error; err != nil {
			return err
		}
		if len(subs) != len(items) {
			return common.NewMessage("Invalid parameters")
		}
		for _, item := range items {
			if err := tx.Model(&UserSubscription{}).Where("id = ? AND user_id = ?", item.Id, userId).
				Update("user_priority", item.Priority).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// SettleUserSubscriptionDelta applies a post-request settlement delta and
// returns the amount actually applied to AmountUsed. Unlike
// PostConsumeUserSubscriptionDelta, which refuses overruns during reservation,
// a positive delta that exceeds the remaining allowance fills the subscription
// to AmountTotal and logs the uncovered part so subsequent requests do not keep
// passing small pre-consumes on an unexhausted plan.
func SettleUserSubscriptionDelta(userSubscriptionId int, delta int64) (int64, error) {
	settlement, err := SettleSubscriptionReservation("", userSubscriptionId, delta)
	return settlement.Applied, err
}

// Keep the wallet transfer separate from the delta charged to the request.
type SubscriptionSettlement struct {
	Applied           int64
	RemainderCredited int
}

// SettleSubscriptionReservation closes the hold together with the final charge.
// An empty request ID applies only a delta (e.g. while a task is still running).
func SettleSubscriptionReservation(requestID string, userSubscriptionId int, delta int64) (SubscriptionSettlement, error) {
	if userSubscriptionId <= 0 {
		return SubscriptionSettlement{}, errors.New("invalid userSubscriptionId")
	}
	if delta == 0 && requestID == "" {
		return SubscriptionSettlement{}, nil
	}
	var sub UserSubscription
	var settlement SubscriptionSettlement
	err := DB.Transaction(func(tx *gorm.DB) error {
		var recordCreatedAt int64
		if requestID != "" {
			var resRec SubscriptionPreConsumeRecord
			if err := tx.Select("created_at").Where("request_id = ? AND user_subscription_id = ?", requestID, userSubscriptionId).First(&resRec).Error; err == nil {
				recordCreatedAt = resRec.CreatedAt
			}
			result := tx.Model(&SubscriptionPreConsumeRecord{}).
				Where("request_id = ? AND user_subscription_id = ? AND status = ?", requestID, userSubscriptionId, "reserved").
				Update("status", "settled")
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				if delta == 0 {
					return nil // already closed or a task submitted before holds were tracked
				}
				return errors.New("subscription reservation is not open")
			}
		}
		if err := lockForUpdate(tx).
			Where("id = ?", userSubscriptionId).
			First(&sub).Error; err != nil {
			return err
		}
		if delta == 0 {
			return nil
		}
		charge := delta
		if charge > 0 {
			limit := int64(math.MaxInt64)
			if sub.AmountTotal > 0 {
				limit = sub.AmountTotal
			}
			charge = min(charge, max(limit-max(sub.AmountUsed, 0), 0))
		}
		newUsed := max(sub.AmountUsed+charge, 0)
		settlement.Applied = newUsed - sub.AmountUsed
		sub.AmountUsed = newUsed
		if err := tx.Save(&sub).Error; err != nil {
			return err
		}
		if settlement.Applied != 0 {
			if cashDelta := subscriptionCashEquivalentQuota(tx, &sub, settlement.Applied); cashDelta != 0 {
				basisUnix := common.GetTimestamp()
				if settlement.Applied < 0 && recordCreatedAt > 0 {
					basisUnix = recordCreatedAt
				}
				AddLotteryDailyConsumptionTx(tx, sub.UserId, basisUnix, 0, cashDelta)
			}
		}
		return nil
	})
	if err != nil {
		return SubscriptionSettlement{}, err
	}
	if delta > 0 && settlement.Applied < delta {
		common.SysLog(common.LogText("subscription %d exhausted at settlement, %d quota of the final delta uncovered", userSubscriptionId, delta-settlement.Applied))
	}
	// A transfer is independent of the request charge. Failure must never
	// retry the charge or prevent a later maintenance pass from succeeding.
	settlement.RemainderCredited, err = sub.creditRemainderIfDue()
	if err != nil {
		common.SysError(common.LogText("subscription %d remainder processing failed: %v", sub.Id, err))
	}
	return settlement, nil
}
