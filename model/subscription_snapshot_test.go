package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/require"
)

func TestPurchasedSubscriptionKeepsOriginalPlanAfterEdit(t *testing.T) {
	truncateTables(t)
	plan := &SubscriptionPlan{Title: "Original GPT month", AllowedGroups: []string{DefaultSubscriptionGroup, "claude混池"}, Enabled: true, PriceAmount: 100, PriceCNY: 100, TotalAmount: 50000000, DurationUnit: "month", DurationValue: 1, AllowedChannelTypes: "1", BillingRatio: common.GetPointer(0.3)}
	require.NoError(t, DB.Create(plan).Error)
	sub, err := CreateUserSubscriptionFromPlanTx(DB, 123, plan, "admin")
	require.NoError(t, err)
	require.NoError(t, DB.Model(plan).Updates(map[string]any{"title": "Changed", "allowed_groups": `["other"]`, "billing_ratio": 0.9, "allowed_channel_types": "14", "quota_reset_period": "daily"}).Error)
	InvalidateSubscriptionPlanCache(plan.Id)
	summaries := buildSubscriptionSummaries([]UserSubscription{*sub})
	require.Equal(t, "Original GPT month", summaries[0].PlanTitle)
	require.Equal(t, []string{DefaultSubscriptionGroup, "claude混池"}, summaries[0].Plan.AllowedGroups)
	serialized, err := common.Marshal(summaries[0])
	require.NoError(t, err)
	require.Contains(t, string(serialized), `"allowed_groups":["【新】GPT稳定号池","claude混池"]`)
	require.NotContains(t, string(serialized), `"plan":`)
	require.Equal(t, "1", summaries[0].Plan.AllowedChannelTypes)
	require.InDelta(t, 0.3, *summaries[0].Plan.BillingRatio, 0.000001)
}

func TestSubscriptionPromotionBoundariesPreserveQuota(t *testing.T) {
	plan := &SubscriptionPlan{Id: 1, PriceAmount: 100, PriceCNY: 100, TotalAmount: 50000000, BillingRatio: common.GetPointer(0.3), DiscountRate: common.GetPointer(0.8), DiscountStartsAt: 100, DiscountEndsAt: 200}
	require.NoError(t, plan.ValidatePromotion())
	for _, test := range []struct {
		now   int64
		price float64
	}{{99, 100}, {100, 80}, {199, 80}, {200, 100}, {201, 100}} {
		quote := plan.PurchaseQuote(test.now)
		require.Equal(t, test.price, quote.PriceCNY)
		require.Equal(t, test.price, quote.PriceAmount)
		require.Equal(t, plan.TotalAmount, quote.TotalAmount)
		require.InDelta(t, 0.3, *quote.BillingRatio, 0.000001)
	}
	require.Equal(t, 100.0, plan.PriceCNY)
	require.Error(t, plan.CheckExpectedPrice(common.GetPointer(80.0), true))
	require.Error(t, plan.CheckExpectedPrice(nil, true))
	require.NoError(t, plan.CheckExpectedPrice(common.GetPointer(100.0), true))
	plan.DiscountEndsAt = 0
	require.Error(t, plan.ValidatePromotion())
	plan.DiscountRate = common.GetPointer(0.0)
	require.Error(t, plan.ValidatePromotion())
}

