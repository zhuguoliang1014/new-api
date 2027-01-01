package controller

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// AdminGetLotteryConfig returns the singleton lottery configuration.
func AdminGetLotteryConfig(c *gin.Context) {
	cfg, err := model.GetLotteryConfig()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	balanceUnitPrice := operation_setting.Price
	if isHupijiaoTopUpEnabled() && !(isEpayTopUpEnabled() && operation_setting.ContainsPayMethod(model.PaymentMethodAlipay)) {
		balanceUnitPrice = setting.HupijiaoPrice
	}
	if balanceUnitPrice <= 0 {
		balanceUnitPrice = 1.0
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"config":             cfg.ToView(),
			"balance_unit_price": balanceUnitPrice,
		},
	})
}

// AdminUpdateLotteryConfig validates and saves global lottery settings including page visibility.
func AdminUpdateLotteryConfig(c *gin.Context) {
	var req model.LotteryConfigView
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid lottery configuration payload")
		return
	}
	cfg, err := model.SaveLotteryConfig(req, c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordAuditLog(c, model.AuditLog{
		UserId:    c.GetInt("id"),
		ActorRole: c.GetInt("role"),
		Category:  model.AuditCategoryOperation,
		Action:    "lottery.config_updated",
		Success:   true,
		Content:   fmt.Sprintf("visibility=%s base=%.2f step=%.2f max=%.2f floor_ratio=%.2f draw_step=%.2f fixed_decay=%.2f dyn_decay=%.2f miss_from_floor=%t daily_win_limit=%d open=%02d:%02d", cfg.Visibility, cfg.BaseWinRate, cfg.TierBonusStep, cfg.MaxWinRate, cfg.MinWinRateRatio, cfg.DrawCountBonusStep, cfg.FixedWinDecayStep, cfg.DynamicWinDecayStep, cfg.MissBonusFromFloor, cfg.DailyWinLimit, cfg.DrawStartHour, cfg.DrawStartMinute),
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    cfg.ToView(),
	})
}

// AdminListLotteryPrizes returns all configured dynamic and fixed prizes plus reference plan prices.
func AdminListLotteryPrizes(c *gin.Context) {
	var prizes []model.LotteryPrize
	if err := model.DB.Order("category DESC, sort_order ASC, id ASC").Find(&prizes).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	var plans []model.SubscriptionPlan
	_ = model.DB.Order("sort_order ASC, id ASC").Find(&plans).Error
	balanceUnitPrice := operation_setting.Price
	if isHupijiaoTopUpEnabled() && !(isEpayTopUpEnabled() && operation_setting.ContainsPayMethod(model.PaymentMethodAlipay)) {
		balanceUnitPrice = setting.HupijiaoPrice
	}
	if balanceUnitPrice <= 0 {
		balanceUnitPrice = 1.0
	}
	type planRef struct {
		Id                 int     `json:"id"`
		Title              string  `json:"title"`
		PriceCNY           float64 `json:"price_cny"`
		SuggestedCostQuota int64   `json:"suggested_cost_quota"`
		Enabled            bool    `json:"enabled"`
	}
	planRefs := make([]planRef, 0, len(plans))
	for _, p := range plans {
		planRefs = append(planRefs, planRef{
			Id:                 p.Id,
			Title:              p.Title,
			PriceCNY:           p.PriceCNY,
			SuggestedCostQuota: model.ComputeSubscriptionCostQuotaFromCNY(p.PriceCNY, balanceUnitPrice),
			Enabled:            p.Enabled,
		})
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"prizes":             prizes,
			"plans":              planRefs,
			"balance_unit_price": balanceUnitPrice,
		},
	})
}

type lotteryPrizeRequest struct {
	Category              string  `json:"category"`
	PrizeType             string  `json:"prize_type"`
	SkuCode               string  `json:"sku_code"`
	Name                  string  `json:"name"`
	PlanID                int     `json:"plan_id"`
	FaceValueQuota        int64   `json:"face_value_quota"`
	CostValueQuota        int64   `json:"cost_value_quota"`
	MaxQuantity           int     `json:"max_quantity"`
	MinQuantity           int     `json:"min_quantity"`
	BudgetRatio           float64 `json:"budget_ratio"`
	Weight                int     `json:"weight"`
	IsActive              bool    `json:"is_active"`
	SortOrder             int     `json:"sort_order"`
	MinYesterdayCashQuota int64   `json:"min_yesterday_cash_quota"`
	ExcludeBonusDraw      bool    `json:"exclude_bonus_draw"`
	ReleaseScheduleJSON   string  `json:"release_schedule_json"`
	ConfirmBelowFaceValue bool    `json:"confirm_below_face_value"`
}

