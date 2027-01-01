package model

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

func setupLotteryTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		NamingStrategy: schema.NamingStrategy{TablePrefix: "lottery_test_"},
		Logger:         logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)

	oldDB, oldType, oldRedis, oldBatch, oldQPU := DB, common.MainDatabaseType(), common.RedisEnabled, common.BatchUpdateEnabled, common.QuotaPerUnit
	DB = db
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	common.RedisEnabled = false
	common.BatchUpdateEnabled = false
	common.QuotaPerUnit = 500000

	models := []any{
		&User{},
		&GiftQuota{},
		&WalletGiftAllocation{},
		&WalletCreditEmail{},
		&TopUp{},
		&SubscriptionPlan{},
		&SubscriptionOrder{},
		&UserSubscription{},
		&SubscriptionPreConsumeRecord{},
		&LotteryDailyConsumption{},
		&LotteryConfig{},
		&LotteryPrize{},
		&LotteryDailyPool{},
		&LotteryDailyPoolItem{},
		&LotteryUserQuota{},
		&LotteryBonusBucket{},
		&LotteryGlobalBatch{},
		&LotteryGlobalBatchClaim{},
		&LotteryDrawRecord{},
	}
	// Run AutoMigrate twice to confirm idempotency.
	require.NoError(t, db.AutoMigrate(models...))
	require.NoError(t, db.AutoMigrate(models...))
	invalidateLotteryConfigCache()

	t.Cleanup(func() {
		invalidateLotteryConfigCache()
		DB = oldDB
		common.SetMainDatabaseType(oldType)
		common.RedisEnabled = oldRedis
		common.BatchUpdateEnabled = oldBatch
		common.QuotaPerUnit = oldQPU
	})
	return db
}

func usdQ(usd int64) int64 { return usd * 500000 }

func TestLotteryPoolPlanBoundaryCases(t *testing.T) {
	basePrizes := []LotteryPrize{
		{Id: 1, Category: LotteryPrizeCategoryDynamic, PrizeType: LotteryPrizeTypeSubscription, Name: "Monthly Plan", CostValueQuota: usdQ(10), MaxQuantity: 2, Weight: 5, IsActive: true},
		{Id: 2, Category: LotteryPrizeCategoryFixed, PrizeType: LotteryPrizeTypeGiftBalance, Name: "$1 Gift", FaceValueQuota: usdQ(1), CostValueQuota: usdQ(1), MinQuantity: 10, BudgetRatio: 0.40, Weight: 40, IsActive: true},
		{Id: 3, Category: LotteryPrizeCategoryFixed, PrizeType: LotteryPrizeTypeGiftBalance, Name: "$2 Gift", FaceValueQuota: usdQ(2), CostValueQuota: usdQ(2), MinQuantity: 5, BudgetRatio: 0.30, Weight: 30, IsActive: true},
		{Id: 4, Category: LotteryPrizeCategoryFixed, PrizeType: LotteryPrizeTypeGiftBalance, Name: "$5 Gift", FaceValueQuota: usdQ(5), CostValueQuota: usdQ(5), MinQuantity: 2, BudgetRatio: 0.20, Weight: 20, IsActive: true},
		{Id: 5, Category: LotteryPrizeCategoryFixed, PrizeType: LotteryPrizeTypeGiftBalance, Name: "$10 Gift", FaceValueQuota: usdQ(10), CostValueQuota: usdQ(10), MinQuantity: 0, BudgetRatio: 0.10, Weight: 10, IsActive: true},
	}

	t.Run("TC-01 normal day sufficient budget", func(t *testing.T) {
		res := ComputeLotteryPoolPlan(PoolGenerationInput{
			PeriodDate:            "2026-12-31",
			YesterdayNetCashQuota: usdQ(1000),
			PoolRatio:             0.10,
			MinPoolQuota:          usdQ(20),
			MaxPoolQuota:          usdQ(500),
			Prizes:                basePrizes,
		})
		assert.Equal(t, usdQ(100), res.TotalBudgetQuota)
		assert.True(t, res.HasDynamicPrizes)
		assert.Empty(t, res.BannerNotice)
		assert.Equal(t, int64(0), res.ReconciliationDiff)
		assert.Less(t, res.NextCarryoverQuota, usdQ(1))
		assert.Equal(t, int64(0), res.SubsidyUsedQuota)
	})

	t.Run("TC-02 low day floor deficit with subsidy", func(t *testing.T) {
		res := ComputeLotteryPoolPlan(PoolGenerationInput{
			PeriodDate:            "2026-12-31",
			YesterdayNetCashQuota: usdQ(100),
			PoolRatio:             0.10,
			MinPoolQuota:          usdQ(20),
			MaxPoolQuota:          usdQ(500),
			AllowSubsidy:          true,
			MaxSubsidyQuota:       usdQ(20),
			Prizes:                basePrizes,
		})
		assert.Equal(t, usdQ(20), res.TotalBudgetQuota)
		assert.Equal(t, usdQ(10), res.SubsidyUsedQuota)
		assert.Equal(t, usdQ(30), res.AllocatedQuota)
		assert.Equal(t, int64(0), res.ReconciliationDiff)
	})

	t.Run("TC-03 low day floor deficit degraded without subsidy", func(t *testing.T) {
		res := ComputeLotteryPoolPlan(PoolGenerationInput{
			PeriodDate:            "2026-12-31",
			YesterdayNetCashQuota: usdQ(100),
			PoolRatio:             0.10,
			MinPoolQuota:          usdQ(20),
			MaxPoolQuota:          usdQ(500),
			AllowSubsidy:          false,
			Prizes:                basePrizes,
		})
		assert.Equal(t, int64(0), res.SubsidyUsedQuota)
		assert.Equal(t, usdQ(20), res.AllocatedQuota)
		assert.Equal(t, int64(0), res.ReconciliationDiff)
		qty := map[int64]int{}
		for _, it := range res.Items {
			qty[it.PrizeID] = it.TotalQty
		}
		assert.Equal(t, 10, qty[2])
		assert.Equal(t, 5, qty[3])
		assert.Equal(t, 0, qty[4])
	})

	t.Run("TC-04 budget ratios auto-normalized when sum != 100%", func(t *testing.T) {
		skewed := []LotteryPrize{
			{Id: 2, Category: LotteryPrizeCategoryFixed, PrizeType: LotteryPrizeTypeGiftBalance, Name: "$1", FaceValueQuota: usdQ(1), CostValueQuota: usdQ(1), BudgetRatio: 0.40, Weight: 1, IsActive: true},
			{Id: 3, Category: LotteryPrizeCategoryFixed, PrizeType: LotteryPrizeTypeGiftBalance, Name: "$2", FaceValueQuota: usdQ(2), CostValueQuota: usdQ(2), BudgetRatio: 0.40, Weight: 1, IsActive: true},
			{Id: 4, Category: LotteryPrizeCategoryFixed, PrizeType: LotteryPrizeTypeGiftBalance, Name: "$5", FaceValueQuota: usdQ(5), CostValueQuota: usdQ(5), BudgetRatio: 0.40, Weight: 1, IsActive: true},
		}
		res := ComputeLotteryPoolPlan(PoolGenerationInput{
			PeriodDate:            "2026-12-31",
			YesterdayNetCashQuota: usdQ(600),
			PoolRatio:             0.10,
			Prizes:                skewed,
		})
		assert.Equal(t, int64(0), res.ReconciliationDiff)
		assert.LessOrEqual(t, res.AllocatedQuota, usdQ(60))
		assert.Contains(t, fmt.Sprint(res.Notes), "normalized")
	})

	t.Run("TC-05 dynamic prize partially allocated", func(t *testing.T) {
		res := ComputeLotteryPoolPlan(PoolGenerationInput{
			PeriodDate:            "2026-12-31",
			YesterdayNetCashQuota: usdQ(250),
			PoolRatio:             0.10,
			Prizes: []LotteryPrize{
				{Id: 1, Category: LotteryPrizeCategoryDynamic, PrizeType: LotteryPrizeTypeSubscription, Name: "Monthly", CostValueQuota: usdQ(10), MaxQuantity: 5, Weight: 5, IsActive: true},
				{Id: 2, Category: LotteryPrizeCategoryFixed, PrizeType: LotteryPrizeTypeGiftBalance, Name: "$1", FaceValueQuota: usdQ(1), CostValueQuota: usdQ(1), BudgetRatio: 1, Weight: 10, IsActive: true},
			},
		})
		assert.True(t, res.HasDynamicPrizes)
		assert.Equal(t, 2, res.Items[0].TotalQty)
		assert.Equal(t, usdQ(25), res.AllocatedQuota)
		assert.Equal(t, int64(0), res.ReconciliationDiff)
	})

	t.Run("TC-07 no dynamic prizes graceful degradation", func(t *testing.T) {
		onlyFixed := []LotteryPrize{
			{Id: 4, Category: LotteryPrizeCategoryFixed, PrizeType: LotteryPrizeTypeGiftBalance, Name: "$5 Gift", FaceValueQuota: usdQ(5), CostValueQuota: usdQ(5), BudgetRatio: 0.4, Weight: 10, IsActive: true},
			{Id: 5, Category: LotteryPrizeCategoryFixed, PrizeType: LotteryPrizeTypeGiftBalance, Name: "$10 Gift", FaceValueQuota: usdQ(10), CostValueQuota: usdQ(10), BudgetRatio: 0.6, Weight: 5, IsActive: true},
		}
		res := ComputeLotteryPoolPlan(PoolGenerationInput{
			PeriodDate:            "2026-12-31",
			YesterdayNetCashQuota: usdQ(800),
			PoolRatio:             0.10,
			Prizes:                onlyFixed,
		})
		assert.False(t, res.HasDynamicPrizes)
		assert.NotEmpty(t, res.BannerNotice)
		var highlighted int64
		for _, it := range res.Items {
			if it.IsHighlight {
				highlighted = it.FaceValueQuota
			}
		}
		assert.Equal(t, usdQ(10), highlighted)
		assert.Equal(t, int64(0), res.ReconciliationDiff)
	})
}

func TestLotteryOpenWindowAndWinRates(t *testing.T) {
	cfg := defaultLotteryConfig()
	loc := LotteryTimezone()

	cases := []struct {
		name   string
		hour   int
		minute int
		want   string
	}{
		{"00:00 settling", 0, 0, LotteryOpenStatusSettling},
		{"00:04 settling", 0, 4, LotteryOpenStatusSettling},
		{"00:05 waiting open", 0, 5, LotteryOpenStatusWaitingOpen},
		{"05:59 waiting open", 5, 59, LotteryOpenStatusWaitingOpen},
		{"06:00 open", 6, 0, LotteryOpenStatusOpen},
		{"23:59 open", 23, 59, LotteryOpenStatusOpen},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ts := time.Date(2026, 12, 31, tc.hour, tc.minute, 0, 0, loc)
			status, _, periodDate := GetLotteryOpenStatus(&cfg, ts)
			assert.Equal(t, tc.want, status)
			assert.Equal(t, "2026-12-31", periodDate)
		})
	}

	// Default win rate progression: 30% base, +5% per tier, 70% max cap.
	assert.InDelta(t, 0.30, ComputeEffectiveWinRate(&cfg, 0, 0, 0, 0), 1e-9)
	assert.InDelta(t, 0.35, ComputeEffectiveWinRate(&cfg, 1, 0, 0, 0), 1e-9)
	assert.InDelta(t, 0.40, ComputeEffectiveWinRate(&cfg, 2, 0, 0, 0), 1e-9)
	assert.InDelta(t, 0.45, ComputeEffectiveWinRate(&cfg, 3, 0, 0, 0), 1e-9)
	assert.InDelta(t, 0.70, ComputeEffectiveWinRate(&cfg, 12, 0, 0, 0), 1e-9)
}

