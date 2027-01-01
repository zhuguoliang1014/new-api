package model

import (
	"errors"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	LotteryVisibilityDisabled = "disabled"
	LotteryVisibilityAdmin    = "admin_only"
	LotteryVisibilityAll      = "all_users"

	LotteryEffectiveNextDay        = "NEXT_DAY"
	LotteryEffectiveRemainingStock = "REMAINING_STOCK"

	LotteryPrizeCategoryDynamic = "DYNAMIC"
	LotteryPrizeCategoryFixed   = "FIXED"

	LotteryPrizeTypeSubscription = "SUBSCRIPTION"
	LotteryPrizeTypeGiftBalance  = "GIFT_BALANCE"

	LotteryBucketDaily = "daily"
	LotteryBucketBonus = "bonus"

	LotteryPoolStatusReady   = "ready"
	LotteryPoolStatusSettled = "settled"

	LotteryOpenStatusSettling    = "settling"
	LotteryOpenStatusWaitingOpen = "waiting_open"
	LotteryOpenStatusOpen        = "open"

	LotteryConfigID = 1

	LotterySettlementMinutes = 5 // 00:00-00:04:59 UTC+8 is settlement buffer
)

var (
	lotteryLocationOnce = func() *time.Location {
		loc, err := time.LoadLocation("Asia/Shanghai")
		if err != nil {
			return time.FixedZone("UTC+8", 8*3600)
		}
		return loc
	}()
)

// LotteryTimezone returns the canonical UTC+8 location used for period dates,
// pool generation, settlement lock, and draw opening hours.
func LotteryTimezone() *time.Location {
	return lotteryLocationOnce
}

// LotteryPeriodDate formats a unix timestamp as YYYY-MM-DD in UTC+8.
func LotteryPeriodDate(unix int64) string {
	return time.Unix(unix, 0).In(LotteryTimezone()).Format("2006-01-02")
}

// LotteryPrevPeriodDate returns the YYYY-MM-DD date immediately before periodDate.
func LotteryPrevPeriodDate(periodDate string) (string, error) {
	t, err := time.ParseInLocation("2006-01-02", periodDate, LotteryTimezone())
	if err != nil {
		return "", err
	}
	return t.AddDate(0, 0, -1).Format("2006-01-02"), nil
}

// LotteryTierConfig defines one cash-equivalent consumption tier.
type LotteryTierConfig struct {
	Name         string `json:"name"`
	MinCashQuota int64  `json:"min_cash_quota"`
	DailyDraws   int    `json:"daily_draws"`
}

// LotteryOrderBonusRules defines bonus draws granted by paid top-ups and subscriptions.
type LotteryOrderBonusRules struct {
	TopupEnabled        bool    `json:"topup_enabled"`
	TopupMinCNY         float64 `json:"topup_min_cny"`
	TopupDraws          int     `json:"topup_draws"`
	SubscriptionEnabled bool    `json:"subscription_enabled"`
	SubscriptionMinCNY  float64 `json:"subscription_min_cny"`
	SubscriptionDraws   int     `json:"subscription_draws"`
	BonusExpireDays     int     `json:"bonus_expire_days"` // 0 means never expires
}

// LotteryDailyConsumption records net cash-equivalent consumption per user per UTC+8 day.
type LotteryDailyConsumption struct {
	Id                    int64  `json:"id" gorm:"primaryKey"`
	PeriodDate            string `json:"period_date" gorm:"type:varchar(10);not null;uniqueIndex:idx_lottery_cons_date_user,priority:1"`
	UserID                int    `json:"user_id" gorm:"not null;uniqueIndex:idx_lottery_cons_date_user,priority:2;index"`
	WalletPaidQuota       int64  `json:"wallet_paid_quota" gorm:"not null;default:0"`
	SubscriptionCashQuota int64  `json:"subscription_cash_quota" gorm:"not null;default:0"`
	NetCashQuota          int64  `json:"net_cash_quota" gorm:"not null;default:0"`
	UpdatedAt             int64  `json:"updated_at" gorm:"not null;default:0"`
}

// LotteryConfig stores the singleton global configuration for the lottery activity.
type LotteryConfig struct {
	Id                   int     `json:"id" gorm:"primaryKey"`
	Visibility           string  `json:"visibility" gorm:"type:varchar(32);not null"`
	DrawStartHour        int     `json:"draw_start_hour" gorm:"not null"`
	DrawStartMinute      int     `json:"draw_start_minute" gorm:"not null"`
	PoolRatio            float64 `json:"pool_ratio" gorm:"not null"`
	MinPoolQuota         int64   `json:"min_pool_quota" gorm:"not null;default:0"`
	MaxPoolQuota         int64   `json:"max_pool_quota" gorm:"not null;default:0"`
	AllowSubsidy         bool    `json:"allow_subsidy" gorm:"not null"`
	MaxSubsidyQuota      int64   `json:"max_subsidy_quota" gorm:"not null;default:0"`
	ExcludeUserIDsJSON   string  `json:"-" gorm:"type:text"`
	EffectiveMode        string  `json:"effective_mode" gorm:"type:varchar(32);not null"`
	BaseWinRate          float64 `json:"base_win_rate" gorm:"not null"`
	TierBonusStep        float64 `json:"tier_bonus_step" gorm:"not null"`
	MaxWinRate           float64 `json:"max_win_rate" gorm:"not null"`
	MinWinRateRatio      float64 `json:"min_win_rate_ratio" gorm:"not null;default:0.5"`
	DrawCountBonusStep   float64 `json:"draw_count_bonus_step" gorm:"not null"`
	FixedWinDecayStep    float64 `json:"fixed_win_decay_step" gorm:"not null;default:0.1"`
	DynamicWinDecayStep  float64 `json:"dynamic_win_decay_step" gorm:"not null;default:0.25"`
	MissBonusFromFloor   bool    `json:"miss_bonus_from_floor" gorm:"not null;default:false"`
	DynamicWinLimitDaily int     `json:"dynamic_win_limit_daily" gorm:"not null"`
	DailyWinLimit        int     `json:"daily_win_limit" gorm:"not null;default:0"`
	TiersJSON            string  `json:"-" gorm:"type:text"`
	OrderBonusRulesJSON  string  `json:"-" gorm:"type:text"`
	UpdatedAt            int64   `json:"updated_at" gorm:"not null;default:0"`
	UpdatedBy            int     `json:"updated_by" gorm:"not null;default:0"`
}