func TestCampaignSubscriptionGiftLockedAtPurchase(t *testing.T) {
	truncateTables(t)
	const key = operation_setting.RechargeCampaignOptionKey
	const offer = `{"enabled":true,"fiat":true,"starts_at":100,"ends_at":253402300799,"subscription_freeze_cards":1,"tiers":[{"min_amount":0,"bonus_percent":5}]}`
	settings := operation_setting.GetPaymentSetting()
	previousSettings, previousOptions := *settings, common.OptionMap
	t.Cleanup(func() { *settings, common.OptionMap = previousSettings, previousOptions })
	settings.ComplianceConfirmed = true
	settings.ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
	common.OptionMap = map[string]string{key: offer}
	plan := &SubscriptionPlan{Title: "Campaign", Enabled: true, PriceCNY: 100, PriceAmount: 100, TotalAmount: 50000000, DurationUnit: "month", DurationValue: 1, DiscountRate: common.GetPointer(0.8), DiscountStartsAt: 100, DiscountEndsAt: 253402300799}
	require.NoError(t, DB.Create(plan).Error)
	require.Zero(t, plan.PurchaseQuote(99).FreezeCards)
	require.Equal(t, 1, plan.PurchaseQuote(100).FreezeCards)
	require.Zero(t, plan.PurchaseQuote(253402300799).FreezeCards)
	require.Zero(t, plan.FreezeCards)
	user := &User{Username: "campaign_card", Status: common.UserStatusEnabled}
	require.NoError(t, DB.Create(user).Error)
	quote, err := GetSubscriptionPurchasePlanById(plan.Id)
	require.NoError(t, err)
	require.Equal(t, 80.0, quote.PriceCNY)
	order := &SubscriptionOrder{UserId: user.Id, PlanId: plan.Id, TradeNo: "campaign-subscription-paid", Money: 80, PaymentProvider: SubscriptionPaymentProviderHupijiao, Status: common.TopUpStatusPending, QuotedPlan: quote}
	require.NoError(t, order.Insert())
	delete(common.OptionMap, key)
	require.Error(t, validateSubscriptionQuote(plan, quote, common.GetTimestamp()))
	for range 2 {
		require.NoError(t, CompleteHupijiaoSubscriptionOrder(order.TradeNo, 80, "verified"))
	}
	require.NoError(t, DB.First(user, user.Id).Error)
	require.Equal(t, 1, user.FreezeCards)
	var sub UserSubscription
	require.NoError(t, DB.Where("user_id = ?", user.Id).First(&sub).Error)
	require.Equal(t, 1, sub.FreezeCardsGranted)
}

func TestOrderDeliversPurchasedSnapshotAfterPlanEditAndDeletion(t *testing.T) {
	truncateTables(t)
	plan := &SubscriptionPlan{Title: "Purchased GPT", Enabled: true, PriceAmount: 100, PriceCNY: 100, TotalAmount: 50000000, DurationUnit: "month", DurationValue: 1, AllowedChannelTypes: "1", BillingRatio: common.GetPointer(0.3), SalesLimit: 1}
	require.NoError(t, DB.Create(plan).Error)
	buyer := User{Username: "snapshot-buyer", Status: common.UserStatusEnabled}
	require.NoError(t, DB.Create(&buyer).Error)
	order := &SubscriptionOrder{UserId: buyer.Id, PlanId: plan.Id, TradeNo: "snapshot-paid", Money: 100, PaymentProvider: SubscriptionPaymentProviderHupijiao, Status: common.TopUpStatusPending}
	require.NoError(t, order.Insert())
	require.NoError(t, DB.Model(plan).Updates(map[string]any{"title": "New product", "billing_ratio": 0.9, "total_amount": 1, "allowed_channel_types": "14"}).Error)
	require.NoError(t, DB.Delete(plan).Error)
	InvalidateSubscriptionPlanCache(plan.Id)
	require.NoError(t, CompleteHupijiaoSubscriptionOrder(order.TradeNo, 100, "verified"))
	require.NoError(t, CompleteHupijiaoSubscriptionOrder(order.TradeNo, 100, "verified"))
	var subs []UserSubscription
	require.NoError(t, DB.Where("plan_id = ?", plan.Id).Find(&subs).Error)
	require.Len(t, subs, 1)
	require.EqualValues(t, 50000000, subs[0].AmountTotal)
	summaries := buildSubscriptionSummaries(subs)
	require.Equal(t, "Purchased GPT", summaries[0].PlanTitle)
	require.Equal(t, "1", summaries[0].Plan.AllowedChannelTypes)
	require.InDelta(t, 0.3, *summaries[0].Plan.BillingRatio, 0.000001)
}

func TestLimitedEditionWithZeroStockCannotBePurchased(t *testing.T) {
	truncateTables(t)
	plan := &SubscriptionPlan{Title: "Limited", Enabled: true, LimitedSale: true, SalesLimit: 0, PriceAmount: 1, PriceCNY: 1, TotalAmount: 10, DurationUnit: "month", DurationValue: 1}
	require.NoError(t, DB.Create(plan).Error)
	order := &SubscriptionOrder{UserId: 123, PlanId: plan.Id, TradeNo: "limited-zero", Status: common.TopUpStatusPending}
	require.ErrorIs(t, order.Insert(), ErrSubscriptionSoldOut)
	require.NoError(t, DB.Model(plan).Update("sales_limit", 1).Error)
	require.NoError(t, order.Insert())
	require.ErrorIs(t, (&SubscriptionOrder{UserId: 123, PlanId: plan.Id, TradeNo: "limited-zero-two", Status: common.TopUpStatusPending}).Insert(), ErrSubscriptionSalesReserved)
}

