package model

import (
	"errors"
	"math"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	lotteryFallbackCacheTTL = 5 * time.Minute
	lotteryFallbackCacheMax = 4096
)

type lotteryFallbackCacheKey struct {
	periodDate string
	userID     int
}

type lotteryFallbackCacheEntry struct {
	cash         int64
	usedFallback bool
	expiresAt    int64
}

var (
	lotteryFallbackCacheMu sync.Mutex
	lotteryFallbackCache   = make(map[lotteryFallbackCacheKey]lotteryFallbackCacheEntry)
)

func clearLotteryFallbackCache() {
	lotteryFallbackCacheMu.Lock()
	clear(lotteryFallbackCache)
	lotteryFallbackCacheMu.Unlock()
}

// resolveUserPeriodCashFallback resolves cold-start LOG_DB fallback cash for a
// user on periodDate. Completed historical dates are cached briefly in memory
// so repeated /api/lottery/me or /api/lottery/draw calls do not rescan LOG_DB.
// Errors are never cached.
func resolveUserPeriodCashFallback(periodDate string, userID int) (int64, bool, error) {
	if DB == nil || userID <= 0 {
		return 0, false, nil
	}
	now := time.Now()
	isHistorical := periodDate < LotteryPeriodDate(now.Unix())
	key := lotteryFallbackCacheKey{periodDate: periodDate, userID: userID}
	if isHistorical {
		lotteryFallbackCacheMu.Lock()
		if entry, ok := lotteryFallbackCache[key]; ok && now.Unix() < entry.expiresAt {
			lotteryFallbackCacheMu.Unlock()
			return entry.cash, entry.usedFallback, nil
		}
		lotteryFallbackCacheMu.Unlock()
	}

	hasRows, err := HasLotteryConsumptionForDate(periodDate)
	if err != nil {
		return 0, false, err
	}
	var cash int64
	usedFallback := false
	if !hasRows {
		cash, err = fallbackLogActualCostQuota(periodDate, userID, nil)
		if err != nil {
			return 0, false, err
		}
		usedFallback = true
	}

	if isHistorical {
		lotteryFallbackCacheMu.Lock()
		if len(lotteryFallbackCache) >= lotteryFallbackCacheMax {
			clear(lotteryFallbackCache)
		}
		lotteryFallbackCache[key] = lotteryFallbackCacheEntry{
			cash:         cash,
			usedFallback: usedFallback,
			expiresAt:    now.Add(lotteryFallbackCacheTTL).Unix(),
		}
		lotteryFallbackCacheMu.Unlock()
	}
	return cash, usedFallback, nil
}

// AddLotteryDailyConsumptionTx records cash-equivalent wallet or subscription
// consumption (positive) or refund reversals (negative) inside a savepoint so a
// missing lottery table in an isolated test never aborts billing.
func AddLotteryDailyConsumptionTx(tx *gorm.DB, userID int, nowUnix int64, walletPaidDelta, subscriptionCashDelta int64) {
	if tx == nil || userID <= 0 || (walletPaidDelta == 0 && subscriptionCashDelta == 0) {
		return
	}
	periodDate := LotteryPeriodDate(nowUnix)
	var err error
	// Retry once on concurrent first-insert unique constraint conflict.
	for range 2 {
		err = tx.Transaction(func(db *gorm.DB) error {
			var row LotteryDailyConsumption
			findErr := lockForUpdate(db).
				Where("period_date = ? AND user_id = ?", periodDate, userID).
				First(&row).Error
			if errors.Is(findErr, gorm.ErrRecordNotFound) {
				row = LotteryDailyConsumption{
					PeriodDate:            periodDate,
					UserID:                userID,
					WalletPaidQuota:       walletPaidDelta,
					SubscriptionCashQuota: subscriptionCashDelta,
					NetCashQuota:          walletPaidDelta + subscriptionCashDelta,
					UpdatedAt:             nowUnix,
				}
				return db.Create(&row).Error
			}
			if findErr != nil {
				return findErr
			}
			row.WalletPaidQuota += walletPaidDelta
			row.SubscriptionCashQuota += subscriptionCashDelta
			row.NetCashQuota = row.WalletPaidQuota + row.SubscriptionCashQuota
			row.UpdatedAt = nowUnix
			return db.Model(&LotteryDailyConsumption{}).
				Where("id = ?", row.Id).
				Updates(map[string]any{
					"wallet_paid_quota":       row.WalletPaidQuota,
					"subscription_cash_quota": row.SubscriptionCashQuota,
					"net_cash_quota":          row.NetCashQuota,
					"updated_at":              row.UpdatedAt,
				}).Error
		})
		if err == nil {
			return
		}
	}
	common.SysError(common.LogText("lottery daily consumption update failed: user=%d err=%s", userID, err.Error()))
}