// LotteryConfigView is the API-friendly representation of LotteryConfig.
type LotteryConfigView struct {
	Visibility           string                 `json:"visibility"`
	DrawStartHour        int                    `json:"draw_start_hour"`
	DrawStartMinute      int                    `json:"draw_start_minute"`
	PoolRatio            float64                `json:"pool_ratio"`
	MinPoolQuota         int64                  `json:"min_pool_quota"`
	MaxPoolQuota         int64                  `json:"max_pool_quota"`
	AllowSubsidy         bool                   `json:"allow_subsidy"`
	MaxSubsidyQuota      int64                  `json:"max_subsidy_quota"`
	ExcludeUserIDs       []int                  `json:"exclude_user_ids"`
	EffectiveMode        string                 `json:"effective_mode"`
	BaseWinRate          float64                `json:"base_win_rate"`
	TierBonusStep        float64                `json:"tier_bonus_step"`
	MaxWinRate           float64                `json:"max_win_rate"`
	MinWinRateRatio      float64                `json:"min_win_rate_ratio"`
	DrawCountBonusStep   float64                `json:"draw_count_bonus_step"`
	FixedWinDecayStep    float64                `json:"fixed_win_decay_step"`
	DynamicWinDecayStep  float64                `json:"dynamic_win_decay_step"`
	MissBonusFromFloor   bool                   `json:"miss_bonus_from_floor"`
	DynamicWinLimitDaily int                    `json:"dynamic_win_limit_daily"`
	DailyWinLimit        int                    `json:"daily_win_limit"`
	Tiers                []LotteryTierConfig    `json:"tiers"`
	OrderBonusRules      LotteryOrderBonusRules `json:"order_bonus_rules"`
	UpdatedAt            int64                  `json:"updated_at"`
	UpdatedBy            int                    `json:"updated_by"`
}

// LotteryReleaseSlot reserves the Phase 2 timed-release quota split schedule.
type LotteryReleaseSlot struct {
	Hour   int     `json:"hour"`
	Minute int     `json:"minute"`
	Ratio  float64 `json:"ratio"`
}

// LotteryPrize defines a dynamic or fixed prize template configured by admins.
type LotteryPrize struct {
	Id                    int64   `json:"id" gorm:"primaryKey"`
	Category              string  `json:"category" gorm:"type:varchar(16);not null;index"`
	PrizeType             string  `json:"prize_type" gorm:"type:varchar(24);not null"`
	SkuCode               string  `json:"sku_code" gorm:"type:varchar(64);not null"`
	Name                  string  `json:"name" gorm:"type:varchar(128);not null"`
	PlanID                int     `json:"plan_id" gorm:"not null;default:0"`
	FaceValueQuota        int64   `json:"face_value_quota" gorm:"not null;default:0"`
	CostValueQuota        int64   `json:"cost_value_quota" gorm:"not null;default:0"`
	MaxQuantity           int     `json:"max_quantity" gorm:"not null;default:0"`
	MinQuantity           int     `json:"min_quantity" gorm:"not null;default:0"`
	BudgetRatio           float64 `json:"budget_ratio" gorm:"not null;default:0"`
	Weight                int     `json:"weight" gorm:"not null;default:0"`
	IsActive              bool    `json:"is_active" gorm:"not null"`
	SortOrder             int     `json:"sort_order" gorm:"not null;default:0"`
	MinYesterdayCashQuota int64   `json:"min_yesterday_cash_quota" gorm:"not null;default:0"`
	ExcludeBonusDraw      bool    `json:"exclude_bonus_draw" gorm:"not null;default:false"`
	ReleaseScheduleJSON   string  `json:"release_schedule_json" gorm:"type:text"`
	CreatedAt             int64   `json:"created_at" gorm:"not null;default:0"`
	UpdatedAt             int64   `json:"updated_at" gorm:"not null;default:0"`
}

// LotteryDailyPool stores the daily generated pool snapshot and reconciliation totals.
type LotteryDailyPool struct {
	Id                    int64   `json:"id" gorm:"primaryKey"`
	PeriodDate            string  `json:"period_date" gorm:"type:varchar(10);not null;uniqueIndex"`
	YesterdayNetCashQuota int64   `json:"yesterday_net_cash_quota" gorm:"not null;default:0"`
	PoolRatio             float64 `json:"pool_ratio" gorm:"not null;default:0"`
	InitialPoolQuota      int64   `json:"initial_pool_quota" gorm:"not null;default:0"`
	ClampedPoolQuota      int64   `json:"clamped_pool_quota" gorm:"not null;default:0"`
	CarryoverInQuota      int64   `json:"carryover_in_quota" gorm:"not null;default:0"`
	TotalBudgetQuota      int64   `json:"total_budget_quota" gorm:"not null;default:0"`
	SubsidyUsedQuota      int64   `json:"subsidy_used_quota" gorm:"not null;default:0"`
	AllocatedQuota        int64   `json:"allocated_quota" gorm:"not null;default:0"`
	NextCarryoverQuota    int64   `json:"next_carryover_quota" gorm:"not null;default:0"`
	HasDynamicPrizes      bool    `json:"has_dynamic_prizes" gorm:"not null"`
	BannerNotice          string  `json:"banner_notice" gorm:"type:varchar(255);not null"`
	GenerationNotesJSON   string  `json:"-" gorm:"type:text"`
	ConfigSnapshotJSON    string  `json:"-" gorm:"type:text"`
	Status                string  `json:"status" gorm:"type:varchar(24);not null"`
	GeneratedAt           int64   `json:"generated_at" gorm:"not null;default:0"`
}