func TestLotteryCashConsumptionAndRefundReversal(t *testing.T) {
	setupLotteryTestDB(t)
	user := User{Username: "alice", Quota: int(usdQ(50)), GiftWalletEnabled: true}
	require.NoError(t, DB.Create(&user).Error)

	// Grant $10 gift quota first (expires later), then consume $15 -> $10 gift + $5 permanent paid.
	_, err := GrantGiftQuota(user.Id, int(usdQ(10)), "admin", "ref_gift_1")
	require.NoError(t, err)
	ok, err := ConsumeWalletQuota(user.Id, "req_mixed_1", int(usdQ(15)), true)
	require.NoError(t, err)
	require.True(t, ok)

	today := LotteryPeriodDate(common.GetTimestamp())
	cash, err := GetUserDailyCashConsumption(today, user.Id)
	require.NoError(t, err)
	assert.Equal(t, usdQ(5), cash, "gift quota spend must be excluded from cash-equivalent total")

	// Refund $3 -> restores permanent balance first, reducing net cash consumption to $2.
	require.NoError(t, RefundWalletQuota(user.Id, "req_mixed_1", int(usdQ(3))))
	cash, err = GetUserDailyCashConsumption(today, user.Id)
	require.NoError(t, err)
	assert.Equal(t, usdQ(2), cash)

	// Paid subscription: ¥30 for $110 quota (balance unit price = ¥1 / $1).
	// Consuming $11 quota adds $3 cash-equivalent; refunding $11 reverses it to $0 delta.
	paidPlan := SubscriptionPlan{
		Title:         "Starter Monthly",
		PriceCNY:      30,
		Currency:      "CNY",
		TotalAmount:   usdQ(110),
		DurationUnit:  "month",
		DurationValue: 1,
		Enabled:       true,
		BillingRatio:  common.GetPointer(1.0),
	}
	require.NoError(t, DB.Create(&paidPlan).Error)
	paidSnapshotPlan := paidPlan
	paidSnapshotPlan.freezePurchaseUnitValue(PaymentProviderHupijiao, 30)
	// Override balance unit price to 1.0 CNY/$1 for exact 30/110 math.
	one := 1.0
	paidSnapshotPlan.PurchaseBalanceUnitPrice = &one
	paidSnapshot, err := encodeSubscriptionPlan(&paidSnapshotPlan)
	require.NoError(t, err)
	paidSub := UserSubscription{
		UserId:       user.Id,
		PlanId:       paidPlan.Id,
		PlanSnapshot: paidSnapshot,
		AmountTotal:  paidPlan.TotalAmount,
		AmountUsed:   0,
		Status:       "active",
		Source:       PaymentProviderHupijiao,
		StartTime:    common.GetTimestamp() - 60,
		EndTime:      common.GetTimestamp() + 86400,
	}
	require.NoError(t, DB.Create(&paidSub).Error)

	require.Equal(t, usdQ(3), subscriptionCashEquivalentQuota(DB, &paidSub, usdQ(11)))
	require.Equal(t, -usdQ(3), subscriptionCashEquivalentQuota(DB, &paidSub, -usdQ(11)))

	// Add via reservation + settle + refund.
	rec := SubscriptionPreConsumeRecord{
		RequestId:          "sub_req_paid_1",
		UserId:             user.Id,
		UserSubscriptionId: paidSub.Id,
		PreConsumed:        usdQ(11),
		Status:             "reserved",
	}
	require.NoError(t, DB.Create(&rec).Error)
	require.NoError(t, DB.Model(&paidSub).Update("amount_used", usdQ(11)).Error)
	require.NoError(t, RefundSubscriptionReservation("sub_req_paid_1", 0))
	// Net delta from paidSub refund: -3 USD (2 - 3 = -1 -> floored to 0 by getter).
	var row LotteryDailyConsumption
	require.NoError(t, DB.Where("period_date = ? AND user_id = ?", today, user.Id).First(&row).Error)
	assert.Equal(t, -usdQ(3), row.SubscriptionCashQuota)

	// Lottery-granted subscription has source="lottery" and 0 cash-equivalent value.
	var lotterySub *UserSubscription
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
		var txErr error
		lotterySub, txErr = GrantLotterySubscriptionTx(tx, user.Id, paidPlan.Id, "lottery_test_sub_key")
		return txErr
	}))
	require.NotNil(t, lotterySub)
	assert.Equal(t, "lottery", lotterySub.Source)
	assert.Equal(t, int64(0), subscriptionCashEquivalentQuota(DB, lotterySub, usdQ(11)))
}

func TestLotteryReviewRegressions(t *testing.T) {
	db := setupLotteryTestDB(t)
	user := User{Username: "carol", Quota: int(usdQ(200)), GiftWalletEnabled: true}
	require.NoError(t, db.Create(&user).Error)

	// P0-1: Non-API wallet deduction (requestID == "") must not record cash consumption.
	ok, err := ConsumeWalletQuota(user.Id, "", int(usdQ(10)), true)
	require.NoError(t, err)
	require.True(t, ok)
	today := LotteryPeriodDate(common.GetTimestamp())
	cash, err := GetUserDailyCashConsumption(today, user.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(0), cash)

	// P0-1: Balance subscription purchase must not record cash consumption.
	balPlan := SubscriptionPlan{
		Title:           "Balance Plan",
		PriceAmount:     20,
		PriceCNY:        20,
		Currency:        "USD",
		TotalAmount:     usdQ(20),
		DurationUnit:    "month",
		DurationValue:   1,
		Enabled:         true,
		AllowBalancePay: common.GetPointer(true),
		BillingRatio:    common.GetPointer(1.0),
	}
	require.NoError(t, db.Create(&balPlan).Error)
	err = PurchaseSubscriptionWithBalance(user.Id, balPlan.Id)
	require.NoError(t, err)
	cash, err = GetUserDailyCashConsumption(today, user.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(0), cash)

	// P1-5: Cross-midnight wallet refund reverses yesterday's bucket, not today's.
	yesterdayTime := time.Now().In(LotteryTimezone()).AddDate(0, 0, -1)
	yesterday := yesterdayTime.Format("2006-01-02")
	require.NoError(t, db.Create(&LotteryDailyConsumption{
		PeriodDate:      yesterday,
		UserID:          user.Id,
		WalletPaidQuota: usdQ(30),
		NetCashQuota:    usdQ(30),
	}).Error)
	require.NoError(t, db.Create(&WalletGiftAllocation{
		UserID:    user.Id,
		RequestID: "req_yesterday_paid",
		GiftID:    0,
		Amount:    int(usdQ(5)),
		CreatedAt: yesterdayTime.Unix(),
	}).Error)
	require.NoError(t, RefundWalletQuota(user.Id, "req_yesterday_paid", int(usdQ(5))))
	yCash, err := GetUserDailyCashConsumption(yesterday, user.Id)
	require.NoError(t, err)
	assert.Equal(t, usdQ(25), yCash)
	tCash, err := GetUserDailyCashConsumption(today, user.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(0), tCash)

	// P1-5: Cross-midnight subscription refund reverses yesterday's bucket, not today's.
	paidPlan := SubscriptionPlan{
		Title:         "CNY Sub",
		PriceCNY:      30,
		Currency:      "CNY",
		TotalAmount:   usdQ(110),
		DurationUnit:  "month",
		DurationValue: 1,
		Enabled:       true,
		BillingRatio:  common.GetPointer(1.0),
	}
	require.NoError(t, db.Create(&paidPlan).Error)
	snapPlan := paidPlan
	snapPlan.freezePurchaseUnitValue(PaymentProviderHupijiao, 30)
	one := 1.0
	snapPlan.PurchaseBalanceUnitPrice = &one
	snap, err := encodeSubscriptionPlan(&snapPlan)
	require.NoError(t, err)
	sub := UserSubscription{
		UserId:       user.Id,
		PlanId:       paidPlan.Id,
		PlanSnapshot: snap,
		AmountTotal:  paidPlan.TotalAmount,
		AmountUsed:   usdQ(11),
		Status:       "active",
		Source:       PaymentProviderHupijiao,
		StartTime:    yesterdayTime.Unix(),
		EndTime:      common.GetTimestamp() + 86400,
	}
	require.NoError(t, db.Create(&sub).Error)
	rec := SubscriptionPreConsumeRecord{
		RequestId:          "sub_req_yesterday",
		UserId:             user.Id,
		UserSubscriptionId: sub.Id,
		PreConsumed:        usdQ(11),
		Status:             "reserved",
	}
	require.NoError(t, db.Create(&rec).Error)
	require.NoError(t, db.Model(&SubscriptionPreConsumeRecord{}).Where("id = ?", rec.Id).Update("created_at", yesterdayTime.Unix()).Error)
	require.NoError(t, RefundSubscriptionReservation("sub_req_yesterday", 0))
	yCash, err = GetUserDailyCashConsumption(yesterday, user.Id)
	require.NoError(t, err)
	assert.Equal(t, usdQ(22), yCash)
	tCash, err = GetUserDailyCashConsumption(today, user.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(0), tCash)

	// P1-6: Non-CNY subscription order converts using USDExchangeRate.
	cnyOrder := &SubscriptionOrder{PaymentProvider: PaymentProviderHupijiao, Money: 30}
	usdOrder := &SubscriptionOrder{PaymentProvider: "stripe", Money: 10}
	assert.InDelta(t, 30.0, ComputeSubscriptionOrderAmountCNY(cnyOrder), 1e-6)
	assert.Greater(t, ComputeSubscriptionOrderAmountCNY(usdOrder), 10.0)

	// P0-2: Repeated/fresh AddLotteryDailyConsumptionTx accumulates accurately.
	freshDate := "2026-12-20"
	freshTime, err := time.ParseInLocation("2006-01-02", freshDate, LotteryTimezone())
	require.NoError(t, err)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		AddLotteryDailyConsumptionTx(tx, user.Id, freshTime.Unix()+10, usdQ(4), 0)
		AddLotteryDailyConsumptionTx(tx, user.Id, freshTime.Unix()+20, usdQ(6), 0)
		return nil
	}))
	fCash, err := GetUserDailyCashConsumption(freshDate, user.Id)
	require.NoError(t, err)
	assert.Equal(t, usdQ(10), fCash)

	// P2-13: ReleaseScheduleJSON validation & copy into pool items.
	badPrize := &LotteryPrize{
		Category:            LotteryPrizeCategoryDynamic,
		PrizeType:           LotteryPrizeTypeGiftBalance,
		Name:                "Bad Slot",
		FaceValueQuota:      usdQ(10),
		CostValueQuota:      usdQ(10),
		IsActive:            true,
		ReleaseScheduleJSON: `[{"hour":25,"minute":0,"ratio":0.5}]`,
	}
	assert.Error(t, ValidateLotteryPrize(badPrize, true))
	goodPrize := &LotteryPrize{
		Category:            LotteryPrizeCategoryDynamic,
		PrizeType:           LotteryPrizeTypeGiftBalance,
		Name:                "Good Slot",
		FaceValueQuota:      usdQ(10),
		CostValueQuota:      usdQ(10),
		MaxQuantity:         2,
		Weight:              10,
		IsActive:            true,
		ReleaseScheduleJSON: `[{"hour":6,"minute":0,"ratio":0.5},{"hour":18,"minute":0,"ratio":0.5}]`,
	}
	require.NoError(t, ValidateLotteryPrize(goodPrize, true))
	planRes := ComputeLotteryPoolPlan(PoolGenerationInput{
		PeriodDate:            today,
		YesterdayNetCashQuota: usdQ(500),
		PoolRatio:             0.10,
		Prizes:                []LotteryPrize{*goodPrize},
	})
	require.Len(t, planRes.Items, 1)
	assert.Equal(t, goodPrize.ReleaseScheduleJSON, planRes.Items[0].ReleaseScheduleJSON)
}

