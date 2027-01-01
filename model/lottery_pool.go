package model

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// PoolGenerationInput holds all deterministic inputs for computing a daily pool.
type PoolGenerationInput struct {
	PeriodDate            string
	YesterdayNetCashQuota int64
	CarryoverInQuota      int64
	PoolRatio             float64
	MinPoolQuota          int64
	MaxPoolQuota          int64
	AllowSubsidy          bool
	MaxSubsidyQuota       int64
	Prizes                []LotteryPrize
}

// PlannedPoolItem describes a single prize row computed by ComputeLotteryPoolPlan.
type PlannedPoolItem struct {
	PrizeID               int64  `json:"prize_id"`
	Category              string `json:"category"`
	PrizeType             string `json:"prize_type"`
	SkuCode               string `json:"sku_code"`
	Name                  string `json:"name"`
	PlanID                int    `json:"plan_id"`
	FaceValueQuota        int64  `json:"face_value_quota"`
	CostValueQuota        int64  `json:"cost_value_quota"`
	TotalQty              int    `json:"total_qty"`
	Weight                int    `json:"weight"`
	IsHighlight           bool   `json:"is_highlight"`
	AllocationReason      string `json:"allocation_reason"`
	SortOrder             int    `json:"sort_order"`
	MinYesterdayCashQuota int64  `json:"min_yesterday_cash_quota"`
	ExcludeBonusDraw      bool   `json:"exclude_bonus_draw"`
	ReleaseScheduleJSON   string `json:"release_schedule_json"`
}

// PoolGenerationResult holds the computed daily pool totals, items, and notes.
type PoolGenerationResult struct {
	PeriodDate            string            `json:"period_date"`
	YesterdayNetCashQuota int64             `json:"yesterday_net_cash_quota"`
	PoolRatio             float64           `json:"pool_ratio"`
	InitialPoolQuota      int64             `json:"initial_pool_quota"`
	ClampedPoolQuota      int64             `json:"clamped_pool_quota"`
	CarryoverInQuota      int64             `json:"carryover_in_quota"`
	TotalBudgetQuota      int64             `json:"total_budget_quota"`
	SubsidyUsedQuota      int64             `json:"subsidy_used_quota"`
	AllocatedQuota        int64             `json:"allocated_quota"`
	NextCarryoverQuota    int64             `json:"next_carryover_quota"`
	HasDynamicPrizes      bool              `json:"has_dynamic_prizes"`
	BannerNotice          string            `json:"banner_notice"`
	Items                 []PlannedPoolItem `json:"items"`
	SkippedItems          []PlannedPoolItem `json:"skipped_items"`
	Notes                 []string          `json:"notes"`
	ReconciliationDiff    int64             `json:"reconciliation_diff"`
}

func formatQuotaUSDShort(quota int64) string {
	unit := quotaPerUnitInt64()
	if unit <= 0 {
		return fmt.Sprintf("%d", quota)
	}
	d := decimal.NewFromInt(quota).Div(decimal.NewFromInt(unit))
	if d.Equal(d.Truncate(0)) {
		return "$" + d.StringFixed(0)
	}
	return "$" + d.StringFixed(2)
}