// LotteryDailyPoolItem stores one prize allocation inside a daily pool snapshot.
type LotteryDailyPoolItem struct {
	Id                    int64  `json:"id" gorm:"primaryKey"`
	PoolID                int64  `json:"pool_id" gorm:"not null;index"`
	PeriodDate            string `json:"period_date" gorm:"type:varchar(10);not null;index"`
	PrizeID               int64  `json:"prize_id" gorm:"not null;default:0"`
	Category              string `json:"category" gorm:"type:varchar(16);not null"`
	PrizeType             string `json:"prize_type" gorm:"type:varchar(24);not null"`
	SkuCode               string `json:"sku_code" gorm:"type:varchar(64);not null"`
	Name                  string `json:"name" gorm:"type:varchar(128);not null"`
	PlanID                int    `json:"plan_id" gorm:"not null;default:0"`
	FaceValueQuota        int64  `json:"face_value_quota" gorm:"not null;default:0"`
	CostValueQuota        int64  `json:"cost_value_quota" gorm:"not null;default:0"`
	TotalQty              int    `json:"total_qty" gorm:"not null;default:0"`
	RemainingQty          int    `json:"remaining_qty" gorm:"not null;default:0"`
	IssuedQty             int    `json:"issued_qty" gorm:"not null;default:0"`
	Weight                int    `json:"weight" gorm:"not null;default:0"`
	IsHighlight           bool   `json:"is_highlight" gorm:"not null"`
	AllocationReason      string `json:"allocation_reason" gorm:"type:varchar(255);not null"`
	SortOrder             int    `json:"sort_order" gorm:"not null;default:0"`
	MinYesterdayCashQuota int64  `json:"min_yesterday_cash_quota" gorm:"not null;default:0"`
	ExcludeBonusDraw      bool   `json:"exclude_bonus_draw" gorm:"not null;default:false"`
	ReleaseScheduleJSON   string `json:"release_schedule_json" gorm:"type:text"`
}

// LotteryUserQuota tracks a user's current daily bucket and per-day draw counters.
type LotteryUserQuota struct {
	Id              int64  `json:"id" gorm:"primaryKey"`
	UserID          int    `json:"user_id" gorm:"not null;uniqueIndex"`
	DailyPeriodDate string `json:"daily_period_date" gorm:"type:varchar(10);not null"`
	DailyQuota      int    `json:"daily_quota" gorm:"not null;default:0"`
	DailyGranted    bool   `json:"daily_granted" gorm:"not null"`
	DailyDrawnCount int    `json:"daily_drawn_count" gorm:"not null;default:0"`
	DailyDynamicWin int    `json:"daily_dynamic_wins" gorm:"not null;default:0"`
	DailyFixedWin   int    `json:"daily_fixed_wins" gorm:"not null;default:0"`
	DailyMissStreak int    `json:"daily_miss_streak" gorm:"not null;default:0"`
	UpdatedAt       int64  `json:"updated_at" gorm:"not null;default:0"`
}

// LotteryBonusBucket stores long-lived or N-day expiring bonus draw grants.
type LotteryBonusBucket struct {
	Id             int64  `json:"id" gorm:"primaryKey"`
	UserID         int    `json:"user_id" gorm:"not null;index"`
	Source         string `json:"source" gorm:"type:varchar(32);not null"`
	IdempotencyKey string `json:"idempotency_key" gorm:"type:varchar(128);not null;uniqueIndex"`
	Granted        int    `json:"granted" gorm:"not null;default:0"`
	Remaining      int    `json:"remaining" gorm:"not null;default:0"`
	ExpiresAt      int64  `json:"expires_at" gorm:"not null;default:0;index"` // 0 = never expires
	Note           string `json:"note" gorm:"type:varchar(255);not null"`
	CreatedAt      int64  `json:"created_at" gorm:"not null;default:0"`
}

// LotteryGlobalBatch defines a lazy-claimed global draw grant batch.
type LotteryGlobalBatch struct {
	Id                int64  `json:"id" gorm:"primaryKey"`
	Title             string `json:"title" gorm:"type:varchar(128);not null"`
	BucketType        string `json:"bucket_type" gorm:"type:varchar(16);not null"`
	DrawCount         int    `json:"draw_count" gorm:"not null;default:0"`
	ExpiresAt         int64  `json:"expires_at" gorm:"not null;default:0"`
	RequireActiveDays int    `json:"require_active_days" gorm:"not null;default:0"`
	RequireHasTopup   bool   `json:"require_has_topup" gorm:"not null"`
	MaxClaims         int    `json:"max_claims" gorm:"not null;default:0"` // 0 = unlimited
	ClaimedCount      int    `json:"claimed_count" gorm:"not null;default:0"`
	IsActive          bool   `json:"is_active" gorm:"not null"`
	CreatedBy         int    `json:"created_by" gorm:"not null;default:0"`
	CreatedAt         int64  `json:"created_at" gorm:"not null;default:0"`
}

// LotteryGlobalBatchClaim prevents a user from claiming the same batch twice.
type LotteryGlobalBatchClaim struct {
	Id        int64 `json:"id" gorm:"primaryKey"`
	BatchID   int64 `json:"batch_id" gorm:"not null;uniqueIndex:idx_lottery_batch_claim,priority:1"`
	UserID    int   `json:"user_id" gorm:"not null;uniqueIndex:idx_lottery_batch_claim,priority:2;index"`
	ClaimedAt int64 `json:"claimed_at" gorm:"not null;default:0"`
}