// subscriptionCashEquivalentQuota converts a subscription quota delta (positive
// for charge, negative for refund) to its cash-equivalent quota based on the
// frozen purchase snapshot. Free, admin-bound, and lottery subscriptions return 0.
func subscriptionCashEquivalentQuota(tx *gorm.DB, sub *UserSubscription, delta int64) int64 {
	if sub == nil || delta == 0 {
		return 0
	}
	unitValue, status := sub.purchasedUnitValue(tx)
	if status != "valid" || !positiveFinite(unitValue) {
		return 0
	}
	balancePrice := 0.0
	if plan, err := subscriptionPlanFromSnapshot(sub.PlanSnapshot, nil); err == nil && plan != nil &&
		plan.PurchaseBalanceUnitPrice != nil && positiveFinite(*plan.PurchaseBalanceUnitPrice) {
		balancePrice = *plan.PurchaseBalanceUnitPrice
	}
	if !positiveFinite(balancePrice) {
		if sub.Source == PaymentProviderHupijiao {
			balancePrice = setting.HupijiaoPrice
		} else {
			balancePrice = operation_setting.Price
		}
	}
	if !positiveFinite(balancePrice) {
		balancePrice = 1.0
	}
	sign := int64(1)
	absDelta := delta
	if delta < 0 {
		sign = -1
		if delta == math.MinInt64 {
			absDelta = math.MaxInt64
		} else {
			absDelta = -delta
		}
	}
	converted := decimal.NewFromInt(absDelta).
		Mul(decimal.NewFromFloat(unitValue)).
		Div(decimal.NewFromFloat(balancePrice))
	quota := common.QuotaFromDecimal(converted)
	if quota <= 0 {
		return 0
	}
	return sign * int64(quota)
}