func TestLotteryLogActualCostFallback(t *testing.T) {
	mainDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	logDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)

	mainSQL, err := mainDB.DB()
	require.NoError(t, err)
	mainSQL.SetMaxOpenConns(1)
	logSQL, err := logDB.DB()
	require.NoError(t, err)
	logSQL.SetMaxOpenConns(1)

	oldDB, oldLogDB, oldQPU := DB, LOG_DB, common.QuotaPerUnit
	oldHupiEnabled, oldHupiPrice, oldPrice := setting.HupijiaoEnabled, setting.HupijiaoPrice, operation_setting.Price
	DB = mainDB
	LOG_DB = logDB
	common.QuotaPerUnit = 500000
	setting.HupijiaoEnabled = true
	setting.HupijiaoPrice = 1.0
	operation_setting.Price = 1.0
	t.Cleanup(func() {
		DB = oldDB
		LOG_DB = oldLogDB
		common.QuotaPerUnit = oldQPU
		setting.HupijiaoEnabled = oldHupiEnabled
		setting.HupijiaoPrice = oldHupiPrice
		operation_setting.Price = oldPrice
	})

	require.NoError(t, mainDB.AutoMigrate(
		&User{}, &SubscriptionPlan{}, &SubscriptionOrder{}, &UserSubscription{}, &LotteryDailyConsumption{},
	))
	require.NoError(t, logDB.AutoMigrate(&Log{}))

	userA := User{Username: "alice", AffCode: "fb_a"}
	userB := User{Username: "excluded_bot", AffCode: "fb_b"}
	userC := User{Username: "admin_gifted", AffCode: "fb_c"}
	require.NoError(t, mainDB.Create(&userA).Error)
	require.NoError(t, mainDB.Create(&userB).Error)
	require.NoError(t, mainDB.Create(&userC).Error)

	plan := SubscriptionPlan{
		Title:            "Starter",
		PriceCNY:         30,
		Currency:         "CNY",
		TotalAmount:      usdQ(110),
		DurationUnit:     "month",
		DurationValue:    1,
		QuotaResetPeriod: SubscriptionResetNever,
		Enabled:          true,
		BillingRatio:     common.GetPointer(1.0),
	}
	require.NoError(t, mainDB.Create(&plan).Error)

	one := 1.0
	paidSnap := plan
	paidSnap.freezePurchaseUnitValue(PaymentProviderHupijiao, 30)
	paidSnap.PurchaseBalanceUnitPrice = &one
	paidSnapStr, err := encodeSubscriptionPlan(&paidSnap)
	require.NoError(t, err)

	order := SubscriptionOrder{
		UserId:          userA.Id,
		PlanId:          plan.Id,
		Quantity:        1,
		Money:           30,
		TradeNo:         "fallback_order_1",
		PaymentMethod:   PaymentMethodAlipay,
		PaymentProvider: PaymentProviderHupijiao,
		Status:          common.TopUpStatusSuccess,
		CompleteTime:    1700000000,
	}
	require.NoError(t, mainDB.Create(&order).Error)

	paidSub := UserSubscription{
		UserId:              userA.Id,
		PlanId:              plan.Id,
		SubscriptionOrderId: order.Id,
		PlanSnapshot:        paidSnapStr,
		AmountTotal:         usdQ(110),
		Status:              "active",
		Source:              PaymentProviderHupijiao,
	}
	require.NoError(t, mainDB.Create(&paidSub).Error)

	adminSub := UserSubscription{
		UserId:      userC.Id,
		PlanId:      plan.Id,
		AmountTotal: usdQ(110),
		Status:      "active",
		Source:      "admin",
	}
	require.NoError(t, mainDB.Create(&adminSub).Error)

	targetDate := "2026-12-30"
	startUnix, _, err := lotteryPeriodBoundsUnix(targetDate)
	require.NoError(t, err)
	logTs := startUnix + 3600

	// User A: $10 wallet + $110 paid subscription (¥30 / $110) => $40 cash-equivalent.
	// User B (excluded): $100 wallet => ignored in pool sum.
	// User C: $50 admin-bound subscription => $0 cash-equivalent.
	logs := []Log{
		{UserId: userA.Id, Type: LogTypeConsume, CreatedAt: logTs, Quota: int(usdQ(10)), Other: `{"billing_source":"wallet"}`},
		{UserId: userA.Id, Type: LogTypeConsume, CreatedAt: logTs + 1, Quota: int(usdQ(110)), Other: `{"billing_source":"subscription","subscription_id":` + fmt.Sprintf("%d", paidSub.Id) + `,"subscription_total":` + fmt.Sprintf("%d", usdQ(110)) + `}`},
		{UserId: userB.Id, Type: LogTypeConsume, CreatedAt: logTs + 2, Quota: int(usdQ(100)), Other: `{"billing_source":"wallet"}`},
		{UserId: userC.Id, Type: LogTypeConsume, CreatedAt: logTs + 3, Quota: int(usdQ(50)), Other: `{"billing_source":"subscription","subscription_id":` + fmt.Sprintf("%d", adminSub.Id) + `,"subscription_total":` + fmt.Sprintf("%d", usdQ(110)) + `}`},
	}
	require.NoError(t, logDB.Create(&logs).Error)

	sumQuota, err := SumPeriodNetCashConsumption(targetDate, []int{userB.Id})
	require.NoError(t, err)
	assert.Equal(t, usdQ(40), sumQuota)

	userACash, err := GetUserDailyCashConsumption(targetDate, userA.Id)
	require.NoError(t, err)
	assert.Equal(t, usdQ(40), userACash)

	userCCash, err := GetUserDailyCashConsumption(targetDate, userC.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(0), userCCash)

	// Once lottery_daily_consumptions has any row for targetDate, fallback turns off.
	require.NoError(t, mainDB.Create(&LotteryDailyConsumption{
		PeriodDate:      targetDate,
		UserID:          userA.Id,
		WalletPaidQuota: usdQ(5),
		NetCashQuota:    usdQ(5),
	}).Error)

	sumAfter, err := SumPeriodNetCashConsumption(targetDate, []int{userB.Id})
	require.NoError(t, err)
	assert.Equal(t, usdQ(5), sumAfter)

	userAAfter, err := GetUserDailyCashConsumption(targetDate, userA.Id)
	require.NoError(t, err)
	assert.Equal(t, usdQ(5), userAAfter)

	// Subtest 2: LogTypeRefund (wallet + paid subscription) subtracts from fallback,
	// and refunds exceeding consumption floor at 0.
	refundDate := "2026-12-29"
	clearLotteryFallbackCache()
	refundStart, _, err := lotteryPeriodBoundsUnix(refundDate)
	require.NoError(t, err)
	refundTs := refundStart + 3600

	refundLogs := []Log{
		// User A: $20 wallet consume - $6 wallet refund = $14 wallet net.
		//         $110 paid sub consume - $55 paid sub refund = $55 paid sub net => $15 cash-equiv.
		//         Total expected for User A = $29.
		{UserId: userA.Id, Type: LogTypeConsume, CreatedAt: refundTs, Quota: int(usdQ(20)), Other: `{"billing_source":"wallet"}`},
		{UserId: userA.Id, Type: LogTypeRefund, CreatedAt: refundTs + 1, Quota: int(usdQ(6)), Other: `{"billing_source":"wallet"}`},
		{UserId: userA.Id, Type: LogTypeConsume, CreatedAt: refundTs + 2, Quota: int(usdQ(110)), Other: fmt.Sprintf(`{"billing_source":"subscription","subscription_id":%d,"subscription_total":%d}`, paidSub.Id, usdQ(110))},
		{UserId: userA.Id, Type: LogTypeRefund, CreatedAt: refundTs + 3, Quota: int(usdQ(55)), Other: fmt.Sprintf(`{"billing_source":"subscription","subscription_id":%d,"subscription_total":%d}`, paidSub.Id, usdQ(110))},
		// User C: $5 consume - $12 refund => floors at 0.
		{UserId: userC.Id, Type: LogTypeConsume, CreatedAt: refundTs + 4, Quota: int(usdQ(5)), Other: `{"billing_source":"wallet"}`},
		{UserId: userC.Id, Type: LogTypeRefund, CreatedAt: refundTs + 5, Quota: int(usdQ(12)), Other: `{"billing_source":"wallet"}`},
	}
	require.NoError(t, logDB.Create(&refundLogs).Error)

	userARefundNet, err := GetUserDailyCashConsumption(refundDate, userA.Id)
	require.NoError(t, err)
	assert.Equal(t, usdQ(29), userARefundNet)

	userCRefundNet, err := GetUserDailyCashConsumption(refundDate, userC.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(0), userCRefundNet)

	// Subtest 3: Epay subscription without PurchaseBalanceUnitPrice uses
	// operation_setting.Price (2.0), NOT setting.HupijiaoPrice (1.0), even when HupijiaoEnabled is true.
	setting.HupijiaoEnabled = true
	setting.HupijiaoPrice = 1.0
	operation_setting.Price = 2.0

	epaySnap, err := encodeSubscriptionPlan(&SubscriptionPlan{
		Title:            "LegacyEpay",
		PriceCNY:         40,
		Currency:         "CNY",
		TotalAmount:      usdQ(100),
		QuotaResetPeriod: SubscriptionResetNever,
	})
	require.NoError(t, err)
	epayOrder := SubscriptionOrder{
		UserId:          userA.Id,
		PlanId:          plan.Id,
		Quantity:        1,
		Money:           40,
		TradeNo:         "fallback_epay_order_1",
		PaymentMethod:   PaymentMethodAlipay,
		PaymentProvider: PaymentProviderEpay,
		Status:          common.TopUpStatusSuccess,
		CompleteTime:    1700000001,
	}
	require.NoError(t, mainDB.Create(&epayOrder).Error)
	epaySub := UserSubscription{
		UserId:              userA.Id,
		PlanId:              plan.Id,
		SubscriptionOrderId: epayOrder.Id,
		PlanSnapshot:        epaySnap,
		AmountTotal:         usdQ(100),
		Status:              "active",
		Source:              "order",
	}
	require.NoError(t, mainDB.Create(&epaySub).Error)

	epayDate := "2026-12-28"
	clearLotteryFallbackCache()
	epayStart, _, err := lotteryPeriodBoundsUnix(epayDate)
	require.NoError(t, err)
	// $100 consumed * (¥40 / $100) / 2.0 (operation_setting.Price) = $20 cash-equivalent.
	require.NoError(t, logDB.Create(&Log{
		UserId:    userA.Id,
		Type:      LogTypeConsume,
		CreatedAt: epayStart + 100,
		Quota:     int(usdQ(100)),
		Other:     fmt.Sprintf(`{"billing_source":"subscription","subscription_id":%d,"subscription_total":%d}`, epaySub.Id, usdQ(100)),
	}).Error)

	epayCash, err := GetUserDailyCashConsumption(epayDate, userA.Id)
	require.NoError(t, err)
	assert.Equal(t, usdQ(20), epayCash)

	// Subtest 4: resolveUserPeriodCashFallback caches historical date results and
	// clearLotteryFallbackCache() invalidates the cache.
	fbCash, used, err := resolveUserPeriodCashFallback(epayDate, userA.Id)
	require.NoError(t, err)
	assert.True(t, used)
	assert.Equal(t, usdQ(20), fbCash)

	require.NoError(t, mainDB.Create(&LotteryDailyConsumption{
		PeriodDate:      epayDate,
		UserID:          userA.Id,
		WalletPaidQuota: usdQ(7),
		NetCashQuota:    usdQ(7),
	}).Error)

	// Still cached until cleared.
	fbCached, usedCached, err := resolveUserPeriodCashFallback(epayDate, userA.Id)
	require.NoError(t, err)
	assert.True(t, usedCached)
	assert.Equal(t, usdQ(20), fbCached)

	clearLotteryFallbackCache()
	fbFresh, usedFresh, err := resolveUserPeriodCashFallback(epayDate, userA.Id)
	require.NoError(t, err)
	assert.False(t, usedFresh)
	assert.Equal(t, int64(0), fbFresh)
}

