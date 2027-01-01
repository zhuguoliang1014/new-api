package controller

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type lotteryPublicPrizeItem struct {
	Id                    int64  `json:"id"`
	Category              string `json:"category"`
	PrizeType             string `json:"prize_type"`
	SkuCode               string `json:"sku_code"`
	Name                  string `json:"name"`
	FaceValueQuota        int64  `json:"face_value_quota"`
	TotalQty              int    `json:"total_qty"`
	RemainQty             int    `json:"remain_qty"`
	IsHighlight           bool   `json:"is_highlight"`
	MinYesterdayCashQuota int64  `json:"min_yesterday_cash_quota"`
	ExcludeBonusDraw      bool   `json:"exclude_bonus_draw"`
}

// GetLotteryPoolToday returns today's public prize pool snapshot, degradation flags,
// opening schedule, and live disclosure rules.
func GetLotteryPoolToday(c *gin.Context) {
	cfg, err := model.GetLotteryConfig()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	now := time.Now()
	openStatus, opensAtUnix, periodDate := model.GetLotteryOpenStatus(cfg, now)

	var pool *model.LotteryDailyPool
	var items []model.LotteryDailyPoolItem

	if openStatus != model.LotteryOpenStatusSettling {
		pool, items, err = model.EnsureTodayLotteryPool()
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			common.ApiError(c, err)
			return
		}
	}

	dynamicPrizes := make([]lotteryPublicPrizeItem, 0)
	fixedPrizes := make([]lotteryPublicPrizeItem, 0)
	var totalPoolQuota int64
	hasDynamic := false
	bannerNotice := ""

	if pool != nil {
		totalPoolQuota = pool.TotalBudgetQuota + pool.SubsidyUsedQuota
		hasDynamic = pool.HasDynamicPrizes
		bannerNotice = pool.BannerNotice
		for _, item := range items {
			// The draw excludes zero-weight entries even when they have stock.
			if item.Weight <= 0 {
				continue
			}
			pub := lotteryPublicPrizeItem{
				Id:                    item.Id,
				Category:              item.Category,
				PrizeType:             item.PrizeType,
				SkuCode:               item.SkuCode,
				Name:                  item.Name,
				FaceValueQuota:        item.FaceValueQuota,
				TotalQty:              item.TotalQty,
				RemainQty:             item.RemainingQty,
				IsHighlight:           item.IsHighlight,
				MinYesterdayCashQuota: item.MinYesterdayCashQuota,
				ExcludeBonusDraw:      item.ExcludeBonusDraw,
			}
			if item.Category == model.LotteryPrizeCategoryDynamic {
				dynamicPrizes = append(dynamicPrizes, pub)
			} else {
				fixedPrizes = append(fixedPrizes, pub)
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"period_date":              periodDate,
			"total_pool_quota":         totalPoolQuota,
			"yesterday_net_cash_quota": poolYesterdayCash(pool),
			"pool_ratio":               cfg.PoolRatio,
			"has_dynamic_prizes":       hasDynamic,
			"dynamic_prizes":           dynamicPrizes,
			"fixed_prizes":             fixedPrizes,
			"banner_notice":            bannerNotice,
			"open_status":              openStatus,
			"opens_at_unix":            opensAtUnix,
			"draw_start_hour":          cfg.DrawStartHour,
			"draw_start_minute":        cfg.DrawStartMinute,
			"base_win_rate":            cfg.BaseWinRate,
			"tier_bonus_step":          cfg.TierBonusStep,
			"max_win_rate":             cfg.MaxWinRate,
			"min_win_rate_ratio":       cfg.MinWinRateRatio,
			"draw_count_bonus_step":    cfg.DrawCountBonusStep,
			"fixed_win_decay_step":     cfg.FixedWinDecayStep,
			"dynamic_win_decay_step":   cfg.DynamicWinDecayStep,
			"miss_bonus_from_floor":    cfg.MissBonusFromFloor,
			"dynamic_win_limit_daily":  cfg.DynamicWinLimitDaily,
			"daily_win_limit":          cfg.DailyWinLimit,
			"gift_expire_days":         int(model.GiftQuotaLifetime / 86400),
			"tiers":                    cfg.Tiers(),
			"visibility":               cfg.Visibility,
			"pool_ready":               pool != nil,
		},
	})
}

func poolYesterdayCash(pool *model.LotteryDailyPool) int64 {
	if pool == nil {
		return 0
	}
	return pool.YesterdayNetCashQuota
}

// GetLotteryMe returns the authenticated user's consumption tier, dual buckets,
// personal win history, and recent anonymized winners.
func GetLotteryMe(c *gin.Context) {
	userId := c.GetInt("id")
	state, err := model.GetUserLotteryState(userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	limit := 20
	if l, err := strconv.Atoi(c.DefaultQuery("limit", "20")); err == nil && l > 0 && l <= 50 {
		limit = l
	}
	myRecords := []model.LotteryDrawRecord{}
	// Older clients still consume the mixed history. The new page loads wins on demand.
	if c.Query("history") != "none" {
		if err := model.DB.Where("user_id = ?", userId).Order("id DESC").Limit(limit).Find(&myRecords).Error; err != nil {
			common.ApiError(c, err)
			return
		}
	}
	winners, err := model.GetRecentMaskedWinners(20)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"state":          state,
			"my_records":     myRecords,
			"recent_winners": winners,
		},
	})
}

// GetLotteryWinnings returns only the signed-in user's awarded prizes.
func GetLotteryWinnings(c *gin.Context) {
	beforeID, err := strconv.ParseInt(c.DefaultQuery("before_id", "0"), 10, 64)
	if err != nil || beforeID < 0 {
		common.ApiError(c, common.NewMessage("Invalid request parameter format"))
		return
	}
	page, err := model.ListLotteryWinnings(c.GetInt("id"), beforeID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": page})
}

// ExecuteLotteryDraw runs one atomic draw for the authenticated user.
func ExecuteLotteryDraw(c *gin.Context) {
	userId := c.GetInt("id")
	res, err := model.ExecuteLotteryDraw(userId)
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