func TestLegacySnapshotAndBillingAreUnaffectedByCatalogEdits(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&SubscriptionPreConsumeRecord{}))
	plan := &SubscriptionPlan{Title: "Legacy GPT", Enabled: true, PriceAmount: 50, PriceCNY: 49, TotalAmount: 1000000, DurationUnit: "month", DurationValue: 1, AllowedChannelTypes: "1", BillingRatio: common.GetPointer(0.3)}
	require.NoError(t, DB.Create(plan).Error)
	sub := &UserSubscription{UserId: 234, PlanId: plan.Id, AmountTotal: 1000000, StartTime: common.GetTimestamp(), EndTime: common.GetTimestamp() + 86400, Status: "active"}
	require.NoError(t, DB.Create(sub).Error)
	require.NoError(t, SnapshotLegacySubscriptionPlanTx(DB, plan.Id))
	var first UserSubscription
	require.NoError(t, DB.First(&first, sub.Id).Error)
	require.NotEmpty(t, first.PlanSnapshot)
	require.NoError(t, DB.Model(plan).Updates(map[string]any{"title": "Claude", "billing_ratio": 0.9, "allowed_channel_types": "14"}).Error)
	require.NoError(t, SnapshotLegacySubscriptionPlanTx(DB, plan.Id))
	var second UserSubscription
	require.NoError(t, DB.First(&second, sub.Id).Error)
	require.Equal(t, first.PlanSnapshot, second.PlanSnapshot)
	require.Equal(t, first.StartTime, second.StartTime)
	require.Equal(t, first.EndTime, second.EndTime)
	InvalidateSubscriptionPlanCache(plan.Id)
	result, err := PreConsumeUserSubscriptionWithPricing("snapshot-billing-test", 234, DefaultSubscriptionGroup, 360, 1000, false)
	require.NoError(t, err)
	require.InDelta(t, 0.3, result.BillingRatio, 0.000001)
	require.EqualValues(t, 300, result.PreConsumed)
	require.NoError(t, DB.Where("request_id = ?", "snapshot-billing-test").Delete(&SubscriptionPreConsumeRecord{}).Error)
}

func TestSubscriptionPromotionPriceFloor(t *testing.T) {
	plan := &SubscriptionPlan{Id: 1, DurationUnit: "month", DurationValue: 1, PriceCNY: 999, PriceAmount: 4343.47826, TotalAmount: 2171739130, AllowedChannelTypes: "1", QuotaResetPeriod: "never", BillingRatio: common.GetPointer(1.0), MinimumEffectiveRatio: common.GetPointer(0.18), DiscountRate: common.GetPointer(0.8), DiscountEndsAt: common.GetTimestamp() + 3600}
	require.NoError(t, plan.ValidatePromotion(), "0.23 × 0.8 = 0.184 remains above 0.18")
	plan.DiscountRate = common.GetPointer(0.78)
	require.Error(t, plan.ValidatePromotion(), "0.23 × 0.78 = 0.1794 falls below the floor")
	plan.DiscountRate = common.GetPointer(0.8)
	plan.QuotaResetPeriod = "daily"
	require.Error(t, plan.ValidatePromotion(), "a repeating allowance cannot use a single-month price floor")
}

func TestRemovedCatalogPlanPreservesAdministrativeResetAndBilling(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&SubscriptionPreConsumeRecord{}))
	plan := &SubscriptionPlan{Title: "Archived monthly", Enabled: true, PriceAmount: 1, PriceCNY: 1, TotalAmount: 10000, DurationUnit: "month", DurationValue: 1, QuotaResetPeriod: "never", AllowedChannelTypes: "1", BillingRatio: common.GetPointer(1.0)}
	require.NoError(t, DB.Create(plan).Error)
	sub, err := CreateUserSubscriptionFromPlanTx(DB, 456, plan, "test")
	require.NoError(t, err)
	require.NoError(t, DB.Model(sub).Update("amount_used", 200).Error)
	require.NoError(t, DB.Delete(plan).Error)
	InvalidateSubscriptionPlanCache(plan.Id)
	reset, err := AdminResetUserSubscriptionsByPlan(456, plan.Id, true)
	require.NoError(t, err)
	require.Equal(t, 1, reset.ResetCount)
	got, err := PreConsumeUserSubscriptionWithPricing("archived-snapshot", 456, DefaultSubscriptionGroup, 10, 100, false)
	require.NoError(t, err)
	require.EqualValues(t, 100, got.PreConsumed)
	require.NoError(t, DB.Where("request_id = ?", "archived-snapshot").Delete(&SubscriptionPreConsumeRecord{}).Error)
}