// HasLotteryConsumptionForDate reports whether lottery_daily_consumptions has
// any recorded rows for periodDate. When false (e.g., cold start on the day
// before rollout), callers fall back to LOG_DB actual consumption.
func HasLotteryConsumptionForDate(periodDate string) (bool, error) {
	if DB == nil {
		return false, nil
	}
	var count int64
	if err := DB.Model(&LotteryDailyConsumption{}).
		Where("period_date = ?", periodDate).
		Limit(1).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func lotteryPeriodBoundsUnix(periodDate string) (int64, int64, error) {
	loc := LotteryTimezone()
	start, err := time.ParseInLocation("2006-01-02", periodDate, loc)
	if err != nil {
		return 0, 0, err
	}
	end := time.Date(start.Year(), start.Month(), start.Day(), 23, 59, 59, 0, loc)
	return start.Unix(), end.Unix(), nil
}

// fallbackLogActualCostQuota estimates cash-equivalent consumption from LOG_DB
// for dates that have no rows in lottery_daily_consumptions yet.
// Wallet consume logs are counted 1:1 (gift balance cannot be separated from
// historical logs), paid subscriptions are converted by purchase snapshot / CNY
// order ratio, and free/admin/lottery subscriptions count as 0.
func fallbackLogActualCostQuota(periodDate string, userID int, excludeUserIDs []int) (int64, error) {
	if LOG_DB == nil || DB == nil || !positiveFinite(common.QuotaPerUnit) {
		return 0, nil
	}
	startUnix, endUnix, err := lotteryPeriodBoundsUnix(periodDate)
	if err != nil {
		return 0, nil
	}

	baseQuery := LOG_DB.Table("logs").
		Where("type IN ? AND created_at >= ? AND created_at <= ?", []int{LogTypeConsume, LogTypeRefund}, startUnix, endUnix)
	if userID > 0 {
		baseQuery = baseQuery.Where("user_id = ?", userID)
	} else if len(excludeUserIDs) > 0 {
		baseQuery = baseQuery.Where("user_id NOT IN ?", excludeUserIDs)
	}

	var totals struct {
		ConsumeQuota int64
		RefundQuota  int64
	}
	if err := baseQuery.Session(&gorm.Session{}).
		Select(
			"COALESCE(SUM(CASE WHEN type = ? THEN quota ELSE 0 END), 0) AS consume_quota, COALESCE(SUM(CASE WHEN type = ? THEN quota ELSE 0 END), 0) AS refund_quota",
			LogTypeConsume, LogTypeRefund,
		).
		Scan(&totals).Error; err != nil {
		return 0, err
	}
	if totals.ConsumeQuota <= 0 {
		return 0, nil
	}
	netTotalQuota := totals.ConsumeQuota - totals.RefundQuota

	type subscriptionUsage struct {
		ID    int
		Total int64
	}
	usage := make(map[subscriptionUsage]decimal.Decimal)
	var allSubQuota decimal.Decimal

	rows, err := baseQuery.Session(&gorm.Session{}).
		Select("type", "quota", "other").
		Where("other LIKE ?", "%subscription%").
		Rows()
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var logType int
		var quota int64
		var other string
		if err := rows.Scan(&logType, &quota, &other); err != nil {
			_ = rows.Close()
			return 0, err
		}
		if quota == 0 {
			continue
		}
		var metadata struct {
			Source string `json:"billing_source"`
			ID     int    `json:"subscription_id"`
			Total  int64  `json:"subscription_total"`
		}
		if common.UnmarshalJsonStr(other, &metadata) != nil || metadata.Source != "subscription" {
			continue
		}
		q := decimal.NewFromInt(quota)
		if logType == LogTypeRefund {
			q = q.Neg()
		}
		allSubQuota = allSubQuota.Add(q)
		if metadata.ID > 0 {
			key := subscriptionUsage{ID: metadata.ID, Total: metadata.Total}
			usage[key] = usage[key].Add(q)
		}
	}
	rowsErr := rows.Err()
	_ = rows.Close()
	if rowsErr != nil {
		return 0, rowsErr
	}

	// Start from net wallet-only quota (net consume minus refunds, minus all net subscription-billed logs).
	cashQuota := decimal.NewFromInt(netTotalQuota).Sub(allSubQuota)
	if len(usage) == 0 {
		if cashQuota.IsNegative() {
			return 0, nil
		}
		q, qErr := common.WalletQuotaFromDecimalStrict(cashQuota)
		if qErr != nil {
			return 0, nil
		}
		return max(int64(q), 0), nil
	}

	ids := make([]int, 0, len(usage))
	seen := make(map[int]bool, len(usage))
	for key := range usage {
		if !seen[key.ID] {
			ids = append(ids, key.ID)
			seen[key.ID] = true
		}
	}

	type purchaseBasis struct {
		ID               int
		Source           string
		PlanSnapshot     string
		AmountTotal      int64
		PriceCNY         float64
		QuotaResetPeriod string
		Money            float64
		PaymentProvider  string
		BalanceUnitPrice float64
	}
	bases := make(map[int]purchaseBasis, len(ids))
	matches := make(map[int]int, len(ids))

	for start := 0; start < len(ids); start += 500 {
		batch := ids[start:min(start+500, len(ids))]
		var plans []purchaseBasis
		if err := DB.Table("user_subscriptions AS s").
			Select("s.id, s.source, s.amount_total, s.plan_snapshot, p.price_cny, p.quota_reset_period").
			Joins("LEFT JOIN subscription_plans AS p ON p.id = s.plan_id").
			Where("s.id IN ?", batch).
			Scan(&plans).Error; err != nil {
			return 0, err
		}
		for _, basis := range plans {
			if basis.PlanSnapshot != "" {
				if plan, err := subscriptionPlanFromSnapshot(basis.PlanSnapshot, nil); err == nil && plan != nil {
					basis.PriceCNY = plan.PriceCNY
					basis.QuotaResetPeriod = plan.QuotaResetPeriod
					if plan.PurchaseBalanceUnitPrice != nil && positiveFinite(*plan.PurchaseBalanceUnitPrice) {
						basis.BalanceUnitPrice = *plan.PurchaseBalanceUnitPrice
					}
				}
			}
			bases[basis.ID] = basis
		}
		orders, err := subscriptionPurchaseRows(batch)
		if err != nil {
			return 0, err
		}
		for _, order := range orders {
			basis, exists := bases[order.ID]
			if !exists {
				continue
			}
			basis.Money = order.Money
			basis.PaymentProvider = order.PaymentProvider
			bases[order.ID] = basis
			matches[order.ID]++
		}
	}

	unit := decimal.NewFromFloat(common.QuotaPerUnit)

	for key, subQuota := range usage {
		if subQuota.IsZero() {
			continue
		}
		basis, exists := bases[key.ID]
		if !exists {
			continue
		}
		// Exclude free, admin-bound, and lottery-granted subscriptions.
		if basis.Source != "order" && basis.Source != PaymentProviderHupijiao && basis.Source != PaymentMethodBalance {
			continue
		}
		if basis.QuotaResetPeriod != "" && basis.QuotaResetPeriod != SubscriptionResetNever {
			continue
		}
		total := key.Total
		if total <= 0 {
			total = basis.AmountTotal
		}
		if total <= 0 {
			continue
		}
		price := basis.PriceCNY
		paidCNY := basis.PaymentProvider == PaymentProviderHupijiao || basis.PaymentProvider == PaymentProviderEpay || basis.PaymentProvider == PaymentProviderBalance
		if matches[key.ID] == 1 && paidCNY && positiveFinite(basis.Money) {
			price = basis.Money
		}
		if !positiveFinite(price) {
			continue
		}
		balancePrice := basis.BalanceUnitPrice
		if !positiveFinite(balancePrice) {
			switch {
			case basis.Source == PaymentMethodBalance || basis.PaymentProvider == PaymentProviderBalance:
				balancePrice = 1.0
			case basis.Source == PaymentProviderHupijiao || basis.PaymentProvider == PaymentProviderHupijiao:
				balancePrice = setting.HupijiaoPrice
			default:
				balancePrice = operation_setting.Price
			}
		}
		if !positiveFinite(balancePrice) {
			balancePrice = 1.0
		}
		// Convert net subscription face-value quota to cash-equivalent quota.
		subCashQuota := subQuota.Mul(decimal.NewFromFloat(price)).
			Mul(unit).
			Div(decimal.NewFromInt(total)).
			Div(decimal.NewFromFloat(balancePrice))
		cashQuota = cashQuota.Add(subCashQuota)
	}

	if cashQuota.IsNegative() {
		return 0, nil
	}
	q, qErr := common.WalletQuotaFromDecimalStrict(cashQuota)
	if qErr != nil {
		return 0, nil
	}
	return max(int64(q), 0), nil
}

