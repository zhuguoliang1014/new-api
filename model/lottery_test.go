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

	t.Cleanup(func() {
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
	assert.InDelta(t, 0.30, ComputeEffectiveWinRate(&cfg, 0, 0), 1e-9)
	assert.InDelta(t, 0.35, ComputeEffectiveWinRate(&cfg, 1, 0), 1e-9)
	assert.InDelta(t, 0.40, ComputeEffectiveWinRate(&cfg, 2, 0), 1e-9)
	assert.InDelta(t, 0.45, ComputeEffectiveWinRate(&cfg, 3, 0), 1e-9)
	assert.InDelta(t, 0.70, ComputeEffectiveWinRate(&cfg, 12, 0), 1e-9)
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