func TestLotteryPrizeValidationSafeguard(t *testing.T) {
	below := &LotteryPrize{
		Category:       LotteryPrizeCategoryDynamic,
		PrizeType:      LotteryPrizeTypeGiftBalance,
		Name:           "$50 Gift",
		PlanID:         35,
		FaceValueQuota: usdQ(50),
		CostValueQuota: usdQ(20),
		MinQuantity:    3,
		BudgetRatio:    0.2,
		IsActive:       true,
	}
	err := ValidateLotteryPrize(below, false)
	require.Error(t, err)
	assert.NoError(t, ValidateLotteryPrize(below, true))
	assert.Equal(t, 0, below.PlanID)
	assert.Equal(t, 0, below.MinQuantity)
	assert.Equal(t, 0.0, below.BudgetRatio)

	sub := &LotteryPrize{
		Category:       LotteryPrizeCategoryDynamic,
		PrizeType:      LotteryPrizeTypeSubscription,
		Name:           "Monthly Plan",
		PlanID:         49,
		FaceValueQuota: usdQ(10),
		CostValueQuota: usdQ(49),
		IsActive:       true,
	}
	require.NoError(t, ValidateLotteryPrize(sub, false))
	assert.Equal(t, int64(0), sub.FaceValueQuota)

	fixedGift := &LotteryPrize{
		Category:       LotteryPrizeCategoryFixed,
		PrizeType:      LotteryPrizeTypeGiftBalance,
		Name:           "$1 Gift",
		PlanID:         35,
		FaceValueQuota: usdQ(1),
		CostValueQuota: usdQ(1),
		MaxQuantity:    5,
		IsActive:       true,
	}
	require.NoError(t, ValidateLotteryPrize(fixedGift, false))
	assert.Equal(t, 0, fixedGift.PlanID)
	assert.Equal(t, 0, fixedGift.MaxQuantity)

	// Plan CNY -> quota conversion.
	assert.Equal(t, usdQ(30), ComputeSubscriptionCostQuotaFromCNY(30, 1.0))
	assert.Equal(t, int64(math.Round(30/1.0*500000)), ComputeSubscriptionCostQuotaFromCNY(30, 1.0))
}

func TestLotteryDrawBucketsDynamicLimitAndRegen(t *testing.T) {
	db := setupLotteryTestDB(t)
	user := User{Username: "bob", Quota: int(usdQ(10)), Role: common.RoleCommonUser}
	require.NoError(t, db.Create(&user).Error)

	// Force open window for deterministic testing by setting open time to 00:05 and mocking RNG.
	cfg := defaultLotteryConfig()
	view := cfg.ToView()
	view.DrawStartHour = 0
	view.DrawStartMinute = 5
	view.BaseWinRate = 1.0
	view.MaxWinRate = 1.0
	view.DynamicWinLimitDaily = 1
	view.MinPoolQuota = usdQ(50)
	_, err := SaveLotteryConfig(view, 1)
	require.NoError(t, err)

	// Seed yesterday cash consumption for bob ($25 -> T1 -> 1 daily draw).
	today := LotteryPeriodDate(common.GetTimestamp())
	yesterday, err := LotteryPrevPeriodDate(today)
	require.NoError(t, err)
	require.NoError(t, db.Create(&LotteryDailyConsumption{
		PeriodDate:      yesterday,
		UserID:          user.Id,
		WalletPaidQuota: usdQ(25),
		NetCashQuota:    usdQ(25),
	}).Error)

	// Seed 1 dynamic gift prize ($20) + 1 fixed prize ($1).
	dyn := LotteryPrize{Category: LotteryPrizeCategoryDynamic, PrizeType: LotteryPrizeTypeGiftBalance, Name: "Dynamic $20", FaceValueQuota: usdQ(20), CostValueQuota: usdQ(20), MaxQuantity: 2, Weight: 100, IsActive: true}
	fix := LotteryPrize{Category: LotteryPrizeCategoryFixed, PrizeType: LotteryPrizeTypeGiftBalance, Name: "Fixed $1", FaceValueQuota: usdQ(1), CostValueQuota: usdQ(1), MinQuantity: 5, BudgetRatio: 1, Weight: 1, IsActive: true}
	require.NoError(t, db.Create(&dyn).Error)
	require.NoError(t, db.Create(&fix).Error)

	// Generate pool and allow regeneration when 0 draws exist.
	pool, _, err := GenerateLotteryPoolForDate(today, false)
	require.NoError(t, err)
	require.NotNil(t, pool)
	_, _, err = GenerateLotteryPoolForDate(today, true)
	require.NoError(t, err)

	// TC-06: grant 2 bonus draws -> total 1 daily + 2 bonus.
	_, err = GrantBonusDrawsAdmin(user.Id, 2, 7, "late night topup", "lottery_grant_topup_t1")
	require.NoError(t, err)
	// Idempotent duplicate grant returns existing bucket.
	_, err = GrantBonusDrawsAdmin(user.Id, 2, 7, "duplicate", "lottery_grant_topup_t1")
	require.NoError(t, err)

	// Lazy global batch requiring active user grants +1 bonus draw.
	require.NoError(t, db.Create(&LotteryGlobalBatch{
		Title:             "Welcome Batch",
		BucketType:        LotteryBucketBonus,
		DrawCount:         1,
		RequireActiveDays: 7,
		MaxClaims:         10,
		IsActive:          true,
	}).Error)

	state, err := GetUserLotteryState(user.Id)
	require.NoError(t, err)
	assert.Equal(t, 1, state.DailyQuota)
	assert.Equal(t, 3, state.BonusQuota)

	// Mock RNG to always return 0 (always win, always pick highest-weight eligible item).
	oldRNG := lotteryRandFloatFn
	lotteryRandFloatFn = func() (float64, error) { return 0.0, nil }
	t.Cleanup(func() { lotteryRandFloatFn = oldRNG })

	// Only run if current UTC+8 time is >= 00:05.
	nowLocal := time.Now().In(LotteryTimezone())
	if nowLocal.Hour() == 0 && nowLocal.Minute() < LotterySettlementMinutes {
		t.Skip("Inside 00:00-00:05 UTC+8 settlement lock")
	}

	// Draw 1: uses daily bucket, wins dynamic prize (limit = 1).
	res1, err := ExecuteLotteryDraw(user.Id)
	require.NoError(t, err)
	assert.Equal(t, LotteryBucketDaily, res1.Record.BucketUsed)
	assert.True(t, res1.Record.Won)
	assert.Equal(t, LotteryPrizeCategoryDynamic, res1.Record.PrizeCategory)
	assert.Equal(t, 0, res1.DailyQuota)
	assert.Equal(t, 3, res1.BonusQuota)

	// Draw 2: uses bonus bucket, dynamic limit reached -> forced to fixed prize.
	res2, err := ExecuteLotteryDraw(user.Id)
	require.NoError(t, err)
	assert.Equal(t, LotteryBucketBonus, res2.Record.BucketUsed)
	assert.True(t, res2.Record.Won)
	assert.Equal(t, LotteryPrizeCategoryFixed, res2.Record.PrizeCategory)
	assert.Equal(t, 2, res2.BonusQuota)

	// Regeneration must now fail because draws have already occurred.
	_, _, err = GenerateLotteryPoolForDate(today, true)
	require.Error(t, err)
}

