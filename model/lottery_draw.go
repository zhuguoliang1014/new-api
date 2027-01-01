package model

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// effectivePrizeWeight returns weight * remainingQty clamped to [0, math.MaxInt64].
func effectivePrizeWeight(weight, remainingQty int) int64 {
	if weight <= 0 || remainingQty <= 0 {
		return 0
	}
	w := int64(weight)
	r := int64(remainingQty)
	if w > math.MaxInt64/r {
		return math.MaxInt64
	}
	return w * r
}

// lotteryRandFloatFn returns a uniform float in [0, 1). Overridden only in deterministic tests.
var lotteryRandFloatFn = func() (float64, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1<<53))
	if err != nil {
		return 0, err
	}
	return float64(n.Int64()) / float64(1<<53), nil
}

// GetLotteryOpenStatus computes the current UTC+8 lottery phase:
//   - 00:00:00 - 00:04:59: "settling"
//   - 00:05:00 - DrawStartHour:DrawStartMinute-1s (default 06:00): "waiting_open"
//   - >= DrawStartHour:DrawStartMinute: "open"
func GetLotteryOpenStatus(cfg *LotteryConfig, now time.Time) (status string, opensAtUnix int64, periodDate string) {
	loc := LotteryTimezone()
	local := now.In(loc)
	periodDate = local.Format("2006-01-02")

	startHour, startMin := 6, 0
	if cfg != nil {
		startHour = cfg.DrawStartHour
		startMin = cfg.DrawStartMinute
	}
	if startHour == 0 && startMin < LotterySettlementMinutes {
		startMin = LotterySettlementMinutes
	}
	settleEnd := time.Date(local.Year(), local.Month(), local.Day(), 0, LotterySettlementMinutes, 0, 0, loc)
	openAt := time.Date(local.Year(), local.Month(), local.Day(), startHour, startMin, 0, 0, loc)
	opensAtUnix = openAt.Unix()

	if local.Before(settleEnd) {
		return LotteryOpenStatusSettling, opensAtUnix, periodDate
	}
	if local.Before(openAt) {
		return LotteryOpenStatusWaitingOpen, opensAtUnix, periodDate
	}
	return LotteryOpenStatusOpen, opensAtUnix, periodDate
}

// GrantOrderBonusDrawsTx idempotently grants bonus draw chances after a paid top-up
// or paid subscription order completes. Runs inside a savepoint so a missing lottery
// table in isolated payment tests never aborts checkout completion.
func GrantOrderBonusDrawsTx(tx *gorm.DB, userID int, orderKind string, tradeNo string, amountCNY float64, nowUnix int64) {
	if tx == nil || userID <= 0 || tradeNo == "" || amountCNY <= 0 {
		return
	}
	err := tx.Transaction(func(db *gorm.DB) error {
		var cfg LotteryConfig
		cfgErr := db.First(&cfg, LotteryConfigID).Error
		if errors.Is(cfgErr, gorm.ErrRecordNotFound) {
			return nil
		}
		if cfgErr != nil {
			return cfgErr
		}
		normalizeLotteryConfig(&cfg)
		rules := cfg.OrderBonusRules()

		var draws int
		switch orderKind {
		case "topup":
			if !rules.TopupEnabled || rules.TopupDraws <= 0 || amountCNY < rules.TopupMinCNY {
				return nil
			}
			draws = rules.TopupDraws
		case "subscription":
			if !rules.SubscriptionEnabled || rules.SubscriptionDraws <= 0 || amountCNY < rules.SubscriptionMinCNY {
				return nil
			}
			draws = rules.SubscriptionDraws
		default:
			return nil
		}

		idemKey := fmt.Sprintf("lottery_grant_%s_%s", orderKind, tradeNo)
		var existing LotteryBonusBucket
		if err := db.Where("idempotency_key = ?", idemKey).First(&existing).Error; err == nil {
			return nil
		}
		var expiresAt int64
		if rules.BonusExpireDays > 0 {
			expiresAt = nowUnix + int64(rules.BonusExpireDays)*86400
		}
		return db.Create(&LotteryBonusBucket{
			UserID:         userID,
			Source:         orderKind,
			IdempotencyKey: idemKey,
			Granted:        draws,
			Remaining:      draws,
			ExpiresAt:      expiresAt,
			Note:           fmt.Sprintf("Order %s bonus", tradeNo),
			CreatedAt:      nowUnix,
		}).Error
	})
	if err != nil {
		common.SysError(common.LogText("lottery order bonus grant failed: user=%d trade=%s err=%s", userID, tradeNo, err.Error()))
	}
}