func (r *lotteryPrizeRequest) toModel() *model.LotteryPrize {
	planID := r.PlanID
	faceValueQuota := r.FaceValueQuota
	if r.PrizeType == model.LotteryPrizeTypeGiftBalance {
		planID = 0
	} else if r.PrizeType == model.LotteryPrizeTypeSubscription {
		faceValueQuota = 0
	}
	return &model.LotteryPrize{
		Category:              r.Category,
		PrizeType:             r.PrizeType,
		SkuCode:               r.SkuCode,
		Name:                  r.Name,
		PlanID:                planID,
		FaceValueQuota:        faceValueQuota,
		CostValueQuota:        r.CostValueQuota,
		MaxQuantity:           r.MaxQuantity,
		MinQuantity:           r.MinQuantity,
		BudgetRatio:           r.BudgetRatio,
		Weight:                r.Weight,
		IsActive:              r.IsActive,
		SortOrder:             r.SortOrder,
		MinYesterdayCashQuota: r.MinYesterdayCashQuota,
		ExcludeBonusDraw:      r.ExcludeBonusDraw,
		ReleaseScheduleJSON:   r.ReleaseScheduleJSON,
	}
}

// AdminCreateLotteryPrize creates a new prize template after safeguard validation.
func AdminCreateLotteryPrize(c *gin.Context) {
	var req lotteryPrizeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid prize payload")
		return
	}
	prize := req.toModel()
	if err := model.ValidateLotteryPrize(prize, req.ConfirmBelowFaceValue); err != nil {
		common.ApiError(c, err)
		return
	}
	now := common.GetTimestamp()
	prize.CreatedAt = now
	prize.UpdatedAt = now
	if err := model.DB.Create(prize).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordAuditLog(c, model.AuditLog{
		UserId:    c.GetInt("id"),
		ActorRole: c.GetInt("role"),
		Category:  model.AuditCategoryOperation,
		Action:    "lottery.prize_created",
		Success:   true,
		Content:   fmt.Sprintf("id=%d category=%s type=%s name=%s cost_quota=%d", prize.Id, prize.Category, prize.PrizeType, prize.Name, prize.CostValueQuota),
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    prize,
	})
}

// AdminUpdateLotteryPrize updates an existing prize template after safeguard validation.
func AdminUpdateLotteryPrize(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		common.ApiErrorT(c, "Invalid prize ID")
		return
	}
	var existing model.LotteryPrize
	if err := model.DB.First(&existing, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			common.ApiErrorT(c, "Prize not found")
			return
		}
		common.ApiError(c, err)
		return
	}
	var req lotteryPrizeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid prize payload")
		return
	}
	updated := req.toModel()
	if err := model.ValidateLotteryPrize(updated, req.ConfirmBelowFaceValue); err != nil {
		common.ApiError(c, err)
		return
	}
	updated.Id = existing.Id
	updated.CreatedAt = existing.CreatedAt
	updated.UpdatedAt = common.GetTimestamp()
	if err := model.DB.Model(&model.LotteryPrize{}).Where("id = ?", id).Select("*").Updates(updated).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordAuditLog(c, model.AuditLog{
		UserId:    c.GetInt("id"),
		ActorRole: c.GetInt("role"),
		Category:  model.AuditCategoryOperation,
		Action:    "lottery.prize_updated",
		Success:   true,
		Content:   fmt.Sprintf("id=%d category=%s type=%s name=%s cost_quota=%d active=%t", updated.Id, updated.Category, updated.PrizeType, updated.Name, updated.CostValueQuota, updated.IsActive),
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    updated,
	})
}

// AdminDeleteLotteryPrize deletes a prize template (historical pool snapshots remain intact).
func AdminDeleteLotteryPrize(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		common.ApiErrorT(c, "Invalid prize ID")
		return
	}
	if err := model.DB.Delete(&model.LotteryPrize{}, id).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordAuditLog(c, model.AuditLog{
		UserId:    c.GetInt("id"),
		ActorRole: c.GetInt("role"),
		Category:  model.AuditCategoryOperation,
		Action:    "lottery.prize_deleted",
		Success:   true,
		Content:   fmt.Sprintf("id=%d", id),
	})
	common.ApiSuccessT(c, "Prize deleted", nil)
}

// AdminGetLotteryPoolToday returns today's (or requested period_date's) pool distribution and reconciliation.
func AdminGetLotteryPoolToday(c *gin.Context) {
	periodDate := strings.TrimSpace(c.Query("period_date"))
	detail, err := model.GetLotteryPoolAdminDetail(periodDate)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    detail,
	})
}