// ComputeLotteryPoolPlan implements the deterministic 4-step daily pool algorithm:
//  1. Dynamic prizes (cost DESC)
//  2. Fixed prize minimum floors (subsidy or ASC degradation)
//  3. Normalized budget_ratio elastic expansion on remaining budget
//  4. Greedy DESC remainder fill; leftover sub-denomination remainder rolls over
func ComputeLotteryPoolPlan(in PoolGenerationInput) PoolGenerationResult {
	res := PoolGenerationResult{
		PeriodDate:            in.PeriodDate,
		YesterdayNetCashQuota: max(in.YesterdayNetCashQuota, 0),
		PoolRatio:             in.PoolRatio,
		CarryoverInQuota:      max(in.CarryoverInQuota, 0),
		Items:                 make([]PlannedPoolItem, 0),
		SkippedItems:          make([]PlannedPoolItem, 0),
		Notes:                 make([]string, 0),
	}

	// Floor initial pool to 0.01 USD (or 1 quota unit if smaller).
	unit := decimal.NewFromInt(quotaPerUnitInt64())
	initialUSD := decimal.NewFromInt(res.YesterdayNetCashQuota).
		Mul(decimal.NewFromFloat(max(in.PoolRatio, 0))).
		Div(unit).
		Truncate(2)
	initialQuota := initialUSD.Mul(unit).Floor().IntPart()
	if initialQuota < 0 {
		initialQuota = 0
	}
	res.InitialPoolQuota = initialQuota

	clamped := initialQuota
	if in.MinPoolQuota > 0 && clamped < in.MinPoolQuota {
		clamped = in.MinPoolQuota
		res.Notes = append(res.Notes, fmt.Sprintf("Pool clamped up to minimum %s", formatQuotaUSDShort(in.MinPoolQuota)))
	}
	if in.MaxPoolQuota > 0 && clamped > in.MaxPoolQuota {
		clamped = in.MaxPoolQuota
		res.Notes = append(res.Notes, fmt.Sprintf("Pool clamped down to maximum %s", formatQuotaUSDShort(in.MaxPoolQuota)))
	}
	res.ClampedPoolQuota = clamped
	res.TotalBudgetQuota = clamped + res.CarryoverInQuota

	remaining := res.TotalBudgetQuota

	dynamics := make([]LotteryPrize, 0)
	fixed := make([]LotteryPrize, 0)
	for _, p := range in.Prizes {
		if !p.IsActive || p.CostValueQuota <= 0 {
			continue
		}
		if p.Category == LotteryPrizeCategoryDynamic {
			dynamics = append(dynamics, p)
		} else if p.Category == LotteryPrizeCategoryFixed {
			fixed = append(fixed, p)
		}
	}

	// Step 1: Dynamic prizes sorted by cost DESC.
	slices.SortFunc(dynamics, func(a, b LotteryPrize) int {
		if a.CostValueQuota != b.CostValueQuota {
			if a.CostValueQuota > b.CostValueQuota {
				return -1
			}
			return 1
		}
		if a.SortOrder != b.SortOrder {
			return a.SortOrder - b.SortOrder
		}
		if a.Id < b.Id {
			return -1
		}
		if a.Id > b.Id {
			return 1
		}
		return 0
	})

	// Compute fixed floor requirement so Step 1 dynamic prizes never starve guaranteed fixed floors.
	var floorNeed int64
	for _, p := range fixed {
		if p.MinQuantity > 0 {
			floorNeed += int64(p.MinQuantity) * p.CostValueQuota
		}
	}

	for _, p := range dynamics {
		if p.MaxQuantity <= 0 {
			res.SkippedItems = append(res.SkippedItems, PlannedPoolItem{
				PrizeID: p.Id, Category: p.Category, PrizeType: p.PrizeType, SkuCode: p.SkuCode,
				Name: p.Name, PlanID: p.PlanID, FaceValueQuota: p.FaceValueQuota, CostValueQuota: p.CostValueQuota,
				Weight: p.Weight, AllocationReason: "max_quantity is 0", SortOrder: p.SortOrder,
				MinYesterdayCashQuota: p.MinYesterdayCashQuota, ExcludeBonusDraw: p.ExcludeBonusDraw,
			})
			continue
		}
		availableForDynamic := max(remaining-floorNeed, 0)
		affordable := availableForDynamic / p.CostValueQuota
		qty := int(min(int64(p.MaxQuantity), max(affordable, 0)))
		if qty <= 0 {
			reason := fmt.Sprintf("Skipped: available %s (after %s fixed floor) < cost %s", formatQuotaUSDShort(availableForDynamic), formatQuotaUSDShort(floorNeed), formatQuotaUSDShort(p.CostValueQuota))
			res.Notes = append(res.Notes, fmt.Sprintf("Dynamic prize %s %s", p.Name, reason))
			res.SkippedItems = append(res.SkippedItems, PlannedPoolItem{
				PrizeID: p.Id, Category: p.Category, PrizeType: p.PrizeType, SkuCode: p.SkuCode,
				Name: p.Name, PlanID: p.PlanID, FaceValueQuota: p.FaceValueQuota, CostValueQuota: p.CostValueQuota,
				Weight: p.Weight, AllocationReason: reason, SortOrder: p.SortOrder,
				MinYesterdayCashQuota: p.MinYesterdayCashQuota, ExcludeBonusDraw: p.ExcludeBonusDraw,
			})
			continue
		}
		reason := fmt.Sprintf("Dynamic allocated %d/%d", qty, p.MaxQuantity)
		if qty < p.MaxQuantity {
			reason = fmt.Sprintf("Dynamic partially allocated %d/%d due to remaining budget", qty, p.MaxQuantity)
			res.Notes = append(res.Notes, fmt.Sprintf("Dynamic prize %s reduced to %d/%d", p.Name, qty, p.MaxQuantity))
		}
		remaining -= int64(qty) * p.CostValueQuota
		res.Items = append(res.Items, PlannedPoolItem{
			PrizeID: p.Id, Category: p.Category, PrizeType: p.PrizeType, SkuCode: p.SkuCode,
			Name: p.Name, PlanID: p.PlanID, FaceValueQuota: p.FaceValueQuota, CostValueQuota: p.CostValueQuota,
			TotalQty: qty, Weight: p.Weight, AllocationReason: reason, SortOrder: p.SortOrder,
			MinYesterdayCashQuota: p.MinYesterdayCashQuota, ExcludeBonusDraw: p.ExcludeBonusDraw,
			ReleaseScheduleJSON: p.ReleaseScheduleJSON,
		})
		res.HasDynamicPrizes = true
	}

	// Step 2: Fixed prize minimum floors.
	fixedAsc := slices.Clone(fixed)
	slices.SortFunc(fixedAsc, func(a, b LotteryPrize) int {
		if a.CostValueQuota != b.CostValueQuota {
			if a.CostValueQuota < b.CostValueQuota {
				return -1
			}
			return 1
		}
		return a.SortOrder - b.SortOrder
	})

	qtyByPrize := make(map[int64]int, len(fixedAsc))
	reasonByPrize := make(map[int64]string, len(fixedAsc))

	if floorNeed <= remaining {
		for _, p := range fixedAsc {
			if p.MinQuantity > 0 {
				qtyByPrize[p.Id] = p.MinQuantity
				reasonByPrize[p.Id] = fmt.Sprintf("Floor %d", p.MinQuantity)
			}
		}
		remaining -= floorNeed
	} else {
		deficit := floorNeed - remaining
		if in.AllowSubsidy && in.MaxSubsidyQuota > 0 && deficit <= in.MaxSubsidyQuota {
			res.SubsidyUsedQuota = deficit
			for _, p := range fixedAsc {
				if p.MinQuantity > 0 {
					qtyByPrize[p.Id] = p.MinQuantity
					reasonByPrize[p.Id] = fmt.Sprintf("Floor %d (subsidized)", p.MinQuantity)
				}
			}
			remaining = 0
			res.Notes = append(res.Notes, fmt.Sprintf("Subsidy used: %s to cover fixed floor deficit", formatQuotaUSDShort(deficit)))
		} else {
			res.Notes = append(res.Notes, fmt.Sprintf("Fixed floor deficit %s exceeded allowed subsidy; degraded ascending by face value", formatQuotaUSDShort(deficit)))
			for _, p := range fixedAsc {
				if p.MinQuantity <= 0 {
					continue
				}
				affordable := remaining / p.CostValueQuota
				qty := int(min(int64(p.MinQuantity), max(affordable, 0)))
				if qty > 0 {
					qtyByPrize[p.Id] = qty
					remaining -= int64(qty) * p.CostValueQuota
					if qty == p.MinQuantity {
						reasonByPrize[p.Id] = fmt.Sprintf("Floor %d", qty)
					} else {
						reasonByPrize[p.Id] = fmt.Sprintf("Degraded floor %d/%d", qty, p.MinQuantity)
					}
				} else {
					reasonByPrize[p.Id] = fmt.Sprintf("Degraded floor 0/%d (insufficient budget)", p.MinQuantity)
				}
			}
		}
	}

	// Step 3: Elastic expansion using normalized budget_ratio.
	if remaining > 0 {
		var ratioSum float64
		for _, p := range fixedAsc {
			if p.BudgetRatio > 0 && !math.IsNaN(p.BudgetRatio) && !math.IsInf(p.BudgetRatio, 0) {
				ratioSum += p.BudgetRatio
			}
		}
		if ratioSum > 0 {
			if math.Abs(ratioSum-1.0) > 1e-6 {
				res.Notes = append(res.Notes, fmt.Sprintf("Fixed budget ratios summed to %.2f%%; normalized automatically", ratioSum*100))
			}
			expandPool := remaining
			for _, p := range fixedAsc {
				if p.BudgetRatio <= 0 {
					continue
				}
				norm := p.BudgetRatio / ratioSum
				share := decimal.NewFromInt(expandPool).Mul(decimal.NewFromFloat(norm)).Floor().IntPart()
				extra := int(max(share/p.CostValueQuota, 0))
				if extra > 0 {
					qtyByPrize[p.Id] += extra
					remaining -= int64(extra) * p.CostValueQuota
					if prev := reasonByPrize[p.Id]; prev != "" {
						reasonByPrize[p.Id] = fmt.Sprintf("%s + %d elastic", prev, extra)
					} else {
						reasonByPrize[p.Id] = fmt.Sprintf("%d elastic", extra)
					}
				}
			}
		}
	}

	// Step 4: Greedy DESC remainder fill.
	fixedDesc := slices.Clone(fixedAsc)
	slices.Reverse(fixedDesc)
	if remaining > 0 {
		for _, p := range fixedDesc {
			add := int(max(remaining/p.CostValueQuota, 0))
			if add > 0 {
				qtyByPrize[p.Id] += add
				remaining -= int64(add) * p.CostValueQuota
				if prev := reasonByPrize[p.Id]; prev != "" {
					reasonByPrize[p.Id] = fmt.Sprintf("%s + %d remainder fill", prev, add)
				} else {
					reasonByPrize[p.Id] = fmt.Sprintf("%d remainder fill", add)
				}
			}
		}
	}

	// Record fixed items and find highest face-value fixed prize in pool for highlight.
	var highlightIdx = -1
	var highlightFace int64 = -1
	for _, p := range fixedDesc {
		qty := qtyByPrize[p.Id]
		reason := reasonByPrize[p.Id]
		if reason == "" {
			reason = "No budget allocated"
		}
		if qty <= 0 {
			res.SkippedItems = append(res.SkippedItems, PlannedPoolItem{
				PrizeID: p.Id, Category: p.Category, PrizeType: p.PrizeType, SkuCode: p.SkuCode,
				Name: p.Name, PlanID: p.PlanID, FaceValueQuota: p.FaceValueQuota, CostValueQuota: p.CostValueQuota,
				Weight: p.Weight, AllocationReason: reason, SortOrder: p.SortOrder,
				MinYesterdayCashQuota: p.MinYesterdayCashQuota, ExcludeBonusDraw: p.ExcludeBonusDraw,
			})
			continue
		}
		idx := len(res.Items)
		res.Items = append(res.Items, PlannedPoolItem{
			PrizeID: p.Id, Category: p.Category, PrizeType: p.PrizeType, SkuCode: p.SkuCode,
			Name: p.Name, PlanID: p.PlanID, FaceValueQuota: p.FaceValueQuota, CostValueQuota: p.CostValueQuota,
			TotalQty: qty, Weight: p.Weight, AllocationReason: reason, SortOrder: p.SortOrder,
			MinYesterdayCashQuota: p.MinYesterdayCashQuota, ExcludeBonusDraw: p.ExcludeBonusDraw,
			ReleaseScheduleJSON: p.ReleaseScheduleJSON,
		})
		if p.FaceValueQuota > highlightFace {
			highlightFace = p.FaceValueQuota
			highlightIdx = idx
		}
	}

	if highlightIdx >= 0 {
		res.Items[highlightIdx].IsHighlight = true
	}
	if !res.HasDynamicPrizes && highlightIdx >= 0 {
		res.BannerNotice = fmt.Sprintf("Today's entire pool goes to gift balance — win up to %s!", formatQuotaUSDShort(res.Items[highlightIdx].FaceValueQuota))
	}

	var allocated int64
	for _, item := range res.Items {
		allocated += int64(item.TotalQty) * item.CostValueQuota
	}
	res.AllocatedQuota = allocated
	res.NextCarryoverQuota = max(remaining, 0)
	res.ReconciliationDiff = (res.TotalBudgetQuota + res.SubsidyUsedQuota) - (res.AllocatedQuota + res.NextCarryoverQuota)
	return res
}