const maxLotteryDrawsPerPlan = 1000

// ValidateLotteryDraws keeps per-plan bonus lottery draw grants within bounds.
func (p *SubscriptionPlan) ValidateLotteryDraws() error {
	if p.LotteryDraws < 0 || p.LotteryDraws > maxLotteryDrawsPerPlan {
		return common.NewMessage("Bonus lottery draws must be an integer between 0 and 1000")
	}
	return nil
}

// GrantPlanBonusDrawsTx idempotently grants per-plan bonus lottery draws after a
// paid subscription order completes. Runs inside a savepoint so isolated tests
// without lottery tables migrated never abort subscription fulfillment.
func GrantPlanBonusDrawsTx(tx *gorm.DB, userID int, planID int, planTitle string, orderID int, quantity int, draws int, nowUnix int64) {
	if tx == nil || userID <= 0 || orderID <= 0 || draws <= 0 {
		return
	}
	err := tx.Transaction(func(db *gorm.DB) error {
		idemKey := fmt.Sprintf("lottery_plan_order_%d", orderID)
		var existing LotteryBonusBucket
		if err := db.Where("idempotency_key = ?", idemKey).First(&existing).Error; err == nil {
			return nil
		}
		expireDays := 7
		var cfg LotteryConfig
		cfgErr := db.First(&cfg, LotteryConfigID).Error
		if cfgErr == nil {
			normalizeLotteryConfig(&cfg)
			expireDays = cfg.OrderBonusRules().BonusExpireDays
		} else if !errors.Is(cfgErr, gorm.ErrRecordNotFound) {
			return cfgErr
		}
		var expiresAt int64
		if expireDays > 0 {
			expiresAt = nowUnix + int64(expireDays)*86400
		}
		return db.Create(&LotteryBonusBucket{
			UserID:         userID,
			Source:         "subscription_plan",
			IdempotencyKey: idemKey,
			Granted:        draws,
			Remaining:      draws,
			ExpiresAt:      expiresAt,
			Note:           fmt.Sprintf("Plan %s (x%d) bonus", planTitle, quantity),
			CreatedAt:      nowUnix,
		}).Error
	})
	if err != nil {
		common.SysError(common.LogText("lottery plan bonus grant failed: user=%d plan=%d order=%d err=%s", userID, planID, orderID, err.Error()))
	}
}

// GrantBonusDrawsAdmin adds bonus draws to a user with an idempotency key.
func GrantBonusDrawsAdmin(userID, count, expireDays int, note, idempotencyKey string) (*LotteryBonusBucket, error) {
	if userID <= 0 || count <= 0 || count > 1000 {
		return nil, common.NewMessage("Invalid draw grant count")
	}
	if expireDays < 0 || expireDays > 3650 {
		return nil, common.NewMessage("Invalid expiration days")
	}
	if strings.TrimSpace(idempotencyKey) == "" {
		idempotencyKey = fmt.Sprintf("lottery_admin_%d_%s", userID, common.NewRequestId())
	}
	var bucket LotteryBonusBucket
	err := DB.Transaction(func(tx *gorm.DB) error {
		var user User
		if err := tx.Select("id").First(&user, userID).Error; err != nil {
			return common.NewMessage("User not found")
		}
		var existing LotteryBonusBucket
		if err := tx.Where("idempotency_key = ?", idempotencyKey).First(&existing).Error; err == nil {
			bucket = existing
			return nil
		}
		now := common.GetTimestamp()
		var expiresAt int64
		if expireDays > 0 {
			expiresAt = now + int64(expireDays)*86400
		}
		bucket = LotteryBonusBucket{
			UserID:         userID,
			Source:         "admin",
			IdempotencyKey: idempotencyKey,
			Granted:        count,
			Remaining:      count,
			ExpiresAt:      expiresAt,
			Note:           strings.TrimSpace(note),
			CreatedAt:      now,
		}
		return tx.Create(&bucket).Error
	})
	if err != nil {
		return nil, err
	}
	return &bucket, nil
}