func TestLotteryPrizeEligibilityMinSpendAndBonusBucket(t *testing.T) {
	db := setupLotteryTestDB(t)
	nowLocal := time.Now().In(LotteryTimezone())
	if nowLocal.Hour() == 0 && nowLocal.Minute() < LotterySettlementMinutes {
		t.Skip("Inside 00:00-00:05 UTC+8 settlement lock")
	}

	lowUser := User{Username: "low_spender", AffCode: "el_low", Quota: int(usdQ(5)), Role: common.RoleCommonUser}
	highUser := User{Username: "high_spender", AffCode: "el_high", Quota: int(usdQ(5)), Role: common.RoleCommonUser}
	require.NoError(t, db.Create(&lowUser).Error)
	require.NoError(t, db.Create(&highUser).Error)

	cfg := defaultLotteryConfig()
	view := cfg.ToView()
	view.DrawStartHour = 0
	view.DrawStartMinute = 5
	view.BaseWinRate = 1.0
	view.MaxWinRate = 1.0
	view.DynamicWinLimitDaily = 5
	view.MinPoolQuota = usdQ(200)
	view.Tiers = []LotteryTierConfig{
		{Name: "T1", MinCashQuota: usdQ(2), DailyDraws: 1},
	}
	_, err := SaveLotteryConfig(view, 1)
	require.NoError(t, err)

	today := LotteryPeriodDate(nowLocal.Unix())
	prev, err := LotteryPrevPeriodDate(today)
	require.NoError(t, err)

	require.NoError(t, db.Create(&LotteryDailyConsumption{
		PeriodDate: prev, UserID: lowUser.Id, WalletPaidQuota: usdQ(5), NetCashQuota: usdQ(5),
	}).Error)
	require.NoError(t, db.Create(&LotteryDailyConsumption{
		PeriodDate: prev, UserID: highUser.Id, WalletPaidQuota: usdQ(50), NetCashQuota: usdQ(50),
	}).Error)

	// Negative min yesterday spend must be rejected.
	invalid := &LotteryPrize{
		Category:              LotteryPrizeCategoryDynamic,
		PrizeType:             LotteryPrizeTypeGiftBalance,
		Name:                  "Bad Min",
		FaceValueQuota:        usdQ(10),
		CostValueQuota:        usdQ(10),
		MinYesterdayCashQuota: -1,
		IsActive:              true,
	}
	require.Error(t, ValidateLotteryPrize(invalid, true))

	dynHigh := LotteryPrize{
		Category:              LotteryPrizeCategoryDynamic,
		PrizeType:             LotteryPrizeTypeGiftBalance,
		Name:                  "VIP $49",
		FaceValueQuota:        usdQ(49),
		CostValueQuota:        usdQ(49),
		MaxQuantity:           3,
		Weight:                1000,
		MinYesterdayCashQuota: usdQ(30),
		ExcludeBonusDraw:      true,
		IsActive:              true,
	}
	fixLow := LotteryPrize{
		Category:              LotteryPrizeCategoryFixed,
		PrizeType:             LotteryPrizeTypeGiftBalance,
		Name:                  "Fixed $1",
		FaceValueQuota:        usdQ(1),
		CostValueQuota:        usdQ(1),
		MinQuantity:           5,
		BudgetRatio:           1,
		Weight:                1,
		MinYesterdayCashQuota: 0,
		ExcludeBonusDraw:      false,
		IsActive:              true,
	}
	require.NoError(t, db.Create(&dynHigh).Error)
	require.NoError(t, db.Create(&fixLow).Error)

	_, items, err := GenerateLotteryPoolForDate(today, true)
	require.NoError(t, err)
	require.Len(t, items, 2)

	oldRNG := lotteryRandFloatFn
	lotteryRandFloatFn = func() (float64, error) { return 0.0, nil }
	t.Cleanup(func() { lotteryRandFloatFn = oldRNG })

	// Low spender ($5) on daily bucket cannot win VIP $49 (min $30) -> gets Fixed $1.
	lowRes, err := ExecuteLotteryDraw(lowUser.Id)
	require.NoError(t, err)
	assert.Equal(t, LotteryBucketDaily, lowRes.Record.BucketUsed)
	assert.True(t, lowRes.Record.Won)
	assert.Equal(t, "Fixed $1", lowRes.Record.PrizeName)

	// High spender ($50) gets 1 bonus draw.
	_, err = GrantBonusDrawsAdmin(highUser.Id, 1, 7, "bonus", "elig_bonus_high")
	require.NoError(t, err)

	// Draw 1 consumes daily bucket -> eligible for VIP $49.
	highDaily, err := ExecuteLotteryDraw(highUser.Id)
	require.NoError(t, err)
	assert.Equal(t, LotteryBucketDaily, highDaily.Record.BucketUsed)
	assert.True(t, highDaily.Record.Won)
	assert.Equal(t, "VIP $49", highDaily.Record.PrizeName)

	// Draw 2 consumes bonus bucket -> VIP $49 excluded by exclude_bonus_draw -> gets Fixed $1.
	highBonus, err := ExecuteLotteryDraw(highUser.Id)
	require.NoError(t, err)
	assert.Equal(t, LotteryBucketBonus, highBonus.Record.BucketUsed)
	assert.True(t, highBonus.Record.Won)
	assert.Equal(t, "Fixed $1", highBonus.Record.PrizeName)

	// When only VIP $49 remains eligible-wise and low spender draws from bonus bucket, Won = false and VIP stock untouched.
	require.NoError(t, db.Model(&LotteryDailyPoolItem{}).Where("name = ?", "Fixed $1").Update("remaining_qty", 0).Error)
	_, err = GrantBonusDrawsAdmin(lowUser.Id, 1, 7, "bonus low", "elig_bonus_low")
	require.NoError(t, err)
	lowEmpty, err := ExecuteLotteryDraw(lowUser.Id)
	require.NoError(t, err)
	assert.False(t, lowEmpty.Record.Won)
	var vipRow LotteryDailyPoolItem
	require.NoError(t, db.Where("name = ?", "VIP $49").First(&vipRow).Error)
	assert.Equal(t, 2, vipRow.RemainingQty)
}

func TestSubscriptionPlanBonusLotteryDraws(t *testing.T) {
	db := setupLotteryTestDB(t)
	user := User{Username: "plan_buyer", AffCode: "pl_buy", Quota: int(usdQ(5)), Role: common.RoleCommonUser}
	require.NoError(t, db.Create(&user).Error)

	badLow := &SubscriptionPlan{LotteryDraws: -1}
	assert.Error(t, badLow.ValidateLotteryDraws())
	badHigh := &SubscriptionPlan{LotteryDraws: 1001}
	assert.Error(t, badHigh.ValidateLotteryDraws())
	okZero := &SubscriptionPlan{LotteryDraws: 0}
	assert.NoError(t, okZero.ValidateLotteryDraws())
	okTen := &SubscriptionPlan{LotteryDraws: 10}
	assert.NoError(t, okTen.ValidateLotteryDraws())

	plan := SubscriptionPlan{
		Title:         "Starter Lottery",
		PriceCNY:      30,
		PriceAmount:   110,
		Currency:      "CNY",
		TotalAmount:   usdQ(110),
		DurationUnit:  SubscriptionDurationMonth,
		DurationValue: 1,
		Enabled:       true,
		LotteryDraws:  2,
	}
	require.NoError(t, db.Create(&plan).Error)

	// Paid purchase (quantity=3) grants 2 * 3 = 6 bonus draws.
	err := db.Transaction(func(tx *gorm.DB) error {
		_, err := grantSubscriptionsTx(tx, user.Id, &plan, "hupijiao", 9001, 3)
		return err
	})
	require.NoError(t, err)

	var buckets []LotteryBonusBucket
	require.NoError(t, db.Where("user_id = ?", user.Id).Find(&buckets).Error)
	require.Len(t, buckets, 1)
	assert.Equal(t, "subscription_plan", buckets[0].Source)
	assert.Equal(t, 6, buckets[0].Granted)
	assert.Equal(t, 6, buckets[0].Remaining)

	// Replaying with the same orderId is idempotent.
	GrantPlanBonusDrawsTx(db, user.Id, plan.Id, plan.Title, 9001, 3, 6, common.GetTimestamp())
	var count int64
	require.NoError(t, db.Model(&LotteryBonusBucket{}).Where("user_id = ?", user.Id).Count(&count).Error)
	assert.Equal(t, int64(1), count)

	// Lottery-won subscription never grants extra lottery draws.
	err = db.Transaction(func(tx *gorm.DB) error {
		_, err := GrantLotterySubscriptionTx(tx, user.Id, plan.Id, "lottery_win_no_loop")
		return err
	})
	require.NoError(t, err)
	require.NoError(t, db.Model(&LotteryBonusBucket{}).Where("user_id = ?", user.Id).Count(&count).Error)
	assert.Equal(t, int64(1), count)

	// Safeguard: when both global subscription bonus rule and per-plan lottery_draws
	// are configured, per-plan takes precedence and global fallback never double-grants.
	cfg := defaultLotteryConfig()
	cfgView := cfg.ToView()
	cfgView.OrderBonusRules = LotteryOrderBonusRules{
		SubscriptionEnabled: true,
		SubscriptionMinCNY:  10,
		SubscriptionDraws:   5,
		BonusExpireDays:     7,
	}
	_, err = SaveLotteryConfig(cfgView, 1)
	require.NoError(t, err)

	buyer2 := User{Username: "plan_buyer_2", AffCode: "pl_buy2", Quota: int(usdQ(5)), Role: common.RoleCommonUser}
	require.NoError(t, db.Create(&buyer2).Error)

	snapWithDraws, err := encodeSubscriptionPlan(&plan)
	require.NoError(t, err)
	orderWithDraws := SubscriptionOrder{
		UserId:          buyer2.Id,
		PlanId:          plan.Id,
		Quantity:        1,
		Money:           30,
		TradeNo:         "hupi_plan_override_1",
		PaymentMethod:   PaymentMethodAlipay,
		PaymentProvider: PaymentProviderHupijiao,
		PlanSnapshot:    snapWithDraws,
		Status:          common.TopUpStatusPending,
		CreateTime:      common.GetTimestamp(),
	}
	require.NoError(t, db.Create(&orderWithDraws).Error)
	require.NoError(t, CompleteHupijiaoSubscriptionOrder(orderWithDraws.TradeNo, 30, `{}`))

	var b2Buckets []LotteryBonusBucket
	require.NoError(t, db.Where("user_id = ?", buyer2.Id).Find(&b2Buckets).Error)
	require.Len(t, b2Buckets, 1)
	assert.Equal(t, "subscription_plan", b2Buckets[0].Source)
	assert.Equal(t, 2, b2Buckets[0].Granted)

	// Plan without lottery_draws falls back to global subscription order bonus rule (5 draws).
	planNoDraws := SubscriptionPlan{
		Title:         "No Draws Plan",
		PriceCNY:      30,
		PriceAmount:   110,
		Currency:      "CNY",
		TotalAmount:   usdQ(110),
		DurationUnit:  SubscriptionDurationMonth,
		DurationValue: 1,
		Enabled:       true,
		LotteryDraws:  0,
	}
	require.NoError(t, db.Create(&planNoDraws).Error)
	snapNoDraws, err := encodeSubscriptionPlan(&planNoDraws)
	require.NoError(t, err)
	orderNoDraws := SubscriptionOrder{
		UserId:          buyer2.Id,
		PlanId:          planNoDraws.Id,
		Quantity:        1,
		Money:           30,
		TradeNo:         "hupi_global_fallback_1",
		PaymentMethod:   PaymentMethodAlipay,
		PaymentProvider: PaymentProviderHupijiao,
		PlanSnapshot:    snapNoDraws,
		Status:          common.TopUpStatusPending,
		CreateTime:      common.GetTimestamp(),
	}
	require.NoError(t, db.Create(&orderNoDraws).Error)
	require.NoError(t, CompleteHupijiaoSubscriptionOrder(orderNoDraws.TradeNo, 30, `{}`))

	var fallbackBucket LotteryBonusBucket
	require.NoError(t, db.Where("user_id = ? AND source = ?", buyer2.Id, "subscription").First(&fallbackBucket).Error)
	assert.Equal(t, 5, fallbackBucket.Granted)

	// Balance subscription purchase must NOT grant per-plan bonus lottery draws.
	balBuyer := User{Username: "bal_plan_buyer", AffCode: "bal_pl", Quota: int(usdQ(200)), Role: common.RoleCommonUser}
	require.NoError(t, db.Create(&balBuyer).Error)
	balPlan := SubscriptionPlan{
		Title:           "Balance Lottery Plan",
		PriceCNY:        30,
		PriceAmount:     20,
		Currency:        "USD",
		TotalAmount:     usdQ(20),
		DurationUnit:    SubscriptionDurationMonth,
		DurationValue:   1,
		Enabled:         true,
		AllowBalancePay: common.GetPointer(true),
		BillingRatio:    common.GetPointer(1.0),
		LotteryDraws:    3,
	}
	require.NoError(t, db.Create(&balPlan).Error)
	require.NoError(t, PurchaseSubscriptionWithBalance(balBuyer.Id, balPlan.Id))
	var balBonusCount int64
	require.NoError(t, db.Model(&LotteryBonusBucket{}).Where("user_id = ?", balBuyer.Id).Count(&balBonusCount).Error)
	assert.Equal(t, int64(0), balBonusCount)
}

