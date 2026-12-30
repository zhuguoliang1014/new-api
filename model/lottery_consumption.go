package model

import (
	"errors"
	"math"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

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

// GetUserDailyCashConsumption returns a user's net cash-equivalent consumption
// (floored at 0) for the given UTC+8 periodDate.
func GetUserDailyCashConsumption(periodDate string, userID int) (int64, error) {
	if DB == nil || userID <= 0 {
		return 0, nil
	}
	var row LotteryDailyConsumption
	err := DB.Where("period_date = ? AND user_id = ?", periodDate, userID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return max(row.NetCashQuota, 0), nil
}

// SumPeriodNetCashConsumption sums positive net cash-equivalent consumption for
// periodDate, excluding any user IDs in excludeUserIDs.
func SumPeriodNetCashConsumption(periodDate string, excludeUserIDs []int) (int64, error) {
	if DB == nil {
		return 0, nil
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