// LotteryDrawRecord stores an immutable record of every draw attempt.
type LotteryDrawRecord struct {
	Id                 int64   `json:"id" gorm:"primaryKey"`
	PeriodDate         string  `json:"period_date" gorm:"type:varchar(10);not null;index"`
	UserID             int     `json:"user_id" gorm:"not null;index"`
	Username           string  `json:"username" gorm:"type:varchar(64);not null"`
	DrawSeq            int     `json:"draw_seq" gorm:"not null;default:0"`
	IdempotencyKey     string  `json:"idempotency_key" gorm:"type:varchar(128);not null;uniqueIndex"`
	BucketUsed         string  `json:"bucket_used" gorm:"type:varchar(16);not null"`
	BonusBucketID      int64   `json:"bonus_bucket_id" gorm:"not null;default:0"`
	TierName           string  `json:"tier_name" gorm:"type:varchar(64);not null"`
	TierIndex          int     `json:"tier_index" gorm:"not null;default:0"`
	YesterdayCashQuota int64   `json:"yesterday_cash_quota" gorm:"not null;default:0"`
	EffectiveWinRate   float64 `json:"effective_win_rate" gorm:"not null;default:0"`
	Won                bool    `json:"won" gorm:"not null"`
	PoolItemID         int64   `json:"pool_item_id" gorm:"not null;default:0"`
	PrizeCategory      string  `json:"prize_category" gorm:"type:varchar(16);not null"`
	PrizeType          string  `json:"prize_type" gorm:"type:varchar(24);not null"`
	PrizeName          string  `json:"prize_name" gorm:"type:varchar(128);not null"`
	FaceValueQuota     int64   `json:"face_value_quota" gorm:"not null;default:0"`
	CostValueQuota     int64   `json:"cost_value_quota" gorm:"not null;default:0"`
	PlanID             int     `json:"plan_id" gorm:"not null;default:0"`
	FulfillmentRef     string  `json:"fulfillment_ref" gorm:"type:varchar(128);not null"`
	CreatedAt          int64   `json:"created_at" gorm:"not null;index"`
}

func quotaPerUnitInt64() int64 {
	unit := common.QuotaPerUnit
	if unit <= 0 || math.IsNaN(unit) || math.IsInf(unit, 0) {
		return 500000
	}
	return int64(common.QuotaFromFloat(unit))
}

func defaultLotteryTiers() []LotteryTierConfig {
	unit := quotaPerUnitInt64()
	return []LotteryTierConfig{
		{Name: "T1", MinCashQuota: 20 * unit, DailyDraws: 1},
		{Name: "T2", MinCashQuota: 50 * unit, DailyDraws: 1},
		{Name: "T3", MinCashQuota: 100 * unit, DailyDraws: 1},
		{Name: "T4", MinCashQuota: 500 * unit, DailyDraws: 1},
	}
}

func defaultLotteryConfig() LotteryConfig {
	unit := quotaPerUnitInt64()
	tiersJSON, _ := common.Marshal(defaultLotteryTiers())
	bonusJSON, _ := common.Marshal(LotteryOrderBonusRules{
		BonusExpireDays: 7,
	})
	return LotteryConfig{
		Id:                   LotteryConfigID,
		Visibility:           LotteryVisibilityAdmin,
		DrawStartHour:        6,
		DrawStartMinute:      0,
		PoolRatio:            0.10,
		MinPoolQuota:         20 * unit,
		MaxPoolQuota:         500 * unit,
		AllowSubsidy:         false,
		MaxSubsidyQuota:      0,
		ExcludeUserIDsJSON:   "[]",
		EffectiveMode:        LotteryEffectiveNextDay,
		BaseWinRate:          0.30,
		TierBonusStep:        0.05,
		MaxWinRate:           0.70,
		MinWinRateRatio:      0.5,
		DrawCountBonusStep:   0.0,
		FixedWinDecayStep:    0.10,
		DynamicWinDecayStep:  0.25,
		MissBonusFromFloor:   false,
		DynamicWinLimitDaily: 1,
		DailyWinLimit:        0,
		TiersJSON:            string(tiersJSON),
		OrderBonusRulesJSON:  string(bonusJSON),
	}
}

func normalizeLotteryConfig(cfg *LotteryConfig) {
	if cfg.Visibility != LotteryVisibilityDisabled && cfg.Visibility != LotteryVisibilityAdmin && cfg.Visibility != LotteryVisibilityAll {
		cfg.Visibility = LotteryVisibilityAdmin
	}
	if cfg.DrawStartHour < 0 || cfg.DrawStartHour > 23 {
		cfg.DrawStartHour = 6
	}
	if cfg.DrawStartMinute < 0 || cfg.DrawStartMinute > 59 {
		cfg.DrawStartMinute = 0
	}
	if cfg.DrawStartHour == 0 && cfg.DrawStartMinute < LotterySettlementMinutes {
		cfg.DrawStartMinute = LotterySettlementMinutes
	}
	if cfg.EffectiveMode != LotteryEffectiveNextDay && cfg.EffectiveMode != LotteryEffectiveRemainingStock {
		cfg.EffectiveMode = LotteryEffectiveNextDay
	}
	if cfg.ExcludeUserIDsJSON == "" {
		cfg.ExcludeUserIDsJSON = "[]"
	}
	if cfg.TiersJSON == "" {
		b, _ := common.Marshal(defaultLotteryTiers())
		cfg.TiersJSON = string(b)
	}
	if cfg.OrderBonusRulesJSON == "" {
		b, _ := common.Marshal(LotteryOrderBonusRules{})
		cfg.OrderBonusRulesJSON = string(b)
	}
	if math.IsNaN(cfg.MinWinRateRatio) || math.IsInf(cfg.MinWinRateRatio, 0) || cfg.MinWinRateRatio < 0 {
		cfg.MinWinRateRatio = 0
	} else if cfg.MinWinRateRatio > 1 {
		cfg.MinWinRateRatio = 1
	}
	if math.IsNaN(cfg.FixedWinDecayStep) || math.IsInf(cfg.FixedWinDecayStep, 0) || cfg.FixedWinDecayStep < 0 {
		cfg.FixedWinDecayStep = 0
	} else if cfg.FixedWinDecayStep > 1 {
		cfg.FixedWinDecayStep = 1
	}
	if math.IsNaN(cfg.DynamicWinDecayStep) || math.IsInf(cfg.DynamicWinDecayStep, 0) || cfg.DynamicWinDecayStep < 0 {
		cfg.DynamicWinDecayStep = 0
	} else if cfg.DynamicWinDecayStep > 1 {
		cfg.DynamicWinDecayStep = 1
	}
	if cfg.DynamicWinLimitDaily < 0 {
		cfg.DynamicWinLimitDaily = 0
	}
	if cfg.DailyWinLimit < 0 {
		cfg.DailyWinLimit = 0
	}
}