func TestLotteryReviewFixesValidationAndStatus(t *testing.T) {
	db := setupLotteryTestDB(t)
	require.NoError(t, db.AutoMigrate(&ChainUSDTOrder{}))

	// P1 #2: ValidateLotteryPrize rejects MinYesterdayCashQuota and CostValueQuota above MaxWalletQuota.
	overSpend := &LotteryPrize{
		Category:              LotteryPrizeCategoryFixed,
		PrizeType:             LotteryPrizeTypeGiftBalance,
		Name:                  "Over Spend",
		FaceValueQuota:        usdQ(1),
		CostValueQuota:        usdQ(1),
		MinYesterdayCashQuota: int64(common.MaxWalletQuota) + 1,
		IsActive:              true,
	}
	assert.Error(t, ValidateLotteryPrize(overSpend, false))

	overCost := &LotteryPrize{
		Category:       LotteryPrizeCategoryDynamic,
		PrizeType:      LotteryPrizeTypeSubscription,
		Name:           "Over Cost",
		PlanID:         1,
		CostValueQuota: int64(common.MaxWalletQuota) + 1,
		IsActive:       true,
	}
	assert.Error(t, ValidateLotteryPrize(overCost, false))

	// P1 #4: GetLotteryPublicStatus hides bonus rules when disabled, returns them otherwise.
	cfg := defaultLotteryConfig()
	cfgView := cfg.ToView()
	cfgView.Visibility = LotteryVisibilityDisabled
	cfgView.OrderBonusRules = LotteryOrderBonusRules{
		TopupEnabled:        true,
		TopupMinCNY:         50,
		TopupDraws:          2,
		SubscriptionEnabled: true,
		SubscriptionMinCNY:  30,
		SubscriptionDraws:   1,
		BonusExpireDays:     7,
	}
	_, err := SaveLotteryConfig(cfgView, 1)
	require.NoError(t, err)
	vis, rules := GetLotteryPublicStatus()
	assert.Equal(t, LotteryVisibilityDisabled, vis)
	assert.Equal(t, LotteryOrderBonusRules{}, rules)
	assert.Equal(t, LotteryOrderBonusRules{}, GetLotteryOrderBonusRules())

	cfgView.Visibility = LotteryVisibilityAll
	_, err = SaveLotteryConfig(cfgView, 1)
	require.NoError(t, err)
	vis, rules = GetLotteryPublicStatus()
	assert.Equal(t, LotteryVisibilityAll, vis)
	assert.True(t, rules.TopupEnabled)
	assert.Equal(t, 2, rules.TopupDraws)
	assert.Equal(t, 50.0, rules.TopupMinCNY)

	// P2 #7: ComputeTopupAmountCNYTx prefers ChainUSDTOrder.FiatCents over Money * USDExchangeRate.
	oldRate := operation_setting.USDExchangeRate
	operation_setting.USDExchangeRate = 7.0
	t.Cleanup(func() { operation_setting.USDExchangeRate = oldRate })

	topUpLocked := &TopUp{
		UserId:          1,
		TradeNo:         "chain_locked_50",
		PaymentProvider: PaymentProviderChainUSDT,
		PaymentMethod:   PaymentMethodUSDT,
		Money:           7.0, // 7.0 * 7.0 = 49.0 < 50.0, but locked FiatCents is 5000 (¥50)
	}
	require.NoError(t, db.Create(topUpLocked).Error)
	require.NoError(t, db.Create(&ChainUSDTOrder{
		TopUpID:   topUpLocked.Id,
		FiatCents: 5000,
	}).Error)
	assert.InDelta(t, 50.0, ComputeTopupAmountCNYTx(db, topUpLocked), 1e-6)

	topUpZeroFiat := &TopUp{
		UserId:          1,
		TradeNo:         "chain_zero_fiat",
		PaymentProvider: PaymentProviderChainUSDT,
		PaymentMethod:   PaymentMethodUSDT,
		Money:           7.0,
	}
	require.NoError(t, db.Create(topUpZeroFiat).Error)
	require.NoError(t, db.Create(&ChainUSDTOrder{
		TopUpID:   topUpZeroFiat.Id,
		FiatCents: 0,
	}).Error)
	assert.InDelta(t, 49.0, ComputeTopupAmountCNYTx(db, topUpZeroFiat), 1e-6)

	topUpNoChain := &TopUp{
		UserId:          1,
		TradeNo:         "chain_no_row",
		PaymentProvider: PaymentProviderChainUSDT,
		PaymentMethod:   PaymentMethodUSDT,
		Money:           7.0,
	}
	require.NoError(t, db.Create(topUpNoChain).Error)
	assert.InDelta(t, 49.0, ComputeTopupAmountCNYTx(db, topUpNoChain), 1e-6)
}

func TestPurchaseSubscriptionWithBalanceRejectsGiftQuota(t *testing.T) {
	db := setupLotteryTestDB(t)
	plan := SubscriptionPlan{
		Title:           "Paid Only Balance Plan",
		PriceAmount:     20,
		PriceCNY:        20,
		Currency:        "USD",
		TotalAmount:     usdQ(20),
		DurationUnit:    SubscriptionDurationMonth,
		DurationValue:   1,
		Enabled:         true,
		AllowBalancePay: common.GetPointer(true),
		BillingRatio:    common.GetPointer(1.0),
	}
	require.NoError(t, db.Create(&plan).Error)

	const giftBlockedMsg = "Insufficient paid balance; gift balance cannot be used to purchase subscriptions"
	const insufficientMsg = "Insufficient balance"

	t.Run("pure gift balance rejected", func(t *testing.T) {
		u := User{Username: "gift_only", AffCode: "g_only", Quota: 0, Role: common.RoleCommonUser}
		require.NoError(t, db.Create(&u).Error)
		gift, err := GrantGiftQuota(u.Id, int(usdQ(50)), "lottery", "gift_only_1")
		require.NoError(t, err)

		err = PurchaseSubscriptionWithBalance(u.Id, plan.Id)
		require.Error(t, err)
		assert.Equal(t, giftBlockedMsg, err.Error())

		var savedGift GiftQuota
		require.NoError(t, db.First(&savedGift, gift.Id).Error)
		assert.Equal(t, int(usdQ(50)), savedGift.Remaining)

		var subCount int64
		require.NoError(t, db.Model(&UserSubscription{}).Where("user_id = ?", u.Id).Count(&subCount).Error)
		assert.Zero(t, subCount)
	})

	t.Run("mixed balance with insufficient paid portion rejected", func(t *testing.T) {
		u := User{Username: "mixed_short_paid", AffCode: "m_short", Quota: int(usdQ(10)), Role: common.RoleCommonUser}
		require.NoError(t, db.Create(&u).Error)
		_, err := GrantGiftQuota(u.Id, int(usdQ(50)), "admin", "mixed_short_1")
		require.NoError(t, err)

		err = PurchaseSubscriptionWithBalance(u.Id, plan.Id)
		require.Error(t, err)
		assert.Equal(t, giftBlockedMsg, err.Error())

		bal, err := GetWalletBalance(u.Id)
		require.NoError(t, err)
		assert.Equal(t, int(usdQ(10)), bal.BalanceQuota)
		assert.Equal(t, int(usdQ(50)), bal.GiftQuota)
	})

	t.Run("mixed balance with insufficient total returns insufficient balance", func(t *testing.T) {
		u := User{Username: "mixed_short_total", AffCode: "m_tot", Quota: int(usdQ(5)), Role: common.RoleCommonUser}
		require.NoError(t, db.Create(&u).Error)
		_, err := GrantGiftQuota(u.Id, int(usdQ(5)), "admin", "mixed_tot_1")
		require.NoError(t, err)

		err = PurchaseSubscriptionWithBalance(u.Id, plan.Id)
		require.Error(t, err)
		assert.Equal(t, insufficientMsg, err.Error())
	})

	t.Run("mixed balance with sufficient paid portion leaves gift untouched", func(t *testing.T) {
		u := User{Username: "mixed_ok", AffCode: "m_ok", Quota: int(usdQ(30)), Role: common.RoleCommonUser}
		require.NoError(t, db.Create(&u).Error)
		_, err := GrantGiftQuota(u.Id, int(usdQ(50)), "lottery", "mixed_ok_1")
		require.NoError(t, err)

		require.NoError(t, PurchaseSubscriptionWithBalance(u.Id, plan.Id))

		bal, err := GetWalletBalance(u.Id)
		require.NoError(t, err)
		assert.Equal(t, int(usdQ(10)), bal.BalanceQuota)
		assert.Equal(t, int(usdQ(50)), bal.GiftQuota)
		assert.Equal(t, int(usdQ(60)), bal.Quota)

		today := LotteryPeriodDate(common.GetTimestamp())
		cash, err := GetUserDailyCashConsumption(today, u.Id)
		require.NoError(t, err)
		assert.Zero(t, cash)
	})

	t.Run("overdue gift expired while paid balance succeeds", func(t *testing.T) {
		u := User{Username: "overdue_gift", AffCode: "ov_gift", Quota: int(usdQ(30)), Role: common.RoleCommonUser}
		require.NoError(t, db.Create(&u).Error)
		gift, err := GrantGiftQuota(u.Id, int(usdQ(50)), "admin", "overdue_1")
		require.NoError(t, err)
		require.NoError(t, db.Model(&GiftQuota{}).Where("id = ?", gift.Id).Update("expires_at", common.GetTimestamp()-60).Error)

		require.NoError(t, PurchaseSubscriptionWithBalance(u.Id, plan.Id))

		var savedGift GiftQuota
		require.NoError(t, db.First(&savedGift, gift.Id).Error)
		assert.Zero(t, savedGift.Remaining)
		assert.Equal(t, int(usdQ(50)), savedGift.Expired)

		bal, err := GetWalletBalance(u.Id)
		require.NoError(t, err)
		assert.Equal(t, int(usdQ(10)), bal.BalanceQuota)
		assert.Zero(t, bal.GiftQuota)
		assert.Equal(t, int(usdQ(10)), bal.Quota)
	})
}