// SyncUserLotteryStateTx lazily resets daily_quota on a new period, grants the user's
// qualifying daily draw based on yesterday's cash-equivalent consumption, and claims any
// eligible active global batches. When fallbackCash is non-nil, it is used instead of
// querying lottery_daily_consumptions (cold-start LOG_DB fallback computed outside the tx).
func SyncUserLotteryStateTx(tx *gorm.DB, userID int, cfg *LotteryConfig, nowUnix int64, fallbackCash ...int64) (*LotteryUserQuota, int64, error) {
	periodDate := LotteryPeriodDate(nowUnix)
	prevDate, err := LotteryPrevPeriodDate(periodDate)
	if err != nil {
		return nil, 0, err
	}

	var uq LotteryUserQuota
	err = lockForUpdate(tx).Where("user_id = ?", userID).First(&uq).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		uq = LotteryUserQuota{
			UserID:          userID,
			DailyPeriodDate: periodDate,
			UpdatedAt:       nowUnix,
		}
		if err := tx.Create(&uq).Error; err != nil {
			return nil, 0, err
		}
	} else if err != nil {
		return nil, 0, err
	}

	changed := false
	if uq.DailyPeriodDate != periodDate {
		uq.DailyPeriodDate = periodDate
		uq.DailyQuota = 0
		uq.DailyGranted = false
		uq.DailyDrawnCount = 0
		uq.DailyDynamicWin = 0
		uq.DailyFixedWin = 0
		uq.DailyMissStreak = 0
		changed = true
	}

	var yesterdayCash int64
	if len(fallbackCash) > 0 {
		yesterdayCash = max(fallbackCash[0], 0)
	} else {
		var cons LotteryDailyConsumption
		consErr := tx.Where("period_date = ? AND user_id = ?", prevDate, userID).First(&cons).Error
		if consErr == nil {
			yesterdayCash = max(cons.NetCashQuota, 0)
		} else if !errors.Is(consErr, gorm.ErrRecordNotFound) {
			return nil, 0, consErr
		}
	}

	if !uq.DailyGranted {
		_, tierIdx, dailyDraws, _, _ := EvaluateUserTier(cfg.Tiers(), yesterdayCash)
		if tierIdx >= 0 && dailyDraws > 0 {
			uq.DailyQuota += dailyDraws
		}
		uq.DailyGranted = true
		changed = true
	}

	// Lazy global batch claims.
	var batches []LotteryGlobalBatch
	if err := tx.Where("is_active = ? AND (expires_at = 0 OR expires_at > ?)", true, nowUnix).
		Order("id ASC").Find(&batches).Error; err != nil {
		return nil, 0, err
	}
	for _, batch := range batches {
		if batch.DrawCount <= 0 {
			continue
		}
		var claimCount int64
		if err := tx.Model(&LotteryGlobalBatchClaim{}).
			Where("batch_id = ? AND user_id = ?", batch.Id, userID).
			Count(&claimCount).Error; err != nil {
			return nil, 0, err
		}
		if claimCount > 0 {
			continue
		}
		if !userMeetsBatchCriteriaTx(tx, userID, batch, nowUnix) {
			continue
		}
		upd := tx.Model(&LotteryGlobalBatch{}).
			Where("id = ? AND is_active = ? AND (max_claims = 0 OR claimed_count < max_claims)", batch.Id, true).
			Update("claimed_count", gorm.Expr("claimed_count + 1"))
		if upd.Error != nil {
			return nil, 0, upd.Error
		}
		if upd.RowsAffected == 0 {
			continue
		}
		if err := tx.Create(&LotteryGlobalBatchClaim{
			BatchID:   batch.Id,
			UserID:    userID,
			ClaimedAt: nowUnix,
		}).Error; err != nil {
			return nil, 0, err
		}
		if batch.BucketType == LotteryBucketDaily {
			uq.DailyQuota += batch.DrawCount
			changed = true
		} else {
			idemKey := fmt.Sprintf("lottery_batch_%d_user_%d", batch.Id, userID)
			if err := tx.Create(&LotteryBonusBucket{
				UserID:         userID,
				Source:         "batch",
				IdempotencyKey: idemKey,
				Granted:        batch.DrawCount,
				Remaining:      batch.DrawCount,
				ExpiresAt:      batch.ExpiresAt,
				Note:           batch.Title,
				CreatedAt:      nowUnix,
			}).Error; err != nil {
				return nil, 0, err
			}
		}
	}

	if changed {
		uq.UpdatedAt = nowUnix
		if err := tx.Save(&uq).Error; err != nil {
			return nil, 0, err
		}
	}
	return &uq, yesterdayCash, nil
}