// GetUserDailyCashConsumption returns a user's net cash-equivalent consumption
// (floored at 0) for the given UTC+8 periodDate. Falls back to LOG_DB actual
// consumption when lottery_daily_consumptions has no rows for periodDate yet.
func GetUserDailyCashConsumption(periodDate string, userID int) (int64, error) {
	if DB == nil || userID <= 0 {
		return 0, nil
	}
	hasRows, err := HasLotteryConsumptionForDate(periodDate)
	if err != nil {
		return 0, err
	}
	if !hasRows {
		return fallbackLogActualCostQuota(periodDate, userID, nil)
	}
	var row LotteryDailyConsumption
	err = DB.Where("period_date = ? AND user_id = ?", periodDate, userID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return max(row.NetCashQuota, 0), nil
}

// SumPeriodNetCashConsumption sums positive net cash-equivalent consumption for
// periodDate, excluding any user IDs in excludeUserIDs. Falls back to LOG_DB
// actual consumption when lottery_daily_consumptions has no rows for periodDate yet.
func SumPeriodNetCashConsumption(periodDate string, excludeUserIDs []int) (int64, error) {
	if DB == nil {
		return 0, nil
	}
	hasRows, err := HasLotteryConsumptionForDate(periodDate)
	if err != nil {
		return 0, err
	}
	if !hasRows {
		return fallbackLogActualCostQuota(periodDate, 0, excludeUserIDs)
	}
	query := DB.Model(&LotteryDailyConsumption{}).
		Where("period_date = ? AND net_cash_quota > 0", periodDate)
	if len(excludeUserIDs) > 0 {
		query = query.Where("user_id NOT IN ?", excludeUserIDs)
	}
	var total int64
	if err := query.Select("COALESCE(SUM(net_cash_quota), 0)").Scan(&total).Error; err != nil {
		return 0, err
	}
	return max(total, 0), nil
}