// GenerateLotteryPoolForDate computes and persists the daily pool snapshot for periodDate.
// When forceRegenerateIfUnused is true, an existing pool with zero draws is replaced;
// if draws already occurred, regeneration is rejected to preserve ledger integrity.
func GenerateLotteryPoolForDate(periodDate string, forceRegenerateIfUnused bool) (*LotteryDailyPool, []LotteryDailyPoolItem, error) {
	if _, err := time.ParseInLocation("2006-01-02", periodDate, LotteryTimezone()); err != nil {
		return nil, nil, common.NewMessage("Invalid period date")
	}
	cfg, err := GetLotteryConfig()
	if err != nil {
		return nil, nil, err
	}
	prevDate, err := LotteryPrevPeriodDate(periodDate)
	if err != nil {
		return nil, nil, err
	}
	yesterdayCash, err := SumPeriodNetCashConsumption(prevDate, cfg.ExcludeUserIDs())
	if err != nil {
		return nil, nil, err
	}
	var carryoverIn int64
	var prevPool LotteryDailyPool
	if err := DB.Where("period_date = ?", prevDate).First(&prevPool).Error; err == nil {
		carryoverIn = max(prevPool.NextCarryoverQuota, 0)
	}
	var prizes []LotteryPrize
	if err := DB.Where("is_active = ?", true).Order("sort_order ASC, id ASC").Find(&prizes).Error; err != nil {
		return nil, nil, err
	}

	plan := ComputeLotteryPoolPlan(PoolGenerationInput{
		PeriodDate:            periodDate,
		YesterdayNetCashQuota: yesterdayCash,
		CarryoverInQuota:      carryoverIn,
		PoolRatio:             cfg.PoolRatio,
		MinPoolQuota:          cfg.MinPoolQuota,
		MaxPoolQuota:          cfg.MaxPoolQuota,
		AllowSubsidy:          cfg.AllowSubsidy,
		MaxSubsidyQuota:       cfg.MaxSubsidyQuota,
		Prizes:                prizes,
	})

	notesJSON, _ := common.Marshal(plan.Notes)
	cfgJSON, _ := common.Marshal(cfg.ToView())
	now := common.GetTimestamp()

	var savedPool LotteryDailyPool
	var savedItems []LotteryDailyPoolItem

	err = DB.Transaction(func(tx *gorm.DB) error {
		var existing LotteryDailyPool
		findErr := lockForUpdate(tx).Where("period_date = ?", periodDate).First(&existing).Error
		if findErr == nil {
			if !forceRegenerateIfUnused {
				savedPool = existing
				return tx.Where("pool_id = ?", existing.Id).Order("category DESC, cost_value_quota DESC, sort_order ASC, id ASC").Find(&savedItems).Error
			}
			var drawCount int64
			if err := tx.Model(&LotteryDrawRecord{}).Where("period_date = ?", periodDate).Count(&drawCount).Error; err != nil {
				return err
			}
			if drawCount > 0 {
				return common.NewMessage("Cannot regenerate pool after draws have started")
			}
			if err := tx.Where("pool_id = ?", existing.Id).Delete(&LotteryDailyPoolItem{}).Error; err != nil {
				return err
			}
			if err := tx.Delete(&existing).Error; err != nil {
				return err
			}
		} else if !errors.Is(findErr, gorm.ErrRecordNotFound) {
			return findErr
		}

		// Mark any earlier ready pools as settled (un-drawn whole stock expires).
		if err := tx.Model(&LotteryDailyPool{}).
			Where("period_date < ? AND status = ?", periodDate, LotteryPoolStatusReady).
			Update("status", LotteryPoolStatusSettled).Error; err != nil {
			return err
		}

		savedPool = LotteryDailyPool{
			PeriodDate:            periodDate,
			YesterdayNetCashQuota: plan.YesterdayNetCashQuota,
			PoolRatio:             plan.PoolRatio,
			InitialPoolQuota:      plan.InitialPoolQuota,
			ClampedPoolQuota:      plan.ClampedPoolQuota,
			CarryoverInQuota:      plan.CarryoverInQuota,
			TotalBudgetQuota:      plan.TotalBudgetQuota,
			SubsidyUsedQuota:      plan.SubsidyUsedQuota,
			AllocatedQuota:        plan.AllocatedQuota,
			NextCarryoverQuota:    plan.NextCarryoverQuota,
			HasDynamicPrizes:      plan.HasDynamicPrizes,
			BannerNotice:          plan.BannerNotice,
			GenerationNotesJSON:   string(notesJSON),
			ConfigSnapshotJSON:    string(cfgJSON),
			Status:                LotteryPoolStatusReady,
			GeneratedAt:           now,
		}
		if err := tx.Create(&savedPool).Error; err != nil {
			return err
		}
		savedItems = make([]LotteryDailyPoolItem, 0, len(plan.Items))
		for _, item := range plan.Items {
			row := LotteryDailyPoolItem{
				PoolID:                savedPool.Id,
				PeriodDate:            periodDate,
				PrizeID:               item.PrizeID,
				Category:              item.Category,
				PrizeType:             item.PrizeType,
				SkuCode:               item.SkuCode,
				Name:                  item.Name,
				PlanID:                item.PlanID,
				FaceValueQuota:        item.FaceValueQuota,
				CostValueQuota:        item.CostValueQuota,
				TotalQty:              item.TotalQty,
				RemainingQty:          item.TotalQty,
				IssuedQty:             0,
				Weight:                item.Weight,
				IsHighlight:           item.IsHighlight,
				AllocationReason:      item.AllocationReason,
				SortOrder:             item.SortOrder,
				MinYesterdayCashQuota: item.MinYesterdayCashQuota,
				ExcludeBonusDraw:      item.ExcludeBonusDraw,
				ReleaseScheduleJSON:   item.ReleaseScheduleJSON,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			savedItems = append(savedItems, row)
		}
		return nil
	})
	if err != nil {
		if !forceRegenerateIfUnused {
			var existing LotteryDailyPool
			if findErr := DB.Where("period_date = ?", periodDate).First(&existing).Error; findErr == nil {
				var items []LotteryDailyPoolItem
				if itemsErr := DB.Where("pool_id = ?", existing.Id).
					Order("category DESC, cost_value_quota DESC, sort_order ASC, id ASC").
					Find(&items).Error; itemsErr == nil {
					return &existing, items, nil
				}
			}
		}
		return nil, nil, err
	}
	return &savedPool, savedItems, nil
}

// EnsureTodayLotteryPool generates today's UTC+8 pool once the 00:05 settlement buffer passes.
func EnsureTodayLotteryPool() (*LotteryDailyPool, []LotteryDailyPoolItem, error) {
	now := time.Now().In(LotteryTimezone())
	if now.Hour() == 0 && now.Minute() < LotterySettlementMinutes {
		return nil, nil, nil
	}
	periodDate := now.Format("2006-01-02")
	var pool LotteryDailyPool
	err := DB.Where("period_date = ?", periodDate).First(&pool).Error
	if err == nil {
		var items []LotteryDailyPoolItem
		if err := DB.Where("pool_id = ?", pool.Id).Order("category DESC, cost_value_quota DESC, sort_order ASC, id ASC").Find(&items).Error; err != nil {
			return nil, nil, err
		}
		return &pool, items, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, err
	}
	return GenerateLotteryPoolForDate(periodDate, false)
}

// AdminPoolItemDistribution enriches a pool item with budget/weight distribution percentages.
type AdminPoolItemDistribution struct {
	LotteryDailyPoolItem
	TotalCostQuota     int64   `json:"total_cost_quota"`
	IssuedCostQuota    int64   `json:"issued_cost_quota"`
	RemainingCostQuota int64   `json:"remaining_cost_quota"`
	BudgetSharePct     float64 `json:"budget_share_pct"`
	ActiveWeightPct    float64 `json:"active_weight_share_pct"`
	Status             string  `json:"status"` // "available" | "sold_out" | "expired"
}

// AdminPoolDetailResponse contains the complete pool distribution and reconciliation breakdown.
type AdminPoolDetailResponse struct {
	Pool               *LotteryDailyPool           `json:"pool"`
	Notes              []string                    `json:"notes"`
	Items              []AdminPoolItemDistribution `json:"items"`
	BudgetPlusSubsidy  int64                       `json:"budget_plus_subsidy"`
	IssuedFixedQuota   int64                       `json:"issued_fixed_quota"`
	IssuedDynamicQuota int64                       `json:"issued_dynamic_quota"`
	RemainingOrExpired int64                       `json:"remaining_or_expired_quota"`
	NextCarryoverQuota int64                       `json:"next_carryover_quota"`
	ReconciliationDiff int64                       `json:"reconciliation_diff"`
	TotalDraws         int64                       `json:"total_draws"`
	TotalWins          int64                       `json:"total_wins"`
	OpenStatus         string                      `json:"open_status"`
	OpensAtUnix        int64                       `json:"opens_at_unix"`
	CanRegenerate      bool                        `json:"can_regenerate"`
	CanReplenish       bool                        `json:"can_replenish"`
	IsExhausted        bool                        `json:"is_exhausted"`
}

// GetLotteryPoolAdminDetail loads a daily pool snapshot with prize distribution and reconciliation.
func GetLotteryPoolAdminDetail(periodDate string) (*AdminPoolDetailResponse, error) {
	cfg, err := GetLotteryConfig()
	if err != nil {
		return nil, err
	}
	openStatus, opensAtUnix, todayDate := GetLotteryOpenStatus(cfg, time.Now())
	if periodDate == "" {
		periodDate = todayDate
	}

	var pool LotteryDailyPool
	err = DB.Where("period_date = ?", periodDate).First(&pool).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &AdminPoolDetailResponse{
			Pool:          nil,
			Notes:         []string{},
			Items:         []AdminPoolItemDistribution{},
			OpenStatus:    openStatus,
			OpensAtUnix:   opensAtUnix,
			CanRegenerate: true,
		}, nil
	}
	if err != nil {
		return nil, err
	}

	var items []LotteryDailyPoolItem
	if err := DB.Where("pool_id = ?", pool.Id).Order("category DESC, cost_value_quota DESC, sort_order ASC, id ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	var notes []string
	if pool.GenerationNotesJSON != "" {
		_ = common.UnmarshalJsonStr(pool.GenerationNotesJSON, &notes)
	}
	if notes == nil {
		notes = []string{}
	}

	var totalDraws, totalWins int64
	_ = DB.Model(&LotteryDrawRecord{}).Where("period_date = ?", periodDate).Count(&totalDraws).Error
	_ = DB.Model(&LotteryDrawRecord{}).Where("period_date = ? AND won = ?", periodDate, true).Count(&totalWins).Error

	var activeWeightSum int64
	for _, item := range items {
		ew := effectivePrizeWeight(item.Weight, item.RemainingQty)
		if ew > 0 {
			if activeWeightSum > math.MaxInt64-ew {
				activeWeightSum = math.MaxInt64
			} else {
				activeWeightSum += ew
			}
		}
	}

	denomBudget := pool.TotalBudgetQuota + pool.SubsidyUsedQuota
	isSettled := pool.Status == LotteryPoolStatusSettled || periodDate < todayDate

	enriched := make([]AdminPoolItemDistribution, 0, len(items))
	var issuedFixed, issuedDynamic, remainingOrExpired int64
	for _, item := range items {
		totalCost := int64(item.TotalQty) * item.CostValueQuota
		issuedCost := int64(item.IssuedQty) * item.CostValueQuota
		remainCost := int64(item.RemainingQty) * item.CostValueQuota
		if item.Category == LotteryPrizeCategoryDynamic {
			issuedDynamic += issuedCost
		} else {
			issuedFixed += issuedCost
		}
		remainingOrExpired += remainCost

		budgetPct := 0.0
		if denomBudget > 0 {
			budgetPct = float64(totalCost) * 100 / float64(denomBudget)
		}
		weightPct := 0.0
		if ew := effectivePrizeWeight(item.Weight, item.RemainingQty); ew > 0 && activeWeightSum > 0 {
			weightPct = float64(ew) * 100 / float64(activeWeightSum)
		}
		status := "available"
		if item.RemainingQty <= 0 {
			status = "sold_out"
		} else if isSettled {
			status = "expired"
		}
		enriched = append(enriched, AdminPoolItemDistribution{
			LotteryDailyPoolItem: item,
			TotalCostQuota:       totalCost,
			IssuedCostQuota:      issuedCost,
			RemainingCostQuota:   remainCost,
			BudgetSharePct:       budgetPct,
			ActiveWeightPct:      weightPct,
			Status:               status,
		})
	}

	reconDiff := denomBudget - (issuedFixed + issuedDynamic + remainingOrExpired + pool.NextCarryoverQuota)

	return &AdminPoolDetailResponse{
		Pool:               &pool,
		Notes:              notes,
		Items:              enriched,
		BudgetPlusSubsidy:  denomBudget,
		IssuedFixedQuota:   issuedFixed,
		IssuedDynamicQuota: issuedDynamic,
		RemainingOrExpired: remainingOrExpired,
		NextCarryoverQuota: pool.NextCarryoverQuota,
		ReconciliationDiff: reconDiff,
		TotalDraws:         totalDraws,
		TotalWins:          totalWins,
		OpenStatus:         openStatus,
		OpensAtUnix:        opensAtUnix,
		CanRegenerate:      totalDraws == 0 && periodDate == todayDate,
		CanReplenish:       pool.Status == LotteryPoolStatusReady && periodDate == todayDate,
		IsExhausted:        activeWeightSum == 0,
	}, nil
}

// ComputeLotteryReplenishPlan allocates a fixed extra budget using active prizes,
// without carryover or floor subsidies.
func ComputeLotteryReplenishPlan(periodDate string, budgetQuota int64, prizes []LotteryPrize) PoolGenerationResult {
	return ComputeLotteryPoolPlan(PoolGenerationInput{
		PeriodDate:            periodDate,
		YesterdayNetCashQuota: 0,
		CarryoverInQuota:      0,
		PoolRatio:             0,
		MinPoolQuota:          budgetQuota,
		MaxPoolQuota:          budgetQuota,
		AllowSubsidy:          false,
		MaxSubsidyQuota:       0,
		Prizes:                prizes,
	})
}

// SimulateLotteryReplenish previews prize allocation for a fixed replenish budget
// without persisting changes.
func SimulateLotteryReplenish(budgetQuota int64) (*PoolGenerationResult, error) {
	if budgetQuota <= 0 {
		return nil, common.NewMessage("Replenish budget must be greater than 0")
	}
	if budgetQuota > int64(common.MaxWalletQuota) {
		return nil, common.NewMessage("Replenish budget exceeds supported quota limit")
	}
	var prizes []LotteryPrize
	if err := DB.Where("is_active = ?", true).Order("sort_order ASC, id ASC").Find(&prizes).Error; err != nil {
		return nil, err
	}
	res := ComputeLotteryReplenishPlan(LotteryPeriodDate(common.GetTimestamp()), budgetQuota, prizes)
	return &res, nil
}

// ReplenishLotteryPoolForDate incrementally adds prizes allocated from budgetQuota
// into today's active pool while preserving existing draw history. Any unallocated
// budget remainder is discarded (not added to next_carryover_quota) so the pool
// reconciliation diff stays 0.
func ReplenishLotteryPoolForDate(periodDate string, budgetQuota int64, adminID int) (*LotteryDailyPool, []LotteryDailyPoolItem, *PoolGenerationResult, error) {
	if _, err := time.ParseInLocation("2006-01-02", periodDate, LotteryTimezone()); err != nil {
		return nil, nil, nil, common.NewMessage("Invalid period date")
	}
	now := common.GetTimestamp()
	if periodDate != LotteryPeriodDate(now) {
		return nil, nil, nil, common.NewMessage("Only today's pool can be replenished")
	}
	if budgetQuota <= 0 {
		return nil, nil, nil, common.NewMessage("Replenish budget must be greater than 0")
	}
	if budgetQuota > int64(common.MaxWalletQuota) {
		return nil, nil, nil, common.NewMessage("Replenish budget exceeds supported quota limit")
	}
	var prizes []LotteryPrize
	if err := DB.Where("is_active = ?", true).Order("sort_order ASC, id ASC").Find(&prizes).Error; err != nil {
		return nil, nil, nil, err
	}
	plan := ComputeLotteryReplenishPlan(periodDate, budgetQuota, prizes)
	if plan.AllocatedQuota <= 0 || len(plan.Items) == 0 {
		return nil, nil, nil, common.NewMessage("Replenish budget is too small to allocate any active prize")
	}

	var savedPool LotteryDailyPool
	var savedItems []LotteryDailyPoolItem
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where("period_date = ?", periodDate).First(&savedPool).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.NewMessage("Today's prize pool is not ready yet")
			}
			return err
		}
		if savedPool.Status != LotteryPoolStatusReady {
			return common.NewMessage("Only an active pool can be replenished")
		}
		var existingItems []LotteryDailyPoolItem
		if err := lockForUpdate(tx).Where("pool_id = ?", savedPool.Id).Order("id ASC").Find(&existingItems).Error; err != nil {
			return err
		}
		addedQty := 0
		for _, item := range plan.Items {
			if item.TotalQty <= 0 {
				continue
			}
			var match *LotteryDailyPoolItem
			for i := range existingItems {
				ex := &existingItems[i]
				if ex.PrizeID == item.PrizeID &&
					ex.Category == item.Category &&
					ex.PrizeType == item.PrizeType &&
					ex.PlanID == item.PlanID &&
					ex.FaceValueQuota == item.FaceValueQuota &&
					ex.CostValueQuota == item.CostValueQuota {
					match = ex
					break
				}
			}
			if match != nil {
				if err := tx.Model(&LotteryDailyPoolItem{}).Where("id = ?", match.Id).Updates(map[string]any{
					"total_qty":                gorm.Expr("total_qty + ?", item.TotalQty),
					"remaining_qty":            gorm.Expr("remaining_qty + ?", item.TotalQty),
					"weight":                   item.Weight,
					"min_yesterday_cash_quota": item.MinYesterdayCashQuota,
					"exclude_bonus_draw":       item.ExcludeBonusDraw,
					"name":                     item.Name,
				}).Error; err != nil {
					return err
				}
			} else {
				row := LotteryDailyPoolItem{
					PoolID:                savedPool.Id,
					PeriodDate:            periodDate,
					PrizeID:               item.PrizeID,
					Category:              item.Category,
					PrizeType:             item.PrizeType,
					SkuCode:               item.SkuCode,
					Name:                  item.Name,
					PlanID:                item.PlanID,
					FaceValueQuota:        item.FaceValueQuota,
					CostValueQuota:        item.CostValueQuota,
					TotalQty:              item.TotalQty,
					RemainingQty:          item.TotalQty,
					IssuedQty:             0,
					Weight:                item.Weight,
					IsHighlight:           item.IsHighlight,
					AllocationReason:      item.AllocationReason,
					SortOrder:             item.SortOrder,
					MinYesterdayCashQuota: item.MinYesterdayCashQuota,
					ExcludeBonusDraw:      item.ExcludeBonusDraw,
					ReleaseScheduleJSON:   item.ReleaseScheduleJSON,
				}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
				existingItems = append(existingItems, row)
			}
			addedQty += item.TotalQty
		}

		// Option B: only allocated cost is added to today's budget; unallocated remainder is discarded.
		savedPool.TotalBudgetQuota += plan.AllocatedQuota
		savedPool.AllocatedQuota += plan.AllocatedQuota
		savedPool.HasDynamicPrizes = savedPool.HasDynamicPrizes || plan.HasDynamicPrizes

		var notes []string
		if savedPool.GenerationNotesJSON != "" {
			_ = common.UnmarshalJsonStr(savedPool.GenerationNotesJSON, &notes)
		}
		unused := max(budgetQuota-plan.AllocatedQuota, 0)
		notes = append(notes, fmt.Sprintf(
			"Manual replenish by admin #%d at %s UTC+8: input %s, allocated %s (+%d prizes), unused %s discarded",
			adminID,
			time.Unix(now, 0).In(LotteryTimezone()).Format("15:04"),
			formatQuotaUSDShort(budgetQuota),
			formatQuotaUSDShort(plan.AllocatedQuota),
			addedQty,
			formatQuotaUSDShort(unused),
		))
		notesBytes, _ := common.Marshal(notes)
		savedPool.GenerationNotesJSON = string(notesBytes)

		if err := tx.Model(&LotteryDailyPool{}).Where("id = ?", savedPool.Id).Updates(map[string]any{
			"total_budget_quota":    savedPool.TotalBudgetQuota,
			"allocated_quota":       savedPool.AllocatedQuota,
			"has_dynamic_prizes":    savedPool.HasDynamicPrizes,
			"generation_notes_json": savedPool.GenerationNotesJSON,
		}).Error; err != nil {
			return err
		}
		return tx.Where("pool_id = ?", savedPool.Id).Order("category DESC, cost_value_quota DESC, sort_order ASC, id ASC").Find(&savedItems).Error
	})
	if err != nil {
		return nil, nil, nil, err
	}
	return &savedPool, savedItems, &plan, nil
}