func userMeetsBatchCriteriaTx(tx *gorm.DB, userID int, batch LotteryGlobalBatch, nowUnix int64) bool {
	if batch.RequireActiveDays > 0 {
		cutoffDate := time.Unix(nowUnix, 0).In(LotteryTimezone()).AddDate(0, 0, -batch.RequireActiveDays).Format("2006-01-02")
		var cnt int64
		if err := tx.Model(&LotteryDailyConsumption{}).
			Where("user_id = ? AND period_date >= ? AND net_cash_quota > 0", userID, cutoffDate).
			Count(&cnt).Error; err != nil || cnt == 0 {
			return false
		}
	}
	if batch.RequireHasTopup {
		var topupCnt, subCnt int64
		_ = tx.Model(&TopUp{}).Where("user_id = ? AND status = ? AND money > 0", userID, common.TopUpStatusSuccess).Count(&topupCnt).Error
		if topupCnt == 0 {
			_ = tx.Model(&SubscriptionOrder{}).Where("user_id = ? AND status = ? AND money > 0 AND payment_provider <> ?", userID, common.TopUpStatusSuccess, PaymentProviderBalance).Count(&subCnt).Error
		}
		if topupCnt == 0 && subCnt == 0 {
			return false
		}
	}
	return true
}

// LotteryUserState summarizes a user's current lottery eligibility, dual buckets, and win rate.
type LotteryUserState struct {
	PeriodDate           string              `json:"period_date"`
	YesterdayCashQuota   int64               `json:"yesterday_cash_quota"`
	TierName             string              `json:"tier_name"`
	TierIndex            int                 `json:"tier_index"`
	NextTierName         string              `json:"next_tier_name"`
	NextTierMinQuota     int64               `json:"next_tier_min_quota"`
	DailyQuota           int                 `json:"daily_quota"`
	BonusQuota           int                 `json:"bonus_quota"`
	NearestBonusExpiry   int64               `json:"nearest_bonus_expiry"` // 0 = never expires or none
	DrawnCountToday      int                 `json:"drawn_count_today"`
	DynamicWinsToday     int                 `json:"dynamic_wins_today"`
	FixedWinsToday       int                 `json:"fixed_wins_today"`
	WinsToday            int                 `json:"wins_today"`
	MissStreakToday      int                 `json:"miss_streak_today"`
	DynamicWinLimitDaily int                 `json:"dynamic_win_limit_daily"`
	DailyWinLimit        int                 `json:"daily_win_limit"`
	EffectiveWinRate     float64             `json:"effective_win_rate"`
	OpenStatus           string              `json:"open_status"`
	OpensAtUnix          int64               `json:"opens_at_unix"`
	Tiers                []LotteryTierConfig `json:"tiers"`
}