// AdminListLotteryPools returns recent daily pool snapshots.
func AdminListLotteryPools(c *gin.Context) {
	limit := 30
	if l, err := strconv.Atoi(c.DefaultQuery("limit", "30")); err == nil && l > 0 && l <= 180 {
		limit = l
	}
	var pools []model.LotteryDailyPool
	if err := model.DB.Order("period_date DESC").Limit(limit).Find(&pools).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    pools,
	})
}

// AdminGenerateLotteryPool manually generates or regenerates (only if 0 draws occurred) a daily pool snapshot.
func AdminGenerateLotteryPool(c *gin.Context) {
	var req struct {
		PeriodDate string `json:"period_date"`
		Force      bool   `json:"force"`
	}
	_ = c.ShouldBindJSON(&req)
	periodDate := strings.TrimSpace(req.PeriodDate)
	if periodDate == "" {
		periodDate = model.LotteryPeriodDate(common.GetTimestamp())
	}
	if _, _, err := model.GenerateLotteryPoolForDate(periodDate, req.Force); err != nil {
		common.ApiError(c, err)
		return
	}
	detail, err := model.GetLotteryPoolAdminDetail(periodDate)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordAuditLog(c, model.AuditLog{
		UserId:    c.GetInt("id"),
		ActorRole: c.GetInt("role"),
		Category:  model.AuditCategoryOperation,
		Action:    "lottery.pool_generated",
		Success:   true,
		Content:   fmt.Sprintf("period_date=%s force=%t", periodDate, req.Force),
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    detail,
	})
}

// AdminSimulateLotteryPool previews prize distribution using live prizes & config without saving.
func AdminSimulateLotteryPool(c *gin.Context) {
	var req struct {
		YesterdayNetCashQuota *int64 `json:"yesterday_net_cash_quota"`
		CarryoverInQuota      int64  `json:"carryover_in_quota"`
	}
	_ = c.ShouldBindJSON(&req)
	var cashOverride int64 = -1
	if req.YesterdayNetCashQuota != nil {
		cashOverride = *req.YesterdayNetCashQuota
	}
	res, err := model.SimulateLotteryPool(cashOverride, req.CarryoverInQuota)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    res,
	})
}

// AdminReplenishLotteryPool previews or applies an incremental budget replenishment
// to today's active prize pool while preserving issued draw records.
func AdminReplenishLotteryPool(c *gin.Context) {
	var req struct {
		PeriodDate  string `json:"period_date"`
		BudgetQuota int64  `json:"budget_quota"`
		Preview     bool   `json:"preview"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid replenish payload")
		return
	}
	if req.Preview {
		plan, err := model.SimulateLotteryReplenish(req.BudgetQuota)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "",
			"data": gin.H{
				"preview": plan,
			},
		})
		return
	}
	periodDate := strings.TrimSpace(req.PeriodDate)
	if periodDate == "" {
		periodDate = model.LotteryPeriodDate(common.GetTimestamp())
	}
	_, _, plan, err := model.ReplenishLotteryPoolForDate(periodDate, req.BudgetQuota, c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	detail, err := model.GetLotteryPoolAdminDetail(periodDate)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	unusedQuota := max(req.BudgetQuota-plan.AllocatedQuota, 0)
	model.RecordAuditLog(c, model.AuditLog{
		UserId:    c.GetInt("id"),
		ActorRole: c.GetInt("role"),
		Category:  model.AuditCategoryOperation,
		Action:    "lottery.pool_replenished",
		Success:   true,
		Content:   fmt.Sprintf("period_date=%s input_quota=%d allocated_quota=%d unused_quota=%d", periodDate, req.BudgetQuota, plan.AllocatedQuota, unusedQuota),
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"detail":  detail,
			"preview": plan,
		},
	})
}

// AdminGrantLotteryDraws grants bonus draws directly to a specified user (by user_id or username).
func AdminGrantLotteryDraws(c *gin.Context) {
	var req struct {
		UserID     int    `json:"user_id"`
		Username   string `json:"username"`
		Count      int    `json:"count"`
		ExpireDays int    `json:"expire_days"`
		Note       string `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid grant payload")
		return
	}
	targetUserID := req.UserID
	if targetUserID <= 0 {
		username := strings.TrimSpace(req.Username)
		if username == "" {
			common.ApiErrorT(c, "User not found")
			return
		}
		var user model.User
		if err := model.DB.Select("id").Where("username = ?", username).First(&user).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				common.ApiErrorT(c, "User not found")
			} else {
				common.ApiError(c, err)
			}
			return
		}
		targetUserID = user.Id
	}
	bucket, err := model.GrantBonusDrawsAdmin(targetUserID, req.Count, req.ExpireDays, req.Note, "")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordAuditLog(c, model.AuditLog{
		UserId:    c.GetInt("id"),
		ActorRole: c.GetInt("role"),
		Category:  model.AuditCategoryOperation,
		Action:    "lottery.draws_granted",
		Success:   true,
		Content:   fmt.Sprintf("target_user_id=%d count=%d expire_days=%d", targetUserID, req.Count, req.ExpireDays),
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    bucket,
	})
}