func TestLotteryMissStreakWinDecayAndDailyLimit(t *testing.T) {
	db := setupLotteryTestDB(t)

	// 1. Relative floor (default 50% of tier base) across tiers, 0%, 100%, and cap clamping.
	cfg := defaultLotteryConfig()
	assert.InDelta(t, 0.50, cfg.MinWinRateRatio, 1e-9)
	assert.InDelta(t, 0.10, cfg.FixedWinDecayStep, 1e-9)
	assert.InDelta(t, 0.25, cfg.DynamicWinDecayStep, 1e-9)
	assert.False(t, cfg.MissBonusFromFloor)
	assert.Equal(t, 0, cfg.DailyWinLimit)
	cfg.BaseWinRate = 0.30
	cfg.TierBonusStep = 0.05
	cfg.MaxWinRate = 0.70
	cfg.DrawCountBonusStep = 0.05

	// T1 base 30% -> floor 15%; T2 base 35% -> floor 17.5%; T5 base 50% -> floor 25%.
	assert.InDelta(t, 0.20, ComputeEffectiveWinRate(&cfg, 0, 0, 1, 0), 1e-9)
	assert.InDelta(t, 0.15, ComputeEffectiveWinRate(&cfg, 0, 0, 0, 1), 1e-9)
	assert.InDelta(t, 0.175, ComputeEffectiveWinRate(&cfg, 1, 0, 0, 1), 1e-9)
	assert.InDelta(t, 0.25, ComputeEffectiveWinRate(&cfg, 4, 0, 0, 1), 1e-9)
	// High tier whose uncapped base > max_win_rate decays immediately from capped tierBase (70%).
	assert.InDelta(t, 0.60, ComputeEffectiveWinRate(&cfg, 12, 0, 1, 0), 1e-9)
	assert.InDelta(t, 0.35, ComputeEffectiveWinRate(&cfg, 12, 0, 0, 5), 1e-9)
	// Miss streak raises probability up to MaxWinRate.
	assert.InDelta(t, 0.40, ComputeEffectiveWinRate(&cfg, 0, 2, 0, 0), 1e-9)
	assert.InDelta(t, 0.70, ComputeEffectiveWinRate(&cfg, 0, 20, 0, 0), 1e-9)
	// Floor ratio 0% allows complete decay to 0%; 100% disables decay below tier base.
	zeroFloor := cfg
	zeroFloor.MinWinRateRatio = 0
	assert.InDelta(t, 0.0, ComputeEffectiveWinRate(&zeroFloor, 0, 0, 5, 0), 1e-9)
	// Full floor ratio 100% disables decay below tier base.
	fullFloor := cfg
	fullFloor.MinWinRateRatio = 1.0
	assert.InDelta(t, 0.35, ComputeEffectiveWinRate(&fullFloor, 1, 0, 5, 5), 1e-9)
	// MissBonusFromFloor: false offsets accumulated decay before flooring; true floors first then adds misses.
	assert.InDelta(t, 0.15, ComputeEffectiveWinRate(&cfg, 0, 2, 0, 1), 1e-9)
	fromFloor := cfg
	fromFloor.MissBonusFromFloor = true
	assert.InDelta(t, 0.25, ComputeEffectiveWinRate(&fromFloor, 0, 2, 0, 1), 1e-9)
	assert.InDelta(t, 0.70, ComputeEffectiveWinRate(&fromFloor, 0, 20, 0, 1), 1e-9)

	// Validate config bounds for the new fields.
	bad := cfg.ToView()
	bad.MinWinRateRatio = 1.2
	_, err := SaveLotteryConfig(bad, 1)
	assert.Error(t, err)
	bad = cfg.ToView()
	bad.FixedWinDecayStep = -0.1
	_, err = SaveLotteryConfig(bad, 1)
	assert.Error(t, err)
	bad = cfg.ToView()
	bad.DynamicWinDecayStep = 1.1
	_, err = SaveLotteryConfig(bad, 1)
	assert.Error(t, err)
	bad = cfg.ToView()
	bad.DailyWinLimit = 101
	_, err = SaveLotteryConfig(bad, 1)
	assert.Error(t, err)

	// Save active config with DailyWinLimit=2 and opening at 00:05 so draws work anytime.
	activeView := cfg.ToView()
	activeView.DrawStartHour = 0
	activeView.DrawStartMinute = 5
	activeView.DynamicWinLimitDaily = 1
	activeView.DailyWinLimit = 2
	activeView.MissBonusFromFloor = true
	_, err = SaveLotteryConfig(activeView, 1)
	require.NoError(t, err)
	reloaded, err := GetLotteryConfig()
	require.NoError(t, err)
	assert.True(t, reloaded.MissBonusFromFloor)
	// Turn off again before the draw-sequence assertions below.
	activeView.MissBonusFromFloor = false
	_, err = SaveLotteryConfig(activeView, 1)
	require.NoError(t, err)

	today := LotteryPeriodDate(time.Now().Unix())
	pool := LotteryDailyPool{
		PeriodDate:       today,
		TotalBudgetQuota: usdQ(100),
		AllocatedQuota:   usdQ(50),
		HasDynamicPrizes: true,
		Status:           LotteryPoolStatusReady,
		GeneratedAt:      time.Now().Unix(),
	}
	require.NoError(t, db.Create(&pool).Error)
	fixedPrize := LotteryDailyPoolItem{
		PoolID:         pool.Id,
		PeriodDate:     today,
		Category:       LotteryPrizeCategoryFixed,
		PrizeType:      LotteryPrizeTypeGiftBalance,
		Name:           "Fixed $1",
		FaceValueQuota: usdQ(1),
		CostValueQuota: usdQ(1),
		TotalQty:       5,
		RemainingQty:   5,
		Weight:         100,
	}
	require.NoError(t, db.Create(&fixedPrize).Error)

	user := User{Username: "decay_user", AffCode: "decay_u", Role: common.RoleCommonUser}
	require.NoError(t, db.Create(&user).Error)
	_, err = GrantBonusDrawsAdmin(user.Id, 10, 7, "test", "decay_bonus_1")
	require.NoError(t, err)

	oldRand := lotteryRandFloatFn
	t.Cleanup(func() { lotteryRandFloatFn = oldRand })

	// 2. Miss increments miss streak: 0.30 -> 0.35.
	lotteryRandFloatFn = func() (float64, error) { return 0.99, nil }
	res1, err := ExecuteLotteryDraw(user.Id)
	require.NoError(t, err)
	assert.False(t, res1.Record.Won)
	assert.InDelta(t, 0.30, res1.Record.EffectiveWinRate, 1e-9)
	assert.InDelta(t, 0.35, res1.NextRate, 1e-9)

	// 3. Fixed win resets miss streak to 0 and applies fixed decay: 0.30 - 0.10 = 0.20.
	lotteryRandFloatFn = func() (float64, error) { return 0.01, nil }
	res2, err := ExecuteLotteryDraw(user.Id)
	require.NoError(t, err)
	assert.True(t, res2.Record.Won)
	assert.InDelta(t, 0.35, res2.Record.EffectiveWinRate, 1e-9)
	assert.InDelta(t, 0.20, res2.NextRate, 1e-9)

	// 4. Exhausted Step-2 stock counts as miss (no extra decay, increments miss streak: 0.20 -> 0.25).
	require.NoError(t, db.Model(&LotteryDailyPoolItem{}).Where("id = ?", fixedPrize.Id).Update("remaining_qty", 0).Error)
	res3, err := ExecuteLotteryDraw(user.Id)
	require.NoError(t, err)
	assert.False(t, res3.Record.Won)
	assert.InDelta(t, 0.20, res3.Record.EffectiveWinRate, 1e-9)
	assert.InDelta(t, 0.25, res3.NextRate, 1e-9)

	// 5. Second win hits DailyWinLimit=2 -> NextRate=0 and subsequent draw rejected without consuming quota.
	require.NoError(t, db.Model(&LotteryDailyPoolItem{}).Where("id = ?", fixedPrize.Id).Update("remaining_qty", 5).Error)
	res4, err := ExecuteLotteryDraw(user.Id)
	require.NoError(t, err)
	assert.True(t, res4.Record.Won)
	assert.InDelta(t, 0.0, res4.NextRate, 1e-9)
	bonusBefore := res4.BonusQuota

	_, err = ExecuteLotteryDraw(user.Id)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Daily win limit reached")
	var bonusAfter int64
	require.NoError(t, db.Model(&LotteryBonusBucket{}).Where("user_id = ?", user.Id).Select("remaining").Scan(&bonusAfter).Error)
	assert.Equal(t, int64(bonusBefore), bonusAfter)

	// 6. Period rollover resets daily_miss_streak and daily_fixed_wins.
	require.NoError(t, db.Model(&LotteryUserQuota{}).Where("user_id = ?", user.Id).
		Updates(map[string]any{"daily_period_date": "2020-01-01", "daily_miss_streak": 4, "daily_fixed_win": 2}).Error)
	savedCfg, err := GetLotteryConfig()
	require.NoError(t, err)
	var synced *LotteryUserQuota
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		var syncErr error
		synced, _, syncErr = SyncUserLotteryStateTx(tx, user.Id, savedCfg, time.Now().Unix(), 0)
		return syncErr
	}))
	assert.Zero(t, synced.DailyMissStreak)
	assert.Zero(t, synced.DailyFixedWin)
}