const lotteryConfigCacheTTL = 5 * time.Second

var (
	lotteryConfigCacheMu    sync.RWMutex
	lotteryConfigCacheDB    *gorm.DB
	lotteryConfigCacheVal   LotteryConfig
	lotteryConfigCacheValid bool
	lotteryConfigCacheExp   int64
	lotteryConfigCacheGen   uint64
)

func invalidateLotteryConfigCache() {
	lotteryConfigCacheMu.Lock()
	lotteryConfigCacheValid = false
	lotteryConfigCacheDB = nil
	lotteryConfigCacheExp = 0
	lotteryConfigCacheGen++
	lotteryConfigCacheMu.Unlock()
}

// GetLotteryConfig returns the active singleton config, falling back to safe
// defaults (admin_only visibility, 06:00 open, 30% base / +5% tier / 70% cap).
// Uses a short-TTL DB-scoped in-memory cache so hot paths (/api/status and
// LotteryAccessAuth) do not query lottery_configs on every request.
func GetLotteryConfig() (*LotteryConfig, error) {
	db := DB
	if db == nil {
		cfg := defaultLotteryConfig()
		return &cfg, nil
	}
	nowNano := time.Now().UnixNano()
	lotteryConfigCacheMu.RLock()
	if lotteryConfigCacheValid && lotteryConfigCacheDB == db && nowNano < lotteryConfigCacheExp {
		cfgCopy := lotteryConfigCacheVal
		lotteryConfigCacheMu.RUnlock()
		return &cfgCopy, nil
	}
	gen := lotteryConfigCacheGen
	lotteryConfigCacheMu.RUnlock()

	var cfg LotteryConfig
	err := db.First(&cfg, LotteryConfigID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		cfg = defaultLotteryConfig()
	} else if err != nil {
		return nil, err
	} else {
		normalizeLotteryConfig(&cfg)
	}
	lotteryConfigCacheMu.Lock()
	if lotteryConfigCacheGen == gen && DB == db {
		lotteryConfigCacheDB = db
		lotteryConfigCacheVal = cfg
		lotteryConfigCacheValid = true
		lotteryConfigCacheExp = time.Now().Add(lotteryConfigCacheTTL).UnixNano()
	}
	lotteryConfigCacheMu.Unlock()
	cfgCopy := cfg
	return &cfgCopy, nil
}

// GetLotteryVisibility returns the current visibility setting safely for
// status endpoints and access middleware. Defaults to admin_only on missing row or error.
func GetLotteryVisibility() string {
	cfg, err := GetLotteryConfig()
	if err != nil || cfg == nil {
		return LotteryVisibilityAdmin
	}
	return cfg.Visibility
}

// GetLotteryPublicStatus returns visibility and global bonus draw rules in a
// single config read. Bonus rules are omitted when the lottery is disabled.
func GetLotteryPublicStatus() (string, LotteryOrderBonusRules) {
	cfg, err := GetLotteryConfig()
	if err != nil || cfg == nil {
		return LotteryVisibilityAdmin, LotteryOrderBonusRules{}
	}
	if cfg.Visibility == LotteryVisibilityDisabled {
		return LotteryVisibilityDisabled, LotteryOrderBonusRules{}
	}
	return cfg.Visibility, cfg.OrderBonusRules()
}

// GetLotteryOrderBonusRules returns the global top-up/subscription bonus draw
// rules safely for /api/status so purchase and recharge pages can show active perks.
func GetLotteryOrderBonusRules() LotteryOrderBonusRules {
	_, rules := GetLotteryPublicStatus()
	return rules
}

// ExcludeUserIDs parses the excluded user ID list.
func (c *LotteryConfig) ExcludeUserIDs() []int {
	var ids []int
	if c == nil || strings.TrimSpace(c.ExcludeUserIDsJSON) == "" {
		return []int{}
	}
	if err := common.UnmarshalJsonStr(c.ExcludeUserIDsJSON, &ids); err != nil {
		return []int{}
	}
	return ids
}

// Tiers parses and sorts consumption tiers ascending by MinCashQuota.
func (c *LotteryConfig) Tiers() []LotteryTierConfig {
	var tiers []LotteryTierConfig
	if c == nil || strings.TrimSpace(c.TiersJSON) == "" {
		return defaultLotteryTiers()
	}
	if err := common.UnmarshalJsonStr(c.TiersJSON, &tiers); err != nil || len(tiers) == 0 {
		return defaultLotteryTiers()
	}
	slices.SortFunc(tiers, func(a, b LotteryTierConfig) int {
		if a.MinCashQuota < b.MinCashQuota {
			return -1
		}
		if a.MinCashQuota > b.MinCashQuota {
			return 1
		}
		return 0
	})
	return tiers
}

// OrderBonusRules parses bonus draw rules for paid orders.
func (c *LotteryConfig) OrderBonusRules() LotteryOrderBonusRules {
	var rules LotteryOrderBonusRules
	if c == nil || strings.TrimSpace(c.OrderBonusRulesJSON) == "" {
		return rules
	}
	_ = common.UnmarshalJsonStr(c.OrderBonusRulesJSON, &rules)
	return rules
}