// SimulateLotteryPool runs ComputeLotteryPoolPlan using live active prizes and config
// without writing anything to the database.
func SimulateLotteryPool(yesterdayNetCashQuota, carryoverInQuota int64) (*PoolGenerationResult, error) {
	cfg, err := GetLotteryConfig()
	if err != nil {
		return nil, err
	}
	var prizes []LotteryPrize
	if err := DB.Where("is_active = ?", true).Order("sort_order ASC, id ASC").Find(&prizes).Error; err != nil {
		return nil, err
	}
	periodDate := LotteryPeriodDate(common.GetTimestamp())
	res := ComputeLotteryPoolPlan(PoolGenerationInput{
		PeriodDate:            periodDate,
		YesterdayNetCashQuota: yesterdayCashOrDefault(yesterdayNetCashQuota, periodDate, cfg.ExcludeUserIDs()),
		CarryoverInQuota:      max(carryoverInQuota, 0),
		PoolRatio:             cfg.PoolRatio,
		MinPoolQuota:          cfg.MinPoolQuota,
		MaxPoolQuota:          cfg.MaxPoolQuota,
		AllowSubsidy:          cfg.AllowSubsidy,
		MaxSubsidyQuota:       cfg.MaxSubsidyQuota,
		Prizes:                prizes,
	})
	return &res, nil
}

func yesterdayCashOrDefault(override int64, todayDate string, exclude []int) int64 {
	if override >= 0 {
		return override
	}
	prev, err := LotteryPrevPeriodDate(todayDate)
	if err != nil {
		return 0
	}
	total, err := SumPeriodNetCashConsumption(prev, exclude)
	if err != nil {
		return 0
	}
	return total
}