func TestSubscriptionPurchasedUnitValueValidity(t *testing.T) {
	oldUnit := common.QuotaPerUnit
	defer func() { common.QuotaPerUnit = oldUnit }()
	common.QuotaPerUnit = 500000
	for _, tc := range []struct {
		name, source, reset, status string
		price                       float64
		total                       int64
	}{
		{name: "legacy CNY fixed quote", source: "hupijiao", price: 100, total: 200000000, status: "valid"},
		{name: "gift", source: "admin", price: 100, total: 200000000, status: "gift"},
		{name: "free", source: "hupijiao", total: 200000000, status: "invalid_price"},
		{name: "reset", source: "hupijiao", price: 100, total: 200000000, reset: "monthly", status: "reset"},
		{name: "unlimited", source: "hupijiao", price: 100, status: "unlimited"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := SubscriptionPlan{Id: 1, PriceCNY: tc.price, TotalAmount: tc.total, QuotaResetPeriod: tc.reset}
			snapshot, err := encodeSubscriptionPlan(&p)
			require.NoError(t, err)
			sub := UserSubscription{Source: tc.source, PlanSnapshot: snapshot, AmountTotal: 1, AmountUsed: 999999}
			value, status := sub.purchasedUnitValue()
			require.Equal(t, tc.status, status)
			if status == "valid" {
				require.Equal(t, 0.25, value)
			} else {
				require.Zero(t, value)
			}
		})
	}
	sub := UserSubscription{Source: "order"}
	_, status := sub.purchasedUnitValue()
	require.Equal(t, "missing", status)
	p := SubscriptionPlan{Id: 1, PriceCNY: 100, TotalAmount: 200000000, PurchaseUnitValue: common.GetPointer(0.25), PurchaseUnitValueStatus: "valid"}
	snapshot, err := encodeSubscriptionPlan(&p)
	require.NoError(t, err)
	sub.PlanSnapshot = snapshot
	common.QuotaPerUnit = 1000000 // an issued receipt is not revalued with a later site setting
	value, status := sub.purchasedUnitValue()
	require.Equal(t, "valid", status)
	require.Equal(t, 0.25, value)
}

func TestSubscriptionLegacyOrderValueUsesOriginalReceipt(t *testing.T) {
	truncateTables(t)
	quote := SubscriptionPlan{Id: 991, PriceCNY: 100, PriceAmount: 400, Currency: "USD", TotalAmount: 200000000}
	snapshot, err := encodeSubscriptionPlan(&quote)
	require.NoError(t, err)
	sub := UserSubscription{UserId: 9991, PlanId: quote.Id, PlanSnapshot: snapshot, Source: "order", Status: "active", AmountTotal: 1, AmountUsed: 999999}
	require.NoError(t, DB.Create(&sub).Error)
	_, status := sub.purchasedUnitValue()
	require.Equal(t, "missing_receipt", status)
	order := SubscriptionOrder{UserId: sub.UserId, PlanId: sub.PlanId, PlanSnapshot: snapshot, TradeNo: "legacy-unit-value", Status: common.TopUpStatusSuccess, CompleteTime: sub.CreatedAt, Money: 100, PaymentProvider: PaymentProviderEpay}
	require.NoError(t, DB.Create(&order).Error)
	value, status := sub.purchasedUnitValue()
	require.Equal(t, "valid", status)
	require.Equal(t, 0.25, value)
	require.NoError(t, DB.Model(&order).Update("money", 99).Error)
	_, status = sub.purchasedUnitValue()
	require.Equal(t, "invalid_price", status)
	require.NoError(t, DB.Model(&order).Update("money", 100).Error)
	duplicate := order
	duplicate.Id = 0
	duplicate.TradeNo = "legacy-unit-value-ambiguous"
	require.NoError(t, DB.Create(&duplicate).Error)
	_, status = sub.purchasedUnitValue()
	require.Equal(t, "missing_receipt", status)
}