// ToView converts a stored LotteryConfig to its API representation.
func (c *LotteryConfig) ToView() LotteryConfigView {
	return LotteryConfigView{
		Visibility:           c.Visibility,
		DrawStartHour:        c.DrawStartHour,
		DrawStartMinute:      c.DrawStartMinute,
		PoolRatio:            c.PoolRatio,
		MinPoolQuota:         c.MinPoolQuota,
		MaxPoolQuota:         c.MaxPoolQuota,
		AllowSubsidy:         c.AllowSubsidy,
		MaxSubsidyQuota:      c.MaxSubsidyQuota,
		ExcludeUserIDs:       c.ExcludeUserIDs(),
		EffectiveMode:        c.EffectiveMode,
		BaseWinRate:          c.BaseWinRate,
		TierBonusStep:        c.TierBonusStep,
		MaxWinRate:           c.MaxWinRate,
		MinWinRateRatio:      c.MinWinRateRatio,
		DrawCountBonusStep:   c.DrawCountBonusStep,
		FixedWinDecayStep:    c.FixedWinDecayStep,
		DynamicWinDecayStep:  c.DynamicWinDecayStep,
		MissBonusFromFloor:   c.MissBonusFromFloor,
		DynamicWinLimitDaily: c.DynamicWinLimitDaily,
		DailyWinLimit:        c.DailyWinLimit,
		Tiers:                c.Tiers(),
		OrderBonusRules:      c.OrderBonusRules(),
		UpdatedAt:            c.UpdatedAt,
		UpdatedBy:            c.UpdatedBy,
	}
}

// SaveLotteryConfig validates and persists the global lottery configuration.
func SaveLotteryConfig(view LotteryConfigView, updatedBy int) (*LotteryConfig, error) {
	if view.Visibility != LotteryVisibilityDisabled && view.Visibility != LotteryVisibilityAdmin && view.Visibility != LotteryVisibilityAll {
		return nil, common.NewMessage("Invalid lottery visibility setting")
	}
	if view.DrawStartHour < 0 || view.DrawStartHour > 23 || view.DrawStartMinute < 0 || view.DrawStartMinute > 59 {
		return nil, common.NewMessage("Invalid draw opening time")
	}
	if view.DrawStartHour == 0 && view.DrawStartMinute < LotterySettlementMinutes {
		return nil, common.NewMessage("Draw opening time must be at or after 00:05 UTC+8")
	}
	if math.IsNaN(view.PoolRatio) || math.IsInf(view.PoolRatio, 0) || view.PoolRatio < 0 || view.PoolRatio > 1 {
		return nil, common.NewMessage("Pool ratio must be between 0 and 1")
	}
	if view.MinPoolQuota < 0 || view.MaxPoolQuota < 0 || view.MaxPoolQuota < view.MinPoolQuota {
		return nil, common.NewMessage("Pool minimum and maximum bounds are invalid")
	}
	if view.MaxSubsidyQuota < 0 {
		return nil, common.NewMessage("Maximum subsidy cannot be negative")
	}
	if math.IsNaN(view.BaseWinRate) || math.IsInf(view.BaseWinRate, 0) || view.BaseWinRate < 0 || view.BaseWinRate > 1 {
		return nil, common.NewMessage("Base win rate must be between 0 and 1")
	}
	if math.IsNaN(view.TierBonusStep) || math.IsInf(view.TierBonusStep, 0) || view.TierBonusStep < 0 || view.TierBonusStep > 1 {
		return nil, common.NewMessage("Tier win rate bonus must be between 0 and 1")
	}
	if math.IsNaN(view.MaxWinRate) || math.IsInf(view.MaxWinRate, 0) || view.MaxWinRate < 0 || view.MaxWinRate > 1 || view.MaxWinRate < view.BaseWinRate {
		return nil, common.NewMessage("Maximum win rate must be between base win rate and 1")
	}
	if math.IsNaN(view.MinWinRateRatio) || math.IsInf(view.MinWinRateRatio, 0) || view.MinWinRateRatio < 0 || view.MinWinRateRatio > 1 {
		return nil, common.NewMessage("Minimum win rate ratio must be between 0 and 1")
	}
	if math.IsNaN(view.DrawCountBonusStep) || math.IsInf(view.DrawCountBonusStep, 0) || view.DrawCountBonusStep < 0 || view.DrawCountBonusStep > 1 {
		return nil, common.NewMessage("Draw count bonus step must be between 0 and 1")
	}
	if math.IsNaN(view.FixedWinDecayStep) || math.IsInf(view.FixedWinDecayStep, 0) || view.FixedWinDecayStep < 0 || view.FixedWinDecayStep > 1 {
		return nil, common.NewMessage("Win decay step must be between 0 and 1")
	}
	if math.IsNaN(view.DynamicWinDecayStep) || math.IsInf(view.DynamicWinDecayStep, 0) || view.DynamicWinDecayStep < 0 || view.DynamicWinDecayStep > 1 {
		return nil, common.NewMessage("Win decay step must be between 0 and 1")
	}
	if view.DynamicWinLimitDaily < 0 || view.DynamicWinLimitDaily > 100 {
		return nil, common.NewMessage("Daily dynamic win limit must be between 0 and 100")
	}
	if view.DailyWinLimit < 0 || view.DailyWinLimit > 100 {
		return nil, common.NewMessage("Daily win limit must be between 0 and 100")
	}
	if view.EffectiveMode != LotteryEffectiveNextDay && view.EffectiveMode != LotteryEffectiveRemainingStock {
		view.EffectiveMode = LotteryEffectiveNextDay
	}
	if len(view.Tiers) == 0 {
		return nil, common.NewMessage("At least one consumption tier is required")
	}
	tiers := make([]LotteryTierConfig, 0, len(view.Tiers))
	for _, tier := range view.Tiers {
		name := strings.TrimSpace(tier.Name)
		if name == "" || tier.MinCashQuota < 0 || tier.DailyDraws < 0 || tier.DailyDraws > 100 {
			return nil, common.NewMessage("Invalid consumption tier configuration")
		}
		tiers = append(tiers, LotteryTierConfig{
			Name:         name,
			MinCashQuota: tier.MinCashQuota,
			DailyDraws:   tier.DailyDraws,
		})
	}
	slices.SortFunc(tiers, func(a, b LotteryTierConfig) int {
		if a.MinCashQuota < b.MinCashQuota {
			return -1
		}
		if a.MinCashQuota > b.MinCashQuota {
			return 1
		}
		return 0
	})
	if view.OrderBonusRules.TopupMinCNY < 0 || view.OrderBonusRules.SubscriptionMinCNY < 0 ||
		view.OrderBonusRules.TopupDraws < 0 || view.OrderBonusRules.SubscriptionDraws < 0 ||
		view.OrderBonusRules.TopupDraws > 100 || view.OrderBonusRules.SubscriptionDraws > 100 ||
		view.OrderBonusRules.BonusExpireDays < 0 || view.OrderBonusRules.BonusExpireDays > 3650 {
		return nil, common.NewMessage("Invalid order bonus draw rules")
	}

	excludeUnique := make([]int, 0, len(view.ExcludeUserIDs))
	for _, id := range view.ExcludeUserIDs {
		if id > 0 && !slices.Contains(excludeUnique, id) {
			excludeUnique = append(excludeUnique, id)
		}
	}
	slices.Sort(excludeUnique)

	excludeJSON, err := common.Marshal(excludeUnique)
	if err != nil {
		return nil, err
	}
	tiersJSON, err := common.Marshal(tiers)
	if err != nil {
		return nil, err
	}
	bonusJSON, err := common.Marshal(view.OrderBonusRules)
	if err != nil {
		return nil, err
	}

	now := common.GetTimestamp()
	cfg := LotteryConfig{
		Id:                   LotteryConfigID,
		Visibility:           view.Visibility,
		DrawStartHour:        view.DrawStartHour,
		DrawStartMinute:      view.DrawStartMinute,
		PoolRatio:            view.PoolRatio,
		MinPoolQuota:         view.MinPoolQuota,
		MaxPoolQuota:         view.MaxPoolQuota,
		AllowSubsidy:         view.AllowSubsidy,
		MaxSubsidyQuota:      view.MaxSubsidyQuota,
		ExcludeUserIDsJSON:   string(excludeJSON),
		EffectiveMode:        view.EffectiveMode,
		BaseWinRate:          view.BaseWinRate,
		TierBonusStep:        view.TierBonusStep,
		MaxWinRate:           view.MaxWinRate,
		MinWinRateRatio:      view.MinWinRateRatio,
		DrawCountBonusStep:   view.DrawCountBonusStep,
		FixedWinDecayStep:    view.FixedWinDecayStep,
		DynamicWinDecayStep:  view.DynamicWinDecayStep,
		MissBonusFromFloor:   view.MissBonusFromFloor,
		DynamicWinLimitDaily: view.DynamicWinLimitDaily,
		DailyWinLimit:        view.DailyWinLimit,
		TiersJSON:            string(tiersJSON),
		OrderBonusRulesJSON:  string(bonusJSON),
		UpdatedAt:            now,
		UpdatedBy:            updatedBy,
	}

	err = DB.Transaction(func(tx *gorm.DB) error {
		var existing LotteryConfig
		findErr := tx.First(&existing, LotteryConfigID).Error
		if errors.Is(findErr, gorm.ErrRecordNotFound) {
			return tx.Create(&cfg).Error
		}
		if findErr != nil {
			return findErr
		}
		return tx.Model(&LotteryConfig{}).Where("id = ?", LotteryConfigID).Select("*").Updates(&cfg).Error
	})
	if err != nil {
		return nil, err
	}
	invalidateLotteryConfigCache()
	return &cfg, nil
}