// GetUserLotteryState syncs lazy daily/batch grants and returns the user's dashboard snapshot.
func GetUserLotteryState(userID int) (*LotteryUserState, error) {
	cfg, err := GetLotteryConfig()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	nowUnix := now.Unix()
	openStatus, opensAtUnix, periodDate := GetLotteryOpenStatus(cfg, now)

	// Precompute cold-start LOG_DB fallback outside the row-lock transaction.
	var fallbackCash []int64
	if prevDate, prevErr := LotteryPrevPeriodDate(periodDate); prevErr == nil {
		fb, used, fbErr := resolveUserPeriodCashFallback(prevDate, userID)
		if fbErr != nil {
			common.SysError(common.LogText("lottery cold-start fallback failed (state): user=%d date=%s err=%s", userID, prevDate, fbErr.Error()))
		} else if used {
			fallbackCash = []int64{fb}
		}
	}

	var state LotteryUserState
	err = DB.Transaction(func(tx *gorm.DB) error {
		uq, yesterdayCash, err := SyncUserLotteryStateTx(tx, userID, cfg, nowUnix, fallbackCash...)
		if err != nil {
			return err
		}
		if cfg.DailyWinLimit > 0 && uq.DailyFixedWin+uq.DailyDynamicWin >= cfg.DailyWinLimit {
			return common.NewMessage("Daily win limit reached")
		}
		var buckets []LotteryBonusBucket
		if err := tx.Where("user_id = ? AND remaining > 0 AND (expires_at = 0 OR expires_at > ?)", userID, nowUnix).
			Order("CASE WHEN expires_at = 0 THEN 1 ELSE 0 END ASC, expires_at ASC, id ASC").
			Find(&buckets).Error; err != nil {
			return err
		}
		var bonusTotal int
		var nearestExpiry int64
		for _, b := range buckets {
			bonusTotal += b.Remaining
			if b.ExpiresAt > 0 && (nearestExpiry == 0 || b.ExpiresAt < nearestExpiry) {
				nearestExpiry = b.ExpiresAt
			}
		}
		tiers := cfg.Tiers()
		tierName, tierIdx, _, nextMin, nextName := EvaluateUserTier(tiers, yesterdayCash)
		effectiveTierIdx := max(tierIdx, 0)
		state = LotteryUserState{
			PeriodDate:           periodDate,
			YesterdayCashQuota:   yesterdayCash,
			TierName:             tierName,
			TierIndex:            tierIdx,
			NextTierName:         nextName,
			NextTierMinQuota:     nextMin,
			DailyQuota:           uq.DailyQuota,
			BonusQuota:           bonusTotal,
			NearestBonusExpiry:   nearestExpiry,
			DrawnCountToday:      uq.DailyDrawnCount,
			DynamicWinsToday:     uq.DailyDynamicWin,
			FixedWinsToday:       uq.DailyFixedWin,
			WinsToday:            uq.DailyFixedWin + uq.DailyDynamicWin,
			MissStreakToday:      uq.DailyMissStreak,
			DynamicWinLimitDaily: cfg.DynamicWinLimitDaily,
			DailyWinLimit:        cfg.DailyWinLimit,
			EffectiveWinRate:     ComputeEffectiveWinRate(cfg, effectiveTierIdx, uq.DailyMissStreak, uq.DailyFixedWin, uq.DailyDynamicWin),
			OpenStatus:           openStatus,
			OpensAtUnix:          opensAtUnix,
			Tiers:                tiers,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &state, nil
}

// LotteryDrawResult is returned by ExecuteLotteryDraw.
type LotteryDrawResult struct {
	Record     LotteryDrawRecord `json:"record"`
	DailyQuota int               `json:"daily_quota"`
	BonusQuota int               `json:"bonus_quota"`
	NextRate   float64           `json:"next_effective_win_rate"`
}

// ExecuteLotteryDraw runs a single atomic, idempotent lottery draw for userID.
func ExecuteLotteryDraw(userID int) (*LotteryDrawResult, error) {
	cfg, err := GetLotteryConfig()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	nowUnix := now.Unix()
	openStatus, _, periodDate := GetLotteryOpenStatus(cfg, now)
	if openStatus == LotteryOpenStatusSettling {
		return nil, common.NewMessage("Daily pool settlement is in progress (00:00-00:05 UTC+8). Please try again shortly.")
	}
	if openStatus == LotteryOpenStatusWaitingOpen {
		return nil, common.NewMessage("Opens at {{time}} UTC+8", map[string]any{
			"time": fmt.Sprintf("%02d:%02d", cfg.DrawStartHour, cfg.DrawStartMinute),
		})
	}

	// Ensure today's pool exists before entering the draw lock transaction.
	if _, _, err := EnsureTodayLotteryPool(); err != nil {
		return nil, err
	}

	// Precompute cold-start LOG_DB fallback outside the row-lock transaction.
	var fallbackCash []int64
	if prevDate, prevErr := LotteryPrevPeriodDate(periodDate); prevErr == nil {
		fb, used, fbErr := resolveUserPeriodCashFallback(prevDate, userID)
		if fbErr != nil {
			common.SysError(common.LogText("lottery cold-start fallback failed (draw): user=%d date=%s err=%s", userID, prevDate, fbErr.Error()))
			return nil, common.NewMessage("Failed to load yesterday consumption, please try again")
		}
		if used {
			fallbackCash = []int64{fb}
		}
	}

	var result LotteryDrawResult
	var wonGiftQuota bool

	err = DB.Transaction(func(tx *gorm.DB) error {
		var user User
		if err := tx.Select("id", "username").First(&user, userID).Error; err != nil {
			return err
		}

		var pool LotteryDailyPool
		if err := tx.Where("period_date = ?", periodDate).First(&pool).Error; err != nil {
			return common.NewMessage("Today's prize pool is not ready yet")
		}

		uq, yesterdayCash, err := SyncUserLotteryStateTx(tx, userID, cfg, nowUnix, fallbackCash...)
		if err != nil {
			return err
		}
		if cfg.DailyWinLimit > 0 && uq.DailyFixedWin+uq.DailyDynamicWin >= cfg.DailyWinLimit {
			return common.NewMessage("Daily win limit reached")
		}

		// Consume daily_quota first, then earliest-expiring bonus bucket.
		bucketUsed := ""
		var bonusBucketID int64
		if uq.DailyQuota > 0 {
			uq.DailyQuota--
			bucketUsed = LotteryBucketDaily
		} else {
			var bucket LotteryBonusBucket
			err := lockForUpdate(tx).
				Where("user_id = ? AND remaining > 0 AND (expires_at = 0 OR expires_at > ?)", userID, nowUnix).
				Order("CASE WHEN expires_at = 0 THEN 1 ELSE 0 END ASC, expires_at ASC, id ASC").
				First(&bucket).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.NewMessage("No draw chances remaining")
			}
			if err != nil {
				return err
			}
			upd := tx.Model(&LotteryBonusBucket{}).
				Where("id = ? AND remaining > 0", bucket.Id).
				Update("remaining", gorm.Expr("remaining - 1"))
			if upd.Error != nil {
				return upd.Error
			}
			if upd.RowsAffected == 0 {
				return common.NewMessage("No draw chances remaining")
			}
			bucketUsed = LotteryBucketBonus
			bonusBucketID = bucket.Id
		}

		tierName, tierIdx, _, _, _ := EvaluateUserTier(cfg.Tiers(), yesterdayCash)
		effectiveTierIdx := max(tierIdx, 0)
		winRate := ComputeEffectiveWinRate(cfg, effectiveTierIdx, uq.DailyMissStreak, uq.DailyFixedWin, uq.DailyDynamicWin)

		drawSeq := uq.DailyDrawnCount + 1
		idemKey := fmt.Sprintf("lottery_%s_%d_%d", periodDate, userID, drawSeq)

		roll, err := lotteryRandFloatFn()
		if err != nil {
			return err
		}

		record := LotteryDrawRecord{
			PeriodDate:         periodDate,
			UserID:             userID,
			Username:           user.Username,
			DrawSeq:            drawSeq,
			IdempotencyKey:     idemKey,
			BucketUsed:         bucketUsed,
			BonusBucketID:      bonusBucketID,
			TierName:           tierName,
			TierIndex:          tierIdx,
			YesterdayCashQuota: yesterdayCash,
			EffectiveWinRate:   winRate,
			CreatedAt:          nowUnix,
		}

		// Two-step probability: Step 1 = win/loss, Step 2 = stock-weighted prize selection (weight * remaining_qty).
		// Retry with remaining in-stock candidates if another request claims the last unit.
		if roll < winRate {
			var candidates []LotteryDailyPoolItem
			query := tx.Where("pool_id = ? AND remaining_qty > 0 AND weight > 0 AND min_yesterday_cash_quota <= ?", pool.Id, yesterdayCash)
			if bucketUsed == LotteryBucketBonus {
				query = query.Where("exclude_bonus_draw = ?", false)
			}
			if cfg.DynamicWinLimitDaily > 0 && uq.DailyDynamicWin >= cfg.DynamicWinLimitDaily {
				query = query.Where("category <> ?", LotteryPrizeCategoryDynamic)
			}
			if err := query.Order("id ASC").Find(&candidates).Error; err != nil {
				return err
			}
			for len(candidates) > 0 {
				var totalWeight int64
				for _, c := range candidates {
					ew := effectivePrizeWeight(c.Weight, c.RemainingQty)
					if totalWeight > math.MaxInt64-ew {
						totalWeight = math.MaxInt64
					} else {
						totalWeight += ew
					}
				}
				if totalWeight <= 0 {
					break
				}
				pickRoll, err := lotteryRandFloatFn()
				if err != nil {
					return err
				}
				scaled := pickRoll * float64(totalWeight)
				var target int64
				if scaled >= float64(totalWeight) {
					target = totalWeight - 1
				} else if scaled > 0 {
					target = int64(scaled)
				}
				chosenIdx := 0
				var acc int64
				for i, c := range candidates {
					ew := effectivePrizeWeight(c.Weight, c.RemainingQty)
					if ew <= 0 {
						continue
					}
					if acc > math.MaxInt64-ew {
						acc = math.MaxInt64
					} else {
						acc += ew
					}
					if target < acc {
						chosenIdx = i
						break
					}
				}
				chosen := candidates[chosenIdx]
				upd := tx.Model(&LotteryDailyPoolItem{}).
					Where("id = ? AND remaining_qty > 0", chosen.Id).
					Updates(map[string]any{
						"remaining_qty": gorm.Expr("remaining_qty - 1"),
						"issued_qty":    gorm.Expr("issued_qty + 1"),
					})
				if upd.Error != nil {
					return upd.Error
				}
				if upd.RowsAffected == 0 {
					// Concurrent draw exhausted this prize; remove and retry remaining stock.
					candidates = append(candidates[:chosenIdx], candidates[chosenIdx+1:]...)
					continue
				}
				record.Won = true
				record.PoolItemID = chosen.Id
				record.PrizeCategory = chosen.Category
				record.PrizeType = chosen.PrizeType
				record.PrizeName = chosen.Name
				record.FaceValueQuota = chosen.FaceValueQuota
				record.CostValueQuota = chosen.CostValueQuota
				record.PlanID = chosen.PlanID

				if chosen.PrizeType == LotteryPrizeTypeGiftBalance {
					gift, err := GrantGiftQuotaTx(tx, userID, int(chosen.FaceValueQuota), "lottery", idemKey, nowUnix)
					if err != nil {
						return err
					}
					record.FulfillmentRef = fmt.Sprintf("gift:%d", gift.Id)
					wonGiftQuota = true
				} else if chosen.PrizeType == LotteryPrizeTypeSubscription {
					sub, err := GrantLotterySubscriptionTx(tx, userID, chosen.PlanID, idemKey)
					if err != nil {
						return err
					}
					record.FulfillmentRef = fmt.Sprintf("subscription:%d", sub.Id)
				}
				if chosen.Category == LotteryPrizeCategoryDynamic {
					uq.DailyDynamicWin++
				}
				break
			}
		}

		if record.Won {
			uq.DailyMissStreak = 0
			if record.PrizeCategory != LotteryPrizeCategoryDynamic {
				uq.DailyFixedWin++
			}
		} else {
			uq.DailyMissStreak++
		}

		uq.DailyDrawnCount = drawSeq
		uq.UpdatedAt = nowUnix
		if err := tx.Save(&uq).Error; err != nil {
			return err
		}
		if err := tx.Create(&record).Error; err != nil {
			return err
		}

		var bonusRemain int
		var remainBuckets []LotteryBonusBucket
		if err := tx.Where("user_id = ? AND remaining > 0 AND (expires_at = 0 OR expires_at > ?)", userID, nowUnix).
			Find(&remainBuckets).Error; err != nil {
			return err
		}
		for _, b := range remainBuckets {
			bonusRemain += b.Remaining
		}

		result = LotteryDrawResult{
			Record:     record,
			DailyQuota: uq.DailyQuota,
			BonusQuota: bonusRemain,
			NextRate:   ComputeEffectiveWinRate(cfg, effectiveTierIdx, uq.DailyMissStreak, uq.DailyFixedWin, uq.DailyDynamicWin),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if wonGiftQuota {
		_ = invalidateUserCache(userID)
		if logErr := FlushGiftQuotaLogsForUser(userID, 100); logErr != nil {
			common.SysError(common.LogText("failed to write gift quota log: %s", logErr))
		}
	} else if result.Record.PrizeType == LotteryPrizeTypeSubscription {
		refreshSubscriptionUserGroupCache(userID, common.LogText("lottery subscription grant"))
	}
	return &result, nil
}

// LotteryWinning is the public receipt, without the draw's internal accounting fields.
type LotteryWinning struct {
	Id        int64  `json:"id,string"`
	PrizeName string `json:"prize_name"`
	CreatedAt int64  `json:"created_at"`
}

type LotteryWinningsPage struct {
	Items        []LotteryWinning `json:"items"`
	NextBeforeID int64            `json:"next_before_id,string"`
}

// ListLotteryWinnings pages by receipt ID so new draws cannot shift an older page.
func ListLotteryWinnings(userID int, beforeID int64) (*LotteryWinningsPage, error) {
	if userID <= 0 {
		return nil, common.NewMessage("Invalid user ID")
	}
	const pageSize = 20
	query := DB.Model(&LotteryDrawRecord{}).
		Select("id", "prize_name", "created_at").
		Where("user_id = ? AND won = ?", userID, true)
	if beforeID > 0 {
		query = query.Where("id < ?", beforeID)
	}
	page := &LotteryWinningsPage{Items: make([]LotteryWinning, 0, pageSize+1)}
	if err := query.Order("id DESC").Limit(pageSize + 1).Find(&page.Items).Error; err != nil {
		return nil, err
	}
	if len(page.Items) > pageSize {
		page.Items = page.Items[:pageSize]
		page.NextBeforeID = page.Items[pageSize-1].Id
	}
	return page, nil
}

// MaskedWinnerFeedItem represents one public anonymized winning entry.
type MaskedWinnerFeedItem struct {
	MaskedUsername string `json:"masked_username"`
	PrizeName      string `json:"prize_name"`
	PrizeCategory  string `json:"prize_category"`
	CreatedAt      int64  `json:"created_at"`
}

func maskLotteryUsername(name string) string {
	runes := []rune(strings.TrimSpace(name))
	if len(runes) == 0 {
		return "***"
	}
	if len(runes) == 1 {
		return string(runes[0]) + "***"
	}
	if len(runes) == 2 {
		return string(runes[0]) + "***"
	}
	return string(runes[0]) + "***" + string(runes[len(runes)-1])
}

// GetRecentMaskedWinners returns the latest anonymized winning records.
func GetRecentMaskedWinners(limit int) ([]MaskedWinnerFeedItem, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var records []LotteryDrawRecord
	if err := DB.Where("won = ?", true).Order("id DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, err
	}
	items := make([]MaskedWinnerFeedItem, 0, len(records))
	for _, r := range records {
		items = append(items, MaskedWinnerFeedItem{
			MaskedUsername: maskLotteryUsername(r.Username),
			PrizeName:      r.PrizeName,
			PrizeCategory:  r.PrizeCategory,
			CreatedAt:      r.CreatedAt,
		})
	}
	return items, nil
}

// ComputeTopupAmountCNY converts a paid top-up's stored money into CNY for bonus draw thresholds.
func ComputeTopupAmountCNY(topUp *TopUp) float64 {
	if topUp == nil || topUp.Money <= 0 {
		return 0
	}
	return convertOrderMoneyToCNY(topUp.PaymentProvider, topUp.Money)
}

// ComputeTopupAmountCNYTx prefers the locked CNY snapshot on chain_usdt_orders
// for USDT top-ups so bonus draw thresholds match the frontend quote even if
// the exchange rate shifts slightly. Runs in a savepoint so isolated tests
// without chain_usdt_orders migrated never abort an outer transaction.
func ComputeTopupAmountCNYTx(tx *gorm.DB, topUp *TopUp) float64 {
	if topUp == nil || topUp.Money <= 0 {
		return 0
	}
	if tx != nil && topUp.PaymentProvider == PaymentProviderChainUSDT && topUp.Id > 0 {
		var fiatCents int64
		err := tx.Transaction(func(db *gorm.DB) error {
			var chain ChainUSDTOrder
			if err := db.Select("fiat_cents").Where("top_up_id = ?", topUp.Id).Take(&chain).Error; err != nil {
				return err
			}
			fiatCents = chain.FiatCents
			return nil
		})
		if err == nil && fiatCents > 0 {
			return float64(fiatCents) / 100.0
		}
	}
	return ComputeTopupAmountCNY(topUp)
}

// ComputeSubscriptionOrderAmountCNY converts a paid subscription order's money into CNY.
func ComputeSubscriptionOrderAmountCNY(order *SubscriptionOrder) float64 {
	if order == nil || order.Money <= 0 {
		return 0
	}
	return convertOrderMoneyToCNY(order.PaymentProvider, order.Money)
}

func convertOrderMoneyToCNY(provider string, money float64) float64 {
	if provider == PaymentProviderEpay || provider == PaymentProviderHupijiao {
		return money
	}
	rate := operation_setting.USDExchangeRate
	if !positiveFinite(rate) {
		rate = 1.0
	}
	cny, _ := decimal.NewFromFloat(money).Mul(decimal.NewFromFloat(rate)).Float64()
	return cny
}