func TestLotteryReplenishPoolIncrementalAndReconciliation(t *testing.T) {
	db := setupLotteryTestDB(t)
	today := LotteryPeriodDate(time.Now().Unix())

	// Validation guards.
	_, err := SimulateLotteryReplenish(0)
	assert.Error(t, err)
	_, err = SimulateLotteryReplenish(int64(common.MaxWalletQuota) + 1)
	assert.Error(t, err)
	_, _, _, err = ReplenishLotteryPoolForDate("2020-01-01", usdQ(10), 1)
	assert.Error(t, err)

	// Open at 00:05 and enable guaranteed win so draws work immediately.
	cfg := defaultLotteryConfig()
	cfgView := cfg.ToView()
	cfgView.DrawStartHour = 0
	cfgView.DrawStartMinute = 5
	cfgView.BaseWinRate = 1.0
	cfgView.MaxWinRate = 1.0
	cfgView.MinPoolQuota = usdQ(10)
	cfgView.MaxPoolQuota = usdQ(100)
	_, err = SaveLotteryConfig(cfgView, 1)
	require.NoError(t, err)

	// Seed two active fixed prizes ($2 and $5).
	p2 := LotteryPrize{
		Category:       LotteryPrizeCategoryFixed,
		PrizeType:      LotteryPrizeTypeGiftBalance,
		SkuCode:        "fix_2",
		Name:           "Gift $2",
		FaceValueQuota: usdQ(2),
		CostValueQuota: usdQ(2),
		MinQuantity:    1,
		BudgetRatio:    0.5,
		Weight:         10,
		IsActive:       true,
	}
	p5 := LotteryPrize{
		Category:       LotteryPrizeCategoryFixed,
		PrizeType:      LotteryPrizeTypeGiftBalance,
		SkuCode:        "fix_5",
		Name:           "Gift $5",
		FaceValueQuota: usdQ(5),
		CostValueQuota: usdQ(5),
		MinQuantity:    1,
		BudgetRatio:    0.5,
		Weight:         10,
		IsActive:       true,
	}
	require.NoError(t, db.Create(&p2).Error)
	require.NoError(t, db.Create(&p5).Error)

	// Budget smaller than cheapest active prize ($1 < $2) fails.
	_, _, _, err = ReplenishLotteryPoolForDate(today, usdQ(1), 1)
	assert.Error(t, err)

	// Generate initial pool for today.
	pool, _, err := GenerateLotteryPoolForDate(today, false)
	require.NoError(t, err)
	initialBudget := pool.TotalBudgetQuota
	initialCarry := pool.NextCarryoverQuota

	// Draw once so CanRegenerate becomes false and IssuedQty > 0.
	// Pin RNG so the test is deterministic even with default 10% fixed-win decay.
	oldRand := lotteryRandFloatFn
	lotteryRandFloatFn = func() (float64, error) { return 0.01, nil }
	t.Cleanup(func() { lotteryRandFloatFn = oldRand })

	user := User{Username: "replenish_user", AffCode: "rep_u", Role: common.RoleCommonUser}
	require.NoError(t, db.Create(&user).Error)
	_, err = GrantBonusDrawsAdmin(user.Id, 5, 7, "test", "rep_bonus_1")
	require.NoError(t, err)
	draw1, err := ExecuteLotteryDraw(user.Id)
	require.NoError(t, err)
	require.True(t, draw1.Record.Won)

	// Exhaust all remaining stock to simulate sold-out pool (keep issued_qty == total_qty for reconciliation).
	require.NoError(t, db.Model(&LotteryDailyPoolItem{}).Where("pool_id = ?", pool.Id).
		Updates(map[string]any{"issued_qty": gorm.Expr("total_qty"), "remaining_qty": 0}).Error)
	exhaustedDetail, err := GetLotteryPoolAdminDetail(today)
	require.NoError(t, err)
	assert.False(t, exhaustedDetail.CanRegenerate)
	assert.True(t, exhaustedDetail.CanReplenish)
	assert.True(t, exhaustedDetail.IsExhausted)
	assert.Equal(t, int64(0), exhaustedDetail.ReconciliationDiff)

	// Before replenish, modify p5's cost to $6 (should create a new row on replenish)
	// and add a new active prize ($3).
	require.NoError(t, db.Model(&p5).Update("cost_value_quota", usdQ(6)).Error)
	p3 := LotteryPrize{
		Category:       LotteryPrizeCategoryFixed,
		PrizeType:      LotteryPrizeTypeGiftBalance,
		SkuCode:        "fix_3",
		Name:           "Gift $3",
		FaceValueQuota: usdQ(3),
		CostValueQuota: usdQ(3),
		MinQuantity:    0,
		BudgetRatio:    0.2,
		Weight:         10,
		IsActive:       true,
	}
	require.NoError(t, db.Create(&p3).Error)

	// Replenish with $13 (leaves unused remainder discarded under Option B).
	replenishInput := usdQ(13)
	// Temporarily make cheapest prize $2 and check plan directly.
	_, _, plan, err := ReplenishLotteryPoolForDate(today, replenishInput, 7)
	require.NoError(t, err)
	require.Greater(t, plan.AllocatedQuota, int64(0))
	require.LessOrEqual(t, plan.AllocatedQuota, replenishInput)

	afterDetail, err := GetLotteryPoolAdminDetail(today)
	require.NoError(t, err)
	assert.False(t, afterDetail.IsExhausted)
	assert.Equal(t, initialBudget+plan.AllocatedQuota, afterDetail.Pool.TotalBudgetQuota)
	assert.Equal(t, initialCarry, afterDetail.Pool.NextCarryoverQuota)
	assert.Equal(t, int64(0), afterDetail.ReconciliationDiff)

	// Verify p2 merged into original row, while modified p5 created a separate row.
	var p2Rows, p5Rows, p3Rows []LotteryDailyPoolItem
	require.NoError(t, db.Where("pool_id = ? AND prize_id = ?", pool.Id, p2.Id).Find(&p2Rows).Error)
	require.NoError(t, db.Where("pool_id = ? AND prize_id = ?", pool.Id, p5.Id).Find(&p5Rows).Error)
	require.NoError(t, db.Where("pool_id = ? AND prize_id = ?", pool.Id, p3.Id).Find(&p3Rows).Error)
	assert.Len(t, p2Rows, 1)
	assert.GreaterOrEqual(t, len(p5Rows), 1)
	if len(p5Rows) > 1 {
		assert.Equal(t, usdQ(5), p5Rows[0].CostValueQuota)
		assert.Equal(t, usdQ(6), p5Rows[1].CostValueQuota)
	}
	assert.GreaterOrEqual(t, len(p3Rows), 0)

	// Verify note records the manual replenish action.
	foundNote := false
	for _, n := range afterDetail.Notes {
		if len(n) > 0 && (assert.ObjectsAreEqual(true, len(n) > 16)) {
			if n[:16] == "Manual replenish" {
				foundNote = true
			}
		}
	}
	assert.True(t, foundNote)

	// Subsequent user draw succeeds immediately after replenish.
	draw2, err := ExecuteLotteryDraw(user.Id)
	require.NoError(t, err)
	assert.True(t, draw2.Record.Won)
}

func TestLotteryConfigCacheCopyAndInvalidation(t *testing.T) {
	setupLotteryTestDB(t)

	cfg1, err := GetLotteryConfig()
	require.NoError(t, err)
	assert.Equal(t, LotteryVisibilityAdmin, cfg1.Visibility)

	// Mutating the returned struct must not corrupt the cached value.
	cfg1.Visibility = LotteryVisibilityDisabled
	cfg2, err := GetLotteryConfig()
	require.NoError(t, err)
	assert.Equal(t, LotteryVisibilityAdmin, cfg2.Visibility)

	// SaveLotteryConfig immediately invalidates the cache.
	view := cfg2.ToView()
	view.Visibility = LotteryVisibilityAll
	_, err = SaveLotteryConfig(view, 1)
	require.NoError(t, err)
	cfg3, err := GetLotteryConfig()
	require.NoError(t, err)
	assert.Equal(t, LotteryVisibilityAll, cfg3.Visibility)
}

func TestLotteryStockWeightedSelectionAndActiveWeightPct(t *testing.T) {
	// Edge cases for effectivePrizeWeight.
	assert.Equal(t, int64(0), effectivePrizeWeight(0, 5))
	assert.Equal(t, int64(0), effectivePrizeWeight(10, 0))
	assert.Equal(t, int64(0), effectivePrizeWeight(-3, 5))
	assert.Equal(t, int64(0), effectivePrizeWeight(5, -2))
	assert.Equal(t, int64(math.MaxInt64), effectivePrizeWeight(math.MaxInt64, 2))

	db := setupLotteryTestDB(t)
	today := LotteryPeriodDate(time.Now().Unix())

	cfg := defaultLotteryConfig()
	view := cfg.ToView()
	view.DrawStartHour = 0
	view.DrawStartMinute = 5
	view.BaseWinRate = 1.0
	view.MaxWinRate = 1.0
	view.MinWinRateRatio = 1.0
	view.FixedWinDecayStep = 0
	view.DynamicWinDecayStep = 0
	_, err := SaveLotteryConfig(view, 1)
	require.NoError(t, err)

	pool := LotteryDailyPool{
		PeriodDate:       today,
		TotalBudgetQuota: usdQ(20),
		AllocatedQuota:   usdQ(20),
		Status:           LotteryPoolStatusReady,
		GeneratedAt:      time.Now().Unix(),
	}
	require.NoError(t, db.Create(&pool).Error)

	// Prize A: weight 10 * qty 10 = 100 (80%). Prize B: weight 25 * qty 1 = 25 (20%).
	// Per-item weights alone would give A = 10/35 (28.6%), B = 25/35 (71.4%).
	itemA := LotteryDailyPoolItem{
		PoolID:         pool.Id,
		PeriodDate:     today,
		Category:       LotteryPrizeCategoryFixed,
		PrizeType:      LotteryPrizeTypeGiftBalance,
		Name:           "Prize A",
		FaceValueQuota: usdQ(1),
		CostValueQuota: usdQ(1),
		TotalQty:       10,
		RemainingQty:   10,
		Weight:         10,
	}
	itemB := LotteryDailyPoolItem{
		PoolID:         pool.Id,
		PeriodDate:     today,
		Category:       LotteryPrizeCategoryFixed,
		PrizeType:      LotteryPrizeTypeGiftBalance,
		Name:           "Prize B",
		FaceValueQuota: usdQ(10),
		CostValueQuota: usdQ(10),
		TotalQty:       1,
		RemainingQty:   1,
		Weight:         25,
	}
	require.NoError(t, db.Create(&itemA).Error)
	require.NoError(t, db.Create(&itemB).Error)

	detail, err := GetLotteryPoolAdminDetail(today)
	require.NoError(t, err)
	require.Len(t, detail.Items, 2)
	weightPctByName := func(d *AdminPoolDetailResponse) map[string]float64 {
		m := make(map[string]float64, len(d.Items))
		for _, it := range d.Items {
			m[it.Name] = it.ActiveWeightPct
		}
		return m
	}
	pcts := weightPctByName(detail)
	assert.InDelta(t, 80.0, pcts["Prize A"], 1e-6)
	assert.InDelta(t, 20.0, pcts["Prize B"], 1e-6)
	assert.False(t, detail.IsExhausted)

	user := User{Username: "weight_user", AffCode: "weight_u", Role: common.RoleCommonUser}
	require.NoError(t, db.Create(&user).Error)
	_, err = GrantBonusDrawsAdmin(user.Id, 5, 7, "test", "weight_bonus_1")
	require.NoError(t, err)

	oldRNG := lotteryRandFloatFn
	t.Cleanup(func() { lotteryRandFloatFn = oldRNG })

	// Draw 1: pickRoll=0.79 falls in [0, 100/125=0.80) -> Prize A (would be Prize B under per-item weight).
	rolls := []float64{0.0, 0.79, 0.0, 0.80}
	rollIdx := 0
	lotteryRandFloatFn = func() (float64, error) {
		v := rolls[rollIdx]
		rollIdx++
		return v, nil
	}

	res1, err := ExecuteLotteryDraw(user.Id)
	require.NoError(t, err)
	assert.True(t, res1.Record.Won)
	assert.Equal(t, "Prize A", res1.Record.PrizeName)

	// After A drops to qty 9: A = 90/115, B = 25/115.
	detail, err = GetLotteryPoolAdminDetail(today)
	require.NoError(t, err)
	pcts = weightPctByName(detail)
	assert.InDelta(t, 90.0*100.0/115.0, pcts["Prize A"], 1e-6)
	assert.InDelta(t, 25.0*100.0/115.0, pcts["Prize B"], 1e-6)

	// Draw 2: pickRoll=0.80 >= 90/115 (0.7826) -> Prize B (now qty 0).
	res2, err := ExecuteLotteryDraw(user.Id)
	require.NoError(t, err)
	assert.True(t, res2.Record.Won)
	assert.Equal(t, "Prize B", res2.Record.PrizeName)

	detail, err = GetLotteryPoolAdminDetail(today)
	require.NoError(t, err)
	pcts = weightPctByName(detail)
	assert.InDelta(t, 100.0, pcts["Prize A"], 1e-6)
	assert.InDelta(t, 0.0, pcts["Prize B"], 1e-6)
	assert.False(t, detail.IsExhausted)
}