// ValidateLotteryPrize validates prize fields and returns an explicit error when
// a GIFT_BALANCE prize sets cost below face value without confirmation.
func ValidateLotteryPrize(p *LotteryPrize, confirmBelowFaceValue bool) error {
	if p == nil {
		return common.NewMessage("Invalid prize payload")
	}
	p.Category = strings.ToUpper(strings.TrimSpace(p.Category))
	p.PrizeType = strings.ToUpper(strings.TrimSpace(p.PrizeType))
	p.SkuCode = strings.TrimSpace(p.SkuCode)
	p.Name = strings.TrimSpace(p.Name)

	if p.Category != LotteryPrizeCategoryDynamic && p.Category != LotteryPrizeCategoryFixed {
		return common.NewMessage("Invalid prize category")
	}
	if p.PrizeType != LotteryPrizeTypeSubscription && p.PrizeType != LotteryPrizeTypeGiftBalance {
		return common.NewMessage("Invalid prize type")
	}
	if p.Category == LotteryPrizeCategoryFixed && p.PrizeType != LotteryPrizeTypeGiftBalance {
		return common.NewMessage("Fixed prizes must be gift balance type")
	}
	if p.Name == "" {
		return common.NewMessage("Prize name is required")
	}
	if p.Weight < 0 {
		return common.NewMessage("Prize weight cannot be negative")
	}
	if p.MaxQuantity < 0 || p.MinQuantity < 0 {
		return common.NewMessage("Prize quantity cannot be negative")
	}
	if math.IsNaN(p.BudgetRatio) || math.IsInf(p.BudgetRatio, 0) || p.BudgetRatio < 0 {
		return common.NewMessage("Budget ratio cannot be negative")
	}
	if p.Category == LotteryPrizeCategoryFixed {
		p.MaxQuantity = 0
	} else if p.Category == LotteryPrizeCategoryDynamic {
		p.MinQuantity = 0
		p.BudgetRatio = 0
	}
	if p.PrizeType == LotteryPrizeTypeGiftBalance {
		p.PlanID = 0
		if p.IsActive && p.FaceValueQuota <= 0 {
			return common.NewMessage("Active gift balance prize must have a positive face value")
		}
		if p.FaceValueQuota < 0 {
			return common.NewMessage("Face value cannot be negative")
		}
		if p.Category == LotteryPrizeCategoryFixed {
			p.CostValueQuota = p.FaceValueQuota
		} else {
			if p.CostValueQuota <= 0 {
				p.CostValueQuota = p.FaceValueQuota
			}
			if p.CostValueQuota < p.FaceValueQuota && !confirmBelowFaceValue {
				return common.NewMessage("Gift balance prize cost is lower than face value; confirmation required")
			}
		}
		if p.IsActive && p.CostValueQuota <= 0 {
			return common.NewMessage("Active prize must have a positive cost value")
		}
	} else {
		// SUBSCRIPTION
		if p.PlanID <= 0 {
			return common.NewMessage("Subscription prize requires a valid plan")
		}
		if p.IsActive && p.CostValueQuota <= 0 {
			return common.NewMessage("Active subscription prize must have a positive cost value")
		}
		if p.CostValueQuota < 0 {
			return common.NewMessage("Cost value cannot be negative")
		}
		p.FaceValueQuota = 0
	}
	if p.MinYesterdayCashQuota < 0 {
		return common.NewMessage("Minimum yesterday consumption cannot be negative")
	}
	if p.MinYesterdayCashQuota > int64(common.MaxWalletQuota) {
		return common.NewMessage("Minimum yesterday consumption exceeds supported quota limit")
	}
	if p.CostValueQuota > int64(common.MaxWalletQuota) {
		return common.NewMessage("Prize value exceeds supported quota limit")
	}
	if strings.TrimSpace(p.ReleaseScheduleJSON) != "" {
		var slots []LotteryReleaseSlot
		if err := common.UnmarshalJsonStr(p.ReleaseScheduleJSON, &slots); err != nil {
			return common.NewMessage("Invalid release schedule JSON")
		}
		for _, slot := range slots {
			if slot.Hour < 0 || slot.Hour > 23 || slot.Minute < 0 || slot.Minute > 59 ||
				math.IsNaN(slot.Ratio) || math.IsInf(slot.Ratio, 0) || slot.Ratio < 0 || slot.Ratio > 1 {
				return common.NewMessage("Invalid release schedule slot")
			}
		}
	}
	return nil
}