// AdminListLotteryBatches lists lazy-claimed global grant batches.
func AdminListLotteryBatches(c *gin.Context) {
	var batches []model.LotteryGlobalBatch
	if err := model.DB.Order("id DESC").Limit(100).Find(&batches).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    batches,
	})
}

// AdminCreateLotteryBatch creates a new lazy-claimed global grant batch.
func AdminCreateLotteryBatch(c *gin.Context) {
	var req struct {
		Title             string `json:"title"`
		BucketType        string `json:"bucket_type"`
		DrawCount         int    `json:"draw_count"`
		ExpiresAt         int64  `json:"expires_at"`
		RequireActiveDays int    `json:"require_active_days"`
		RequireHasTopup   bool   `json:"require_has_topup"`
		MaxClaims         int    `json:"max_claims"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid batch payload")
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		common.ApiErrorT(c, "Batch title is required")
		return
	}
	if req.BucketType != model.LotteryBucketDaily && req.BucketType != model.LotteryBucketBonus {
		req.BucketType = model.LotteryBucketBonus
	}
	if req.DrawCount <= 0 || req.DrawCount > 100 {
		common.ApiErrorT(c, "Invalid draw count")
		return
	}
	if req.ExpiresAt < 0 || req.RequireActiveDays < 0 || req.RequireActiveDays > 365 || req.MaxClaims < 0 {
		common.ApiErrorT(c, "Invalid batch eligibility criteria")
		return
	}
	batch := model.LotteryGlobalBatch{
		Title:             title,
		BucketType:        req.BucketType,
		DrawCount:         req.DrawCount,
		ExpiresAt:         req.ExpiresAt,
		RequireActiveDays: req.RequireActiveDays,
		RequireHasTopup:   req.RequireHasTopup,
		MaxClaims:         req.MaxClaims,
		IsActive:          true,
		CreatedBy:         c.GetInt("id"),
		CreatedAt:         common.GetTimestamp(),
	}
	if err := model.DB.Create(&batch).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordAuditLog(c, model.AuditLog{
		UserId:    c.GetInt("id"),
		ActorRole: c.GetInt("role"),
		Category:  model.AuditCategoryOperation,
		Action:    "lottery.batch_created",
		Success:   true,
		Content:   fmt.Sprintf("id=%d title=%s bucket=%s count=%d max_claims=%d expires_at=%d", batch.Id, batch.Title, batch.BucketType, batch.DrawCount, batch.MaxClaims, batch.ExpiresAt),
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    batch,
	})
}

// AdminToggleLotteryBatch activates or deactivates a global batch.
func AdminToggleLotteryBatch(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		common.ApiErrorT(c, "Invalid batch ID")
		return
	}
	var req struct {
		IsActive bool `json:"is_active"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid payload")
		return
	}
	if err := model.DB.Model(&model.LotteryGlobalBatch{}).Where("id = ?", id).Update("is_active", req.IsActive).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordAuditLog(c, model.AuditLog{
		UserId:    c.GetInt("id"),
		ActorRole: c.GetInt("role"),
		Category:  model.AuditCategoryOperation,
		Action:    "lottery.batch_toggled",
		Success:   true,
		Content:   fmt.Sprintf("id=%d is_active=%t", id, req.IsActive),
	})
	common.ApiSuccessT(c, "Batch updated", nil)
}

// AdminListLotteryRecords returns paginated draw records with optional date/user/won filters.
func AdminListLotteryRecords(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("p", "1"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	query := model.DB.Model(&model.LotteryDrawRecord{})
	if d := strings.TrimSpace(c.Query("period_date")); d != "" {
		query = query.Where("period_date = ?", d)
	}
	if uidStr := strings.TrimSpace(c.Query("user_id")); uidStr != "" {
		if uid, err := strconv.Atoi(uidStr); err == nil && uid > 0 {
			query = query.Where("user_id = ?", uid)
		}
	}
	if c.Query("won_only") == "true" {
		query = query.Where("won = ?", true)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	var items []model.LotteryDrawRecord
	if err := query.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"items":     items,
			"total":     total,
			"page":      page,
			"page_size": pageSize,
		},
	})
}