// EvaluateUserTier returns the matched tier name, 0-based index (or -1 if below T1),
// the tier daily draws, and the next tier threshold (0 if already at top tier).
func EvaluateUserTier(tiers []LotteryTierConfig, netCashQuota int64) (name string, index int, dailyDraws int, nextMinQuota int64, nextTierName string) {
	if len(tiers) == 0 {
		return "", -1, 0, 0, ""
	}
	index = -1
	for i, tier := range tiers {
		if netCashQuota >= tier.MinCashQuota {
			index = i
			name = tier.Name
			dailyDraws = tier.DailyDraws
		} else {
			nextMinQuota = tier.MinCashQuota
			nextTierName = tier.Name
			break
		}
	}
	return name, index, dailyDraws, nextMinQuota, nextTierName
}

// ComputeEffectiveWinRate computes Step 1 win probability within [tierFloor, max_win_rate],
// where tierFloor = tierBase * min_win_rate_ratio. Consecutive misses increase the rate,
// while fixed and dynamic wins decay it. Returns 0 when daily_win_limit is reached.
func ComputeEffectiveWinRate(cfg *LotteryConfig, tierIndex int, missStreak int, fixedWins int, dynamicWins int) float64 {
	if cfg == nil || tierIndex < 0 {
		return 0
	}
	totalWins := max(fixedWins, 0) + max(dynamicWins, 0)
	if cfg.DailyWinLimit > 0 && totalWins >= cfg.DailyWinLimit {
		return 0
	}
	tierBase := min(cfg.BaseWinRate+float64(tierIndex)*cfg.TierBonusStep, cfg.MaxWinRate)
	if math.IsNaN(tierBase) || math.IsInf(tierBase, 0) || tierBase <= 0 {
		return 0
	}
	floorRatio := cfg.MinWinRateRatio
	if math.IsNaN(floorRatio) || math.IsInf(floorRatio, 0) || floorRatio < 0 {
		floorRatio = 0
	} else if floorRatio > 1 {
		floorRatio = 1
	}
	tierFloor := tierBase * floorRatio
	missBonus := float64(max(missStreak, 0)) * cfg.DrawCountBonusStep
	decay := float64(max(fixedWins, 0))*cfg.FixedWinDecayStep +
		float64(max(dynamicWins, 0))*cfg.DynamicWinDecayStep
	var rate float64
	if cfg.MissBonusFromFloor {
		postDecay := tierBase - decay
		if math.IsNaN(postDecay) || math.IsInf(postDecay, 0) || postDecay < tierFloor {
			postDecay = tierFloor
		}
		rate = postDecay + missBonus
	} else {
		rate = tierBase + missBonus - decay
	}
	if math.IsNaN(rate) || math.IsInf(rate, 0) {
		return tierFloor
	}
	if rate < tierFloor {
		rate = tierFloor
	}
	if rate > cfg.MaxWinRate {
		rate = cfg.MaxWinRate
	}
	if rate < 0 {
		return 0
	}
	return rate
}

// ComputeSubscriptionCostQuotaFromCNY converts a subscription plan's CNY price into
// internal quota units using the active CNY balance unit price as reference.
func ComputeSubscriptionCostQuotaFromCNY(priceCNY float64, balanceUnitPrice float64) int64 {
	if priceCNY <= 0 || math.IsNaN(priceCNY) || math.IsInf(priceCNY, 0) {
		return 0
	}
	if balanceUnitPrice <= 0 || math.IsNaN(balanceUnitPrice) || math.IsInf(balanceUnitPrice, 0) {
		balanceUnitPrice = 1.0
	}
	d := decimal.NewFromFloat(priceCNY).
		Div(decimal.NewFromFloat(balanceUnitPrice)).
		Mul(decimal.NewFromFloat(common.QuotaPerUnit))
	q, err := common.WalletQuotaFromDecimalStrict(d)
	if err != nil || q <= 0 {
		return 0
	}
	return int64(q)
}
