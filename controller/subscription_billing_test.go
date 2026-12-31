package controller

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Calcium-Ion/go-epay/epay"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	kittypes "github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	hosttypes "github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func subscriptionBillingDB(t *testing.T, committed ...bool) *gorm.DB {
	useTransaction := len(committed) == 0 || !committed[0]
	t.Helper()
	require.NoError(t, i18n.Init())
	oldGroups := ratio_setting.GroupRatio2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(oldGroups)) })
	groups := ratio_setting.GetGroupRatioCopy()
	groups[model.DefaultSubscriptionGroup] = 0.36
	groupJSON, err := common.Marshal(groups)
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(string(groupJSON)))
	dialect := common.DatabaseTypeSQLite
	var driver gorm.Dialector = sqlite.Open(":memory:")
	switch os.Getenv("TEST_SUBSCRIPTION_CONTROLLER_DIALECT") {
	case "mysql":
		dialect = common.DatabaseTypeMySQL
		driver = mysql.Open(os.Getenv("TEST_SUBSCRIPTION_MYSQL_DSN"))
	case "postgres":
		dialect = common.DatabaseTypePostgreSQL
		driver = postgres.New(postgres.Config{DSN: os.Getenv("TEST_SUBSCRIPTION_POSTGRES_DSN"), PreferSimpleProtocol: true})
	}
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldConsume, oldExport := common.LogConsumeEnabled, common.DataExportEnabled
	oldMain, oldLog := common.MainDatabaseType(), common.LogDatabaseType()
	oldRedis, oldBatch, oldMemory := common.RedisEnabled, common.BatchUpdateEnabled, common.MemoryCacheEnabled
	oldMaster := common.IsMasterNode
	t.Setenv("LOG_SQL_DSN", "")
	common.SetDatabaseTypes(dialect, dialect)
	common.IsMasterNode = false
	common.RedisEnabled, common.BatchUpdateEnabled, common.MemoryCacheEnabled = false, false, false
	t.Cleanup(func() {
		if useTransaction {
			require.NoError(t, db.Rollback().Error)
		}
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.LogConsumeEnabled, common.DataExportEnabled = oldConsume, oldExport
		common.SetDatabaseTypes(oldMain, oldLog)
		require.NoError(t, model.InitLogDB())
		model.LOG_DB = oldLogDB
		common.SetDatabaseTypes(oldMain, oldLog)
		common.IsMasterNode = oldMaster
		common.RedisEnabled, common.BatchUpdateEnabled, common.MemoryCacheEnabled = oldRedis, oldBatch, oldMemory
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.TopUp{}, &model.GiftQuota{}, &model.WalletGiftAllocation{}, &model.SubscriptionPlan{}, &model.SubscriptionOrder{}, &model.UserSubscription{}, &model.SubscriptionPreConsumeRecord{}, &model.Channel{}, &model.Log{}, &model.SystemTask{}))
	if useTransaction {
		db = db.Begin()
		require.NoError(t, db.Error)
	}
	model.DB, model.LOG_DB = db, db
	// Reuse startup initialization for dialect-specific identifier quoting.
	require.NoError(t, model.InitLogDB())
	common.LogConsumeEnabled, common.DataExportEnabled = true, false
	return db
}

func TestSubscriptionBillingPreferenceAndPriorityAPI(t *testing.T) {
	db := subscriptionBillingDB(t)
	setting := dto.UserSetting{Language: "en", SidebarModules: "preserved", QuotaWarningThreshold: 42, BillingPreference: "subscription_only"}
	user := model.User{Username: "preference-api", Quota: 1000, Status: common.UserStatusEnabled}
	user.SetSetting(setting)
	require.NoError(t, db.Create(&user).Error)
	call := func(method, body string, handler gin.HandlerFunc) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Set("id", user.Id)
		c.Request = httptest.NewRequest(method, "/api/subscription/self", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		handler(c)
		return recorder
	}
	readPreference := func(expected string) {
		t.Helper()
		var response struct {
			Success bool
			Data    struct {
				BillingPreference string `json:"billing_preference"`
			}
		}
		require.NoError(t, common.Unmarshal(call(http.MethodGet, "", GetSubscriptionSelf).Body.Bytes(), &response))
		require.True(t, response.Success)
		assert.Equal(t, expected, response.Data.BillingPreference)
	}
	readPreference("subscription_first")
	for _, pref := range []string{"wallet_first", "subscription_first"} {
		response := call(http.MethodPut, fmt.Sprintf(`{"billing_preference":%q}`, pref), UpdateSubscriptionPreference)
		require.Contains(t, response.Body.String(), `"success":true`)
		require.NoError(t, db.First(&user, user.Id).Error)
		stored := user.GetSetting()
		setting.BillingPreference = pref
		assert.Equal(t, setting, stored, "saving preference must preserve other settings")
		readPreference(pref)
	}
	for _, body := range []string{`{}`, `{"billing_preference":"wallet_only"}`, `{"billing_preference":"invalid"}`, `{"billing_preference":null}`, `{"billing_preference":1}`} {
		response := call(http.MethodPut, body, UpdateSubscriptionPreference)
		require.Contains(t, response.Body.String(), `"success":false`)
		readPreference("subscription_first")
	}
	now := model.GetDBTimestamp()
	subs := []model.UserSubscription{
		{UserId: user.Id, PlanId: 1, Status: "active", EndTime: now + 3600},
		{UserId: user.Id, PlanId: 1, Status: "active", EndTime: now + 3600},
		{UserId: user.Id + 1, PlanId: 1, Status: "active", EndTime: now + 3600},
		{UserId: user.Id, PlanId: 1, Status: "frozen", EndTime: now + 3600},
		{UserId: user.Id, PlanId: 1, Status: "active", EndTime: now - 1},
	}
	require.NoError(t, db.Create(&subs).Error)
	body, err := common.Marshal(SubscriptionPriorityRequest{Items: []model.SubscriptionPriorityItem{{Id: subs[0].Id, Priority: 1}, {Id: subs[1].Id, Priority: 2}}})
	require.NoError(t, err)
	require.Contains(t, call(http.MethodPut, string(body), UpdateSubscriptionPriority).Body.String(), `"success":true`)
	for _, id := range []int{subs[0].Id, subs[2].Id, subs[3].Id, subs[4].Id, subs[4].Id + 1000} {
		body, err = common.Marshal(SubscriptionPriorityRequest{Items: []model.SubscriptionPriorityItem{{Id: subs[0].Id, Priority: 10}, {Id: id, Priority: 20}}})
		require.NoError(t, err)
		require.Contains(t, call(http.MethodPut, string(body), UpdateSubscriptionPriority).Body.String(), `"success":false`)
		var persisted []model.UserSubscription
		require.NoError(t, db.Order("id").Find(&persisted).Error)
		assert.Equal(t, 1, persisted[0].UserPriority, "invalid batches must not partially update")
		assert.Equal(t, 2, persisted[1].UserPriority)
		for _, sub := range persisted[2:] {
			assert.Zero(t, sub.UserPriority)
		}
	}
}

func TestSubscriptionGroupRestrictionSavesAndValidates(t *testing.T) {
	db := subscriptionBillingDB(t)
	confirmPaymentComplianceForTest(t)
	// These are the configured groups exposed by /api/group/.
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"【新】GPT稳定号池":0.36,"claude混池":0.8,"group,with,commas":1}`))
	plan := model.SubscriptionPlan{Title: "group plan", PriceAmount: 10, PriceCNY: 70}
	for _, tc := range []struct {
		name            string
		groups          []string
		update, invalid bool
		expected        []string
	}{
		{name: "legacy create defaults to designated group", expected: []string{model.DefaultSubscriptionGroup}},
		{name: "multiple configured groups", update: true, groups: []string{" claude混池 ", model.DefaultSubscriptionGroup, "claude混池", "group,with,commas"}, expected: []string{"claude混池", model.DefaultSubscriptionGroup, "group,with,commas"}},
		{name: "empty list cannot remove restriction", update: true, groups: []string{}, invalid: true},
		{name: "unknown group cannot be saved", update: true, groups: []string{"missing"}, invalid: true},
		{name: "auto is not a concrete group", update: true, groups: []string{"auto"}, invalid: true},
		{name: "unknown group cannot be created", groups: []string{"missing"}, invalid: true},
		{name: "single group replaces multiple groups", update: true, groups: []string{"claude混池"}, expected: []string{"claude混池"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requestPlan := plan
			requestPlan.AllowedGroups = tc.groups
			body, err := common.Marshal(AdminUpsertSubscriptionPlanRequest{Plan: requestPlan})
			require.NoError(t, err)
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/subscription/admin/plans", bytes.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			if tc.update {
				c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(plan.Id)}}
				AdminUpdateSubscriptionPlan(c)
			} else {
				AdminCreateSubscriptionPlan(c)
			}
			if tc.invalid {
				require.Contains(t, recorder.Body.String(), `"success":false`)
				var saved model.SubscriptionPlan
				require.NoError(t, db.First(&saved, plan.Id).Error)
				assert.Equal(t, plan.AllowedGroups, saved.AllowedGroups)
			} else {
				require.Contains(t, recorder.Body.String(), `"success":true`)
				require.NoError(t, db.Where("title = ?", plan.Title).First(&plan).Error)
				assert.Equal(t, tc.expected, plan.AllowedGroups)
			}
			var count int64
			require.NoError(t, db.Model(&model.SubscriptionPlan{}).Count(&count).Error)
			assert.EqualValues(t, 1, count)
		})
	}
	t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
}

func TestSubscriptionGroupEligibilityIgnoresModelAndTransport(t *testing.T) {
	for _, tc := range []struct {
		name, group, model string
		source             string
	}{
		{"GPT in allowed group", model.DefaultSubscriptionGroup, "gpt-6.1-sol", service.BillingSourceSubscription},
		{"second allowed group", "claude混池", "claude-custom", service.BillingSourceSubscription},
		{"custom model in allowed group", model.DefaultSubscriptionGroup, "private-alias", service.BillingSourceSubscription},
		{"GPT in another key group", "other", "gpt-6.1-sol", service.BillingSourceWallet},
		{"unresolved auto group", "auto", "gpt-6.1-sol", service.BillingSourceWallet},
		{"missing group fails closed", "", "gpt-6.1-sol", service.BillingSourceWallet},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := subscriptionBillingDB(t)
			user := model.User{Username: "groups", Quota: 1000, Status: common.UserStatusEnabled}
			require.NoError(t, db.Create(&user).Error)
			token := model.Token{UserId: user.Id, Key: "groups-token", Group: tc.group, RemainQuota: 1000, Status: common.TokenStatusEnabled}
			require.NoError(t, db.Create(&token).Error)
			plan := model.SubscriptionPlan{Title: "group plan", AllowedGroups: []string{model.DefaultSubscriptionGroup, "claude混池"}, AllowedChannelTypes: "1", BillingRatio: common.GetPointer(0.5), QuotaResetPeriod: model.SubscriptionResetNever}
			require.NoError(t, db.Create(&plan).Error)
			model.InvalidateSubscriptionPlanCache(plan.Id)
			t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
			sub, err := model.CreateUserSubscriptionFromPlanTx(db, user.Id, &plan, "admin")
			require.NoError(t, err)
			require.NoError(t, db.Model(sub).Update("amount_total", 1000).Error)
			// Purchased groups survive catalog edits, just like price and quota.
			require.NoError(t, db.Model(&plan).Update("allowed_groups", `["other"]`).Error)
			model.InvalidateSubscriptionPlanCache(plan.Id)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			info := &relaycommon.RelayInfo{RequestId: "group-request", UserId: user.Id, TokenId: token.Id, TokenKey: token.Key, OriginModelName: tc.model, UsingGroup: tc.group, ForcePreConsume: true, PriceData: hosttypes.PriceData{PreConsumeQuotaBeforeGroup: common.GetPointer(100.0)}, ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeAnthropic}}
			require.Nil(t, service.PreConsumeBilling(c, 100, info))
			require.Equal(t, tc.source, info.BillingSource)
			require.NoError(t, info.Billing.Settle(40))
			require.NoError(t, db.First(sub, sub.Id).Error)
			require.NoError(t, db.First(&user, user.Id).Error)
			require.NoError(t, db.First(&token, token.Id).Error)
			if tc.source == service.BillingSourceSubscription {
				assert.EqualValues(t, 40, sub.AmountUsed)
				assert.Equal(t, 1000, user.Quota)
				previousGroup := info.UsingGroup
				info.UsingGroup = "claude混池"
				assert.Nil(t, service.ValidateSubscriptionBillingGroup(info), "another purchased group remains eligible")
				info.UsingGroup = "other"
				assert.NotNil(t, service.PreConsumeBilling(c, 100, info), "an existing session cannot bypass group restrictions on retry")
				info.UsingGroup = previousGroup

				// An idempotent replay cannot borrow this reservation from another group.
				_, err := model.PreConsumeUserSubscriptionWithPricing(info.RequestId, user.Id, "other", 100, 100, false)
				assert.Error(t, err)
			} else {
				assert.Zero(t, sub.AmountUsed)
				assert.Equal(t, 960, user.Quota)
			}
			assert.Equal(t, 960, token.RemainQuota)
		})
	}
}

// Runs pricing -> subscription selection -> reservation -> retry pricing ->
// actual usage settlement -> log, against each externally selected dialect.
func TestSubscriptionFundingPriorityAndGroupRate(t *testing.T) {
	oldQuota := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = oldQuota })
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error { saved[key] = value; return nil }))
	t.Cleanup(func() { require.NoError(t, config.GlobalConfig.LoadFromDB(saved)) })
	type planSpec struct {
		allowed  string
		quota    int64
		priority int
	}
	special := planSpec{"1", 1000, 20}
	general := planSpec{"", 1000, 10}
	for _, mode := range []string{"ratio", "per_call", "tiered_token", "tiered_fixed"} {
		t.Run(mode, func(t *testing.T) {
			for _, tc := range []struct {
				name, model, group, preference                                                  string
				plans                                                                           []planSpec
				ratios                                                                          []float64
				changeRatioAfterReserve, reversePriority                                        bool
				frozenPlans                                                                     []int
				wallet                                                                          int
				selected                                                                        int // -1 = wallet; rejected cases must leave all accounts unchanged.
				rejected, tokenInsufficient, refund, retry, specialGroup, freeGroup, emptyToken bool
				realtime, task, image, imageReserveRejected                                     bool
				freezeAfterReserve, resumeBeforeReserve, taskRefund, taskExtra                  bool
			}{
				{name: "wallet first uses group rate instead of funded plan rate", model: "gpt-4o", preference: "wallet_first", plans: []planSpec{special}, ratios: []float64{2}, wallet: 1000, selected: -1},
				{name: "wallet first shortage falls back to plan rate", model: "gpt-4o", preference: "wallet_first", plans: []planSpec{special}, ratios: []float64{0.75}, wallet: 1, selected: 0},
				{name: "wallet first token shortage never falls back to subscription", model: "gpt-4o", preference: "wallet_first", plans: []planSpec{special}, wallet: 1000, selected: -1, rejected: true, tokenInsufficient: true, emptyToken: true},
				{name: "wallet first empty balance and mismatched plan reject", group: "other", model: "gpt-4o", preference: "wallet_first", plans: []planSpec{special}, selected: -1, rejected: true},
				{name: "wallet first failed request refunds wallet once", model: "gpt-4o", preference: "wallet_first", plans: []planSpec{special}, wallet: 1000, selected: -1, refund: true},
				{name: "saved user order changes selected subscription", model: "gpt-4o", plans: []planSpec{special, {"1", 1000, 10}}, ratios: []float64{2, 0.75}, reversePriority: true, selected: 1},
				{name: "discounted plan applies configured ratio before rounding", model: "gpt-4o", plans: []planSpec{special}, ratios: []float64{0.75}, selected: 0},
				{name: "plan surcharge ignores API group discount", model: "gpt-4o", plans: []planSpec{special}, ratios: []float64{2}, selected: 0, specialGroup: true},
				{name: "configured ratio shortage falls back to wallet", model: "gpt-4o", plans: []planSpec{{"1", 150, 20}}, ratios: []float64{2}, wallet: 1000, selected: -1},
				{name: "selection checks each plan at its own ratio", model: "gpt-4o", plans: []planSpec{{"1", 150, 20}, {"1", 100, 10}}, ratios: []float64{2, 0.75}, selected: 1},
				{name: "unrestricted plan ignores configured ratio", model: "gpt-4o", plans: []planSpec{general}, ratios: []float64{2}, selected: 0},
				{name: "failed configured ratio reservation refunds exactly once", model: "gpt-4o", plans: []planSpec{special}, ratios: []float64{2}, selected: 0, refund: true},
				{name: "configured ratio token shortage rolls back", model: "gpt-4o", plans: []planSpec{special}, ratios: []float64{2}, selected: 0, rejected: true, tokenInsufficient: true},
				{name: "plan update cannot change in-flight retry or replay ratio", model: "gpt-4o", plans: []planSpec{special}, ratios: []float64{0.75}, selected: 0, retry: true, changeRatioAfterReserve: true},
				{name: "realtime retains configured plan ratio", model: "gpt-4o", plans: []planSpec{special}, ratios: []float64{2}, selected: 0, realtime: true},
				{name: "task retains configured plan ratio", model: "gpt-4o", plans: []planSpec{special}, ratios: []float64{0.75}, selected: 0, task: true, changeRatioAfterReserve: true},
				{name: "images retain wallet group rate despite configured plan ratio", model: "gpt-4o", plans: []planSpec{special}, ratios: []float64{0.75}, wallet: 1000, selected: -1, image: true},
				{name: "GPT-only plan uses rate one", model: "gpt-4o", plans: []planSpec{special}, wallet: 1000, selected: 0},
				{name: "GPT prefix without dash", model: "gpt5-custom", plans: []planSpec{special}, wallet: 1000, selected: 0},
				{name: "GPT in another key group skips subscription", group: "other", model: "gpt-4o", plans: []planSpec{special}, wallet: 1000, selected: -1},
				{name: "unrestricted plan accepts GPT", model: "gpt-4o", plans: []planSpec{general}, wallet: 1000, selected: 0},
				{name: "unrestricted plan accepts Claude", model: "claude-sonnet-4-5", plans: []planSpec{general}, wallet: 1000, selected: 0},
				{name: "higher priority restricted plan wins", model: "gpt-4o", plans: []planSpec{general, special}, wallet: 1000, selected: 1},
				{name: "higher priority unrestricted plan wins", model: "gpt-4o", plans: []planSpec{special, {"", 1000, 30}}, wallet: 1000, selected: 1},
				{name: "skip mismatched higher priority plan", model: "gpt-4o", plans: []planSpec{{"14", 1000, 30}, general, special}, wallet: 1000, selected: 2},
				{name: "unit-rate shortage skips to unrestricted plan", model: "gpt-4o", plans: []planSpec{{"1", 50, 30}, general}, wallet: 1000, selected: 1},
				{name: "unit-rate shortage falls back to discounted wallet", model: "gpt-4o", plans: []planSpec{{"1", 50, 30}}, wallet: 36, selected: -1},
				{name: "no subscriptions sufficient wallet", model: "gpt-4o", wallet: 1000, selected: -1},
				{name: "no subscriptions insufficient wallet", model: "gpt-4o", wallet: 35, selected: -1, rejected: true},
				{name: "no subscriptions empty wallet", model: "gpt-4o", selected: -1, rejected: true},
				{name: "restricted plan works with insufficient wallet", model: "gpt-4o", plans: []planSpec{special}, wallet: 1, selected: 0},
				{name: "unrestricted plan works with empty wallet", model: "claude-sonnet-4-5", plans: []planSpec{general}, selected: 0},
				{name: "mismatched plan and insufficient wallet", group: "other", model: "claude-sonnet-4-5", plans: []planSpec{special}, wallet: 35, selected: -1, rejected: true},
				{name: "all plans and wallet insufficient", model: "gpt-4o", plans: []planSpec{{"1", 50, 30}, {"", 20, 10}}, wallet: 35, selected: -1, rejected: true},
				{name: "token shortage rolls back unit-rate subscription", model: "gpt-4o", plans: []planSpec{special}, wallet: 1000, selected: 0, rejected: true, tokenInsufficient: true},
				{name: "failed request refunds unit-rate subscription once", model: "gpt-4o", plans: []planSpec{special}, wallet: 1000, selected: 0, refund: true},
				{name: "retry preserves unit rate", model: "gpt-4o", plans: []planSpec{special}, wallet: 1000, selected: 0, retry: true},
				{name: "user-specific group discount is ignored for restricted plan", model: "gpt-4o", plans: []planSpec{special}, wallet: 1000, selected: 0, specialGroup: true},
				{name: "zero group ratio cannot make restricted plan free", model: "gpt-4o", plans: []planSpec{special}, selected: 0, freeGroup: true},
				{name: "unrestricted plan retains free group even with empty API token", model: "gpt-4o", plans: []planSpec{general}, selected: 0, freeGroup: true, emptyToken: true},
				{name: "free wallet without subscription needs no billing session", model: "gpt-4o", selected: -1, freeGroup: true, emptyToken: true},
				{name: "mismatched plan falls back to free wallet", group: "other", model: "claude-sonnet-4-5", plans: []planSpec{special}, selected: -1, freeGroup: true, emptyToken: true},
				{name: "realtime restricted plan with empty wallet", model: "gpt-4o", plans: []planSpec{special}, selected: 0, realtime: true},
				{name: "realtime unrestricted plan with empty wallet", model: "gpt-4o", plans: []planSpec{general}, selected: 0, realtime: true},
				{name: "realtime wallet retains group rate", model: "gpt-4o", wallet: 1000, selected: -1, realtime: true},
				{name: "task restricted plan retains frozen rate", model: "gpt-4o", plans: []planSpec{special}, selected: 0, task: true},
				{name: "task unrestricted plan retains group rate", model: "gpt-4o", plans: []planSpec{general}, selected: 0, task: true},
				{name: "frozen restricted plan falls back to wallet at group rate", model: "gpt-4o", plans: []planSpec{special}, frozenPlans: []int{0}, wallet: 1000, selected: -1},
				{name: "frozen unrestricted plan falls back to wallet", model: "gpt-4o", plans: []planSpec{general}, frozenPlans: []int{0}, wallet: 1000, selected: -1},
				{name: "frozen unlimited plan cannot fund requests", model: "gpt-4o", plans: []planSpec{{"", 0, 30}}, frozenPlans: []int{0}, wallet: 1000, selected: -1},
				{name: "skip frozen higher priority restricted plan", model: "gpt-4o", plans: []planSpec{special, general}, frozenPlans: []int{0}, selected: 1},
				{name: "skip frozen higher priority unrestricted plan", model: "gpt-4o", plans: []planSpec{{"", 1000, 30}, special}, frozenPlans: []int{0}, selected: 1},
				{name: "all frozen and empty wallet reject without charging", model: "gpt-4o", plans: []planSpec{special, general}, frozenPlans: []int{0, 1}, selected: -1, rejected: true},
				{name: "all frozen and insufficient wallet reject without charging", model: "gpt-4o", plans: []planSpec{special, general}, frozenPlans: []int{0, 1}, wallet: 35, selected: -1, rejected: true},
				{name: "frozen funded quota cannot rescue exhausted active plan", model: "gpt-4o", plans: []planSpec{special, {"", 20, 10}}, frozenPlans: []int{0}, wallet: 1000, selected: -1},
				{name: "token shortage rolls back active plan without touching frozen plan", model: "gpt-4o", plans: []planSpec{{"", 1000, 30}, special}, frozenPlans: []int{0}, wallet: 1000, selected: 1, tokenInsufficient: true, rejected: true},
				{name: "empty token blocks wallet fallback with frozen plans", model: "gpt-4o", plans: []planSpec{special}, frozenPlans: []int{0}, wallet: 1000, selected: -1, tokenInsufficient: true, emptyToken: true, rejected: true},
				{name: "failed wallet request refunds once without touching frozen plan", model: "gpt-4o", plans: []planSpec{special}, frozenPlans: []int{0}, wallet: 1000, selected: -1, refund: true},
				{name: "resumed plan becomes eligible with previous usage retained", model: "gpt-4o", plans: []planSpec{special}, frozenPlans: []int{0}, selected: 0, resumeBeforeReserve: true},
				{name: "request reserved before freeze settles on original plan through retry", model: "gpt-4o", plans: []planSpec{special}, wallet: 1000, selected: 0, freezeAfterReserve: true, retry: true},
				{name: "request reserved before freeze refunds original plan once", model: "gpt-4o", plans: []planSpec{special}, wallet: 1000, selected: 0, freezeAfterReserve: true, refund: true},
				{name: "realtime new session skips frozen plan", model: "gpt-4o", plans: []planSpec{special}, frozenPlans: []int{0}, wallet: 1000, selected: -1, realtime: true},
				{name: "realtime in-flight session settles after freeze", model: "gpt-4o", plans: []planSpec{special}, selected: 0, freezeAfterReserve: true, realtime: true},
				{name: "task submission skips frozen plan", model: "gpt-4o", plans: []planSpec{special}, frozenPlans: []int{0}, wallet: 1000, selected: -1, task: true},
				{name: "in-flight task refunds excess reservation after freeze", model: "gpt-4o", plans: []planSpec{special}, selected: 0, freezeAfterReserve: true, task: true},
				{name: "in-flight task charges additional usage after freeze", model: "gpt-4o", plans: []planSpec{special}, selected: 0, freezeAfterReserve: true, task: true, taskExtra: true},
				{name: "failed in-flight task refunds once after freeze", model: "gpt-4o", plans: []planSpec{special}, selected: 0, freezeAfterReserve: true, task: true, taskRefund: true},
				{name: "image request skips frozen plan and reserves wallet quantity", model: "gpt-4o", plans: []planSpec{special}, frozenPlans: []int{0}, wallet: 1000, selected: -1, image: true},
				{name: "image request bypasses frozen and active plans", model: "gpt-4o", plans: []planSpec{special, general}, frozenPlans: []int{0}, wallet: 1000, selected: -1, image: true},
				{name: "in-flight images retain wallet funding after plan freeze and count increase", model: "gpt-4o", plans: []planSpec{special}, wallet: 1000, selected: -1, freezeAfterReserve: true, image: true},
				{name: "failed in-flight images refund wallet reservations after plan freeze", model: "gpt-4o", plans: []planSpec{special}, wallet: 1000, selected: -1, freezeAfterReserve: true, image: true, refund: true},
				{name: "image override cannot use frozen quota to cover wallet shortage", model: "gpt-4o", plans: []planSpec{special}, frozenPlans: []int{0}, wallet: 100, selected: -1, image: true, imageReserveRejected: true, refund: true},
			} {
				if tc.task && mode != "ratio" {
					continue // Legacy token recalculation is not used for fixed or expression-priced tasks.
				}
				if tc.image && mode != "per_call" && mode != "tiered_fixed" {
					continue // These cases exercise quantity-priced images.
				}
				t.Run(tc.name, func(t *testing.T) {
					db := subscriptionBillingDB(t, true)
					require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
						"billing_setting.billing_mode": "{}", "billing_setting.billing_expr": "{}",
						"group_ratio_setting.group_ratio":       `{"【新】GPT稳定号池":0.36,"other":0.36,"retry-test":0.12}`,
						"group_ratio_setting.group_group_ratio": "{}",
						"quota_setting.pre_consume_multiplier":  "1", "quota_setting.enable_free_model_pre_consume": "false",
					}))
					if tc.specialGroup {
						require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{"group_ratio_setting.group_ratio": `{"【新】GPT稳定号池":0.7}`, "group_ratio_setting.group_group_ratio": `{"subscription-user":{"【新】GPT稳定号池":0.36}}`}))
					}
					if tc.freeGroup {
						require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{"group_ratio_setting.group_ratio": `{"【新】GPT稳定号池":0,"other":0}`}))
					}
					// Override each model explicitly so published model prices never affect the fixture.
					priceSettings := map[string]string{"ModelPrice": "{}", "ModelRatio": fmt.Sprintf(`{%q:1}`, tc.model), "CompletionRatio": fmt.Sprintf(`{%q:1}`, tc.model)}
					switch mode {
					case "per_call":
						priceSettings["ModelPrice"] = fmt.Sprintf(`{%q:0.0002}`, tc.model)
					case "tiered_token", "tiered_fixed":
						expr := `tier("base", p * 2)`
						if mode == "tiered_fixed" {
							expr = `tier("request", fixed(0.0002))`
							if tc.image {
								expr += " * image_count"
							}
						}
						modes, err := common.Marshal(map[string]string{tc.model: "tiered_expr"})
						require.NoError(t, err)
						exprs, err := common.Marshal(map[string]string{tc.model: expr})
						require.NoError(t, err)
						priceSettings["billing_setting.billing_mode"], priceSettings["billing_setting.billing_expr"] = string(modes), string(exprs)
					}
					// Ratio maps are legacy global options rather than the config registry.
					oldPrice, oldRatio, oldCompletion := ratio_setting.ModelPrice2JSONString(), ratio_setting.ModelRatio2JSONString(), ratio_setting.CompletionRatio2JSONString()
					t.Cleanup(func() {
						require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(oldPrice))
						require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(oldRatio))
						require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(oldCompletion))
					})
					require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(priceSettings["ModelPrice"]))
					require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(priceSettings["ModelRatio"]))
					require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(priceSettings["CompletionRatio"]))
					delete(priceSettings, "ModelPrice")
					delete(priceSettings, "ModelRatio")
					delete(priceSettings, "CompletionRatio")
					require.NoError(t, config.GlobalConfig.LoadFromDB(priceSettings))
					user := model.User{Username: "subscription-rate", Quota: tc.wallet, Status: common.UserStatusEnabled, Group: "subscription-user"}
					require.NoError(t, db.Create(&user).Error)
					t.Cleanup(func() {
						require.NoError(t, db.Where("user_id = ?", user.Id).Delete(&model.Log{}).Error)
						require.NoError(t, db.Where("user_id = ?", user.Id).Delete(&model.SubscriptionPreConsumeRecord{}).Error)
						require.NoError(t, db.Where("user_id = ?", user.Id).Delete(&model.UserSubscription{}).Error)
						require.NoError(t, db.Unscoped().Where("user_id = ?", user.Id).Delete(&model.Token{}).Error)
						require.NoError(t, db.Unscoped().Delete(&user).Error)
					})
					tokenQuota := 1000
					if tc.tokenInsufficient {
						tokenQuota = 50
					}
					if tc.emptyToken {
						tokenQuota = 0
					}
					token := model.Token{UserId: user.Id, Key: "subscription-rate-token", RemainQuota: tokenQuota, Status: common.TokenStatusEnabled}
					require.NoError(t, db.Create(&token).Error)
					channel := model.Channel{Type: constant.ChannelTypeOpenAI, Name: "subscription-rate"}
					require.NoError(t, db.Create(&channel).Error)
					t.Cleanup(func() { require.NoError(t, db.Delete(&channel).Error) })
					var subs []model.UserSubscription
					for i, spec := range tc.plans {
						plan := model.SubscriptionPlan{Title: "rate plan", AllowedChannelTypes: spec.allowed, QuotaResetPeriod: model.SubscriptionResetNever}
						if spec.allowed == "14" {
							plan.AllowedGroups = []string{"other"}
						}
						if i < len(tc.ratios) {
							plan.BillingRatio = &tc.ratios[i]
						}
						require.NoError(t, db.Create(&plan).Error)
						model.InvalidateSubscriptionPlanCache(plan.Id)
						t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id); require.NoError(t, db.Delete(&plan).Error) })
						now := model.GetDBTimestamp()
						sub := model.UserSubscription{UserId: user.Id, PlanId: plan.Id, Status: "active", StartTime: now - 60, EndTime: now + 3600, AmountTotal: spec.quota, UserPriority: spec.priority}
						if slices.Contains(tc.frozenPlans, i) {
							sub.Status, sub.FrozenAt, sub.AmountUsed = "frozen", now-60, 17
						}
						require.NoError(t, db.Create(&sub).Error)
						subs = append(subs, sub)
					}
					if tc.reversePriority {
						recorder := httptest.NewRecorder()
						priorityContext, _ := gin.CreateTestContext(recorder)
						priorityContext.Set("id", user.Id)
						body, err := common.Marshal(SubscriptionPriorityRequest{Items: []model.SubscriptionPriorityItem{{Id: subs[0].Id, Priority: 1}, {Id: subs[1].Id, Priority: 2}}})
						require.NoError(t, err)
						priorityContext.Request = httptest.NewRequest(http.MethodPut, "/api/subscription/self/priority", bytes.NewReader(body))
						priorityContext.Request.Header.Set("Content-Type", "application/json")
						UpdateSubscriptionPriority(priorityContext)
						require.Contains(t, recorder.Body.String(), `"success":true`)
					}
					if tc.resumeBeforeReserve {
						_, err := model.SetUserSubscriptionFrozen(user.Id, subs[tc.selected].Id, false)
						require.NoError(t, err)
					}
					c, _ := gin.CreateTestContext(httptest.NewRecorder())
					c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
					info := &relaycommon.RelayInfo{RequestId: fmt.Sprintf("subscription-rate-%d", user.Id), UserId: user.Id, TokenId: token.Id, TokenKey: token.Key, OriginModelName: tc.model, UsingGroup: model.DefaultSubscriptionGroup, UserGroup: "subscription-user", ForcePreConsume: true, UserSetting: dto.UserSetting{QuotaWarningThreshold: -1, BillingPreference: tc.preference}, StartTime: time.Now(), ChannelMeta: &relaycommon.ChannelMeta{ChannelId: channel.Id, ChannelType: constant.ChannelTypeOpenAI}}
					if tc.group != "" {
						info.UsingGroup = tc.group
					}
					info.BillingRequestInput = &billingexpr.RequestInput{}
					if tc.image {
						info.ImageRequestCount = 1
						info.BillingRequestInput.ImageCount = common.GetPointer(1)
						c.Request.URL.Path = "/v1/images/generations"
					}
					price, err := helper.ModelPriceHelper(c, info, 101, &kittypes.TokenCountMeta{})
					require.NoError(t, err)
					apiErr := service.PreConsumeBilling(c, price.QuotaToPreConsume, info)
					wantedRate := 0.36
					if tc.freeGroup {
						wantedRate = 0
					}
					if tc.selected >= 0 && tc.plans[tc.selected].allowed != "" {
						wantedRate = 1
						if tc.selected < len(tc.ratios) {
							wantedRate = tc.ratios[tc.selected]
						}
					}
					baseEstimate, baseActual := 101, 81
					if tc.realtime {
						baseActual = 181
					}
					if tc.taskExtra {
						baseActual = 181
					}
					if mode == "per_call" || mode == "tiered_fixed" {
						baseEstimate, baseActual = 100, 100
					}
					if tc.image {
						baseActual = 200 // Two delivered images, three reserved before submission.
					}
					expectedCharge := common.QuotaRound(float64(baseActual) * wantedRate)
					if tc.task {
						expectedCharge = common.QuotaFromFloat(float64(baseActual) * wantedRate)
					}
					expectedReserve := common.QuotaFromFloat(float64(baseEstimate) * wantedRate)
					if strings.HasPrefix(mode, "tiered_") {
						expectedReserve = common.QuotaRound(float64(baseEstimate) * wantedRate)
					}
					if tc.rejected {
						require.NotNil(t, apiErr)
						if tc.tokenInsufficient {
							assert.Equal(t, kittypes.ErrorCodePreConsumeTokenQuotaFailed, apiErr.GetErrorCode())
						} else {
							assert.Equal(t, kittypes.ErrorCodeInsufficientUserQuota, apiErr.GetErrorCode())
						}
						expectedCharge = 0
						require.Nil(t, info.Billing)
					} else {
						require.Nil(t, apiErr)
						if tc.freezeAfterReserve {
							// The holiday transition itself is exercised by the model
							// tests. Here switch state at the real billing boundary.
							require.NoError(t, db.Model(&model.UserSubscription{}).Where("id = ?", subs[max(tc.selected, 0)].Id).
								Updates(map[string]any{"status": "frozen", "frozen_at": common.GetTimestamp()}).Error)
						}
						if wantedRate == 0 && tc.selected < 0 {
							require.Nil(t, info.Billing)
						} else {
							require.NotNil(t, info.Billing)
						}
						assert.Equal(t, expectedReserve, info.FinalPreConsumedQuota)
						assert.Equal(t, wantedRate, info.PriceData.GroupRatioInfo.GroupRatio)
						if tc.selected >= 0 {
							assert.Equal(t, subs[tc.selected].Id, info.SubscriptionId)
						} else if info.Billing != nil {
							assert.Equal(t, service.BillingSourceWallet, info.BillingSource)
						}
						if tc.changeRatioAfterReserve {
							planID := subs[tc.selected].PlanId
							require.NoError(t, db.Model(&model.SubscriptionPlan{}).Where("id = ?", planID).Update("billing_ratio", 3).Error)
							model.InvalidateSubscriptionPlanCache(planID)
							replayed, err := model.PreConsumeUserSubscriptionWithGroupQuota(info.RequestId, user.Id, info.UsingGroup, 36, 101)
							require.NoError(t, err)
							assert.Equal(t, wantedRate, replayed.BillingRatio)
							assert.EqualValues(t, expectedReserve, replayed.PreConsumed)
						}
						if tc.retry {
							c.Set("auto_group", "retry-test")
							info.PriceData.GroupRatioInfo = helper.HandleGroupRatio(c, info)
							require.Nil(t, service.PrepareTieredBillingForSelectedGroup(c, info))
							assert.Equal(t, wantedRate, info.PriceData.GroupRatioInfo.GroupRatio)
							assert.Equal(t, expectedReserve, info.FinalPreConsumedQuota)
						}
						if tc.image {
							reserveErr := service.PrepareImageBillingForRequest(c, info, 3)
							if tc.imageReserveRejected {
								require.NotNil(t, reserveErr)
								assert.Equal(t, kittypes.ErrorCodeInsufficientUserQuota, reserveErr.GetErrorCode())
								assert.Equal(t, expectedReserve, info.Billing.GetPreConsumedQuota())
							} else {
								require.Nil(t, reserveErr)
								assert.Equal(t, expectedReserve*3, info.Billing.GetPreConsumedQuota())
								info.UpdateImageCount(2)
							}
						}
						if tc.refund {
							info.Billing.Refund(c)
							info.Billing.Refund(c)
							require.Eventually(t, func() bool {
								var persisted model.Token
								return db.First(&persisted, token.Id).Error == nil && persisted.RemainQuota == tokenQuota
							}, time.Second, 10*time.Millisecond)
							expectedCharge = 0
						} else if tc.task {
							require.NoError(t, db.AutoMigrate(&model.Task{}))
							info.TaskRelayInfo = &relaycommon.TaskRelayInfo{Action: "generate"}
							// RelayTask records the submission's final quota before logging it.
							info.PriceData.Quota = expectedReserve
							require.NoError(t, service.SettleBilling(c, info, expectedReserve))
							task := model.Task{TaskID: info.RequestId, UserId: user.Id, ChannelId: channel.Id, Quota: expectedReserve, Group: info.UsingGroup,
								PrivateData: model.TaskPrivateData{BillingSource: info.BillingSource, SubscriptionId: info.SubscriptionId, TokenId: token.Id,
									BillingContext: &model.TaskBillingContext{SubscriptionUsesPlanRatio: common.GetPointer(info.SubscriptionUsesPlanRatio), GroupRatio: wantedRate, ModelRatio: 1, OriginModelName: tc.model}}}
							require.NoError(t, db.Create(&task).Error)
							t.Cleanup(func() { require.NoError(t, db.Delete(&task).Error) })
							service.LogTaskConsumption(c, info, &task)
							if tc.taskRefund {
								require.True(t, service.RefundTaskQuota(c, &task, "upstream failed while subscription frozen"))
								require.True(t, service.RefundTaskQuota(c, &task, "duplicate failure notification"))
								expectedCharge = 0
							} else {
								require.True(t, service.RecalculateTaskQuotaByTokens(c, &task, baseActual))
								service.RecalculateTaskQuotaByTokens(c, &task, baseActual)
							}
							require.NoError(t, db.First(&task, task.ID).Error)
							assert.Equal(t, expectedCharge, task.Quota)
							require.NotNil(t, task.PrivateData.BillingContext.SubscriptionUsesPlanRatio)
							assert.Equal(t, info.SubscriptionUsesPlanRatio, *task.PrivateData.BillingContext.SubscriptionUsesPlanRatio)
							var log model.Log
							logQuery := db.Where("user_id = ?", user.Id)
							if tc.taskRefund {
								logQuery = logQuery.Where("type = ?", model.LogTypeRefund)
							}
							require.NoError(t, logQuery.Order("id desc").First(&log).Error)
							logQuota := expectedCharge - expectedReserve
							if logQuota < 0 {
								logQuota = -logQuota
							}
							assert.Equal(t, logQuota, log.Quota)
							var logCount int64
							require.NoError(t, db.Model(&model.Log{}).Where("user_id = ?", user.Id).Count(&logCount).Error)
							assert.EqualValues(t, 2, logCount, "submission and one adjustment log, including after duplicate callbacks")
							var other map[string]any
							require.NoError(t, common.UnmarshalJsonStr(log.Other, &other))
							assert.Equal(t, info.BillingSource, other["billing_source"])
							assert.Equal(t, wantedRate, other["billing_group_ratio"])
							if info.SubscriptionUsesPlanRatio {
								assert.Equal(t, "subscription_plan", other["billing_ratio_source"])
							} else {
								assert.Equal(t, "api_group", other["billing_ratio_source"])
							}
						} else {
							if tc.realtime {
								usage := &dto.RealtimeUsage{}
								for _, total := range []int{60, 181} {
									usage.TotalTokens, usage.InputTokens, usage.InputTokenDetails.TextTokens = total, total, total
									_, err := service.PreWssConsumeQuota(c, info, usage)
									require.NoError(t, err)
								}
								service.PostWssConsumeQuota(c, info, tc.model, usage, nil)
							} else {
								service.PostTextConsumeQuota(c, info, &dto.Usage{PromptTokens: 81, TotalTokens: 81}, nil)
							}
							if tc.freezeAfterReserve {
								require.NoError(t, info.Billing.Settle(expectedCharge))
								info.Billing.Refund(c)
							}
							var log model.Log
							require.NoError(t, db.Where("user_id = ?", user.Id).First(&log).Error)
							assert.Equal(t, expectedCharge, log.Quota)
							var other map[string]any
							require.NoError(t, common.UnmarshalJsonStr(log.Other, &other))
							assert.Equal(t, wantedRate, other["group_ratio"])
							if info.Billing == nil {
								assert.NotContains(t, other, "billing_source")
							} else {
								assert.Equal(t, info.BillingSource, other["billing_source"])
								assert.Equal(t, wantedRate, other["billing_group_ratio"])
								if info.SubscriptionUsesPlanRatio {
									assert.Equal(t, "subscription_plan", other["billing_ratio_source"])
								} else {
									assert.Equal(t, "api_group", other["billing_ratio_source"])
								}
							}
						}
					}
					require.NoError(t, db.First(&user, user.Id).Error)
					require.NoError(t, db.First(&token, token.Id).Error)
					walletCharge := 0
					if tc.selected < 0 {
						walletCharge = expectedCharge
					}
					assert.Equal(t, tc.wallet-walletCharge, user.Quota)
					assert.Equal(t, tokenQuota-expectedCharge, token.RemainQuota)
					if tc.task {
						assert.Equal(t, expectedCharge, user.UsedQuota)
						assert.Equal(t, 1, user.RequestCount, "task completion/refund must not create additional requests")
						require.NoError(t, db.First(&channel, channel.Id).Error)
						assert.EqualValues(t, expectedCharge, channel.UsedQuota)
					}
					for i, sub := range subs {
						require.NoError(t, db.First(&sub, sub.Id).Error)
						used := int(subs[i].AmountUsed)
						if i == tc.selected {
							used += expectedCharge
						}
						assert.EqualValues(t, used, sub.AmountUsed)
						if slices.Contains(tc.frozenPlans, i) && !tc.resumeBeforeReserve || tc.freezeAfterReserve && i == max(tc.selected, 0) {
							assert.Equal(t, "frozen", sub.Status)
						}
					}
				})
			}
		})
	}
}

func TestSetSubscriptionFrozenValidatesRequestAndOwnership(t *testing.T) {
	db := subscriptionBillingDB(t)
	require.NoError(t, db.Create(&model.User{Id: 41, Username: "freeze-api-user", Group: "default", AffCode: "freeze-api"}).Error)
	require.NoError(t, db.Create(&model.User{Id: 42, Username: "freeze-foreign-user", Group: "default", AffCode: "freeze-foreign"}).Error)
	now := model.GetDBTimestamp()
	sub := model.UserSubscription{UserId: 41, PlanId: 1, Status: "frozen", FrozenAt: now - 3600, EndTime: now + 86400, AmountTotal: 1000, AmountUsed: 250}
	require.NoError(t, db.Create(&sub).Error)
	for _, tc := range []struct {
		name, id, body string
		userId         int
		success        bool
	}{
		{"missing desired state", fmt.Sprint(sub.Id), `{}`, 41, false},
		{"null desired state", fmt.Sprint(sub.Id), `{"frozen":null}`, 41, false},
		{"wrong desired state type", fmt.Sprint(sub.Id), `{"frozen":"false"}`, 41, false},
		{"malformed JSON", fmt.Sprint(sub.Id), `{"frozen":`, 41, false},
		{"zero id", "0", `{"frozen":false}`, 41, false},
		{"non-numeric id", "invalid", `{"frozen":false}`, 41, false},
		{"invalid id", "-1", `{"frozen":false}`, 41, false},
		{"missing authenticated user", fmt.Sprint(sub.Id), `{"frozen":false,"user_id":41}`, 0, false},
		{"foreign subscription", fmt.Sprint(sub.Id), `{"frozen":false,"user_id":41}`, 42, false},
		{"resume with untrusted client date", fmt.Sprint(sub.Id), `{"frozen":false,"now":9999999999,"date":"2026-10-01"}`, 41, true},
		{"repeated resume", fmt.Sprint(sub.Id), `{"frozen":false}`, 41, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Set("id", tc.userId)
			c.Params = gin.Params{{Key: "id", Value: tc.id}}
			c.Request = httptest.NewRequest(http.MethodPut, "/api/subscription/self/1/freeze", strings.NewReader(tc.body))
			c.Request.Header.Set("Content-Type", "application/json")
			SetSubscriptionFrozen(c)
			var response struct {
				Success bool `json:"success"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			assert.Equal(t, tc.success, response.Success)
			var saved model.UserSubscription
			require.NoError(t, db.First(&saved, sub.Id).Error)
			if !tc.success {
				assert.Equal(t, "frozen", saved.Status)
				assert.Equal(t, sub.EndTime, saved.EndTime)
			} else {
				assert.Equal(t, "active", saved.Status)
				assert.InDelta(t, sub.EndTime+3600, saved.EndTime, 2)
				assert.EqualValues(t, 250, saved.AmountUsed)
			}
		})
	}
}

func TestSubscriptionBillingRatioValidationAndPersistence(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		valid     bool
		ratio     *float64
	}{
		{"unset", "null", true, nil},
		{"discount", "0.75", true, common.GetPointer(0.75)},
		{"surcharge", "2", true, common.GetPointer(2.0)},
		{"zero", "0", false, nil},
		{"negative", "-1", false, nil},
		{"overflow", "1e999", false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := subscriptionBillingDB(t)
			confirmPaymentComplianceForTest(t)
			plan := model.SubscriptionPlan{Title: "ratio validation", PriceAmount: 10, PriceCNY: 70, BillingRatio: common.GetPointer(1.5)}
			require.NoError(t, db.Create(&plan).Error)
			t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
			for _, method := range []string{http.MethodPost, http.MethodPut} {
				body := fmt.Sprintf(`{"plan":{"title":"ratio validation","price_amount":10,"price_cny":70,"allowed_channel_types":"1","billing_ratio":%s}}`, tc.raw)
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest(method, "/api/subscription/admin/plans", strings.NewReader(body))
				c.Request.Header.Set("Content-Type", "application/json")
				if method == http.MethodPut {
					c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(plan.Id)}}
					AdminUpdateSubscriptionPlan(c)
				} else {
					AdminCreateSubscriptionPlan(c)
				}
				var response struct {
					Success bool                   `json:"success"`
					Data    model.SubscriptionPlan `json:"data"`
				}
				require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
				require.Equal(t, tc.valid, response.Success, recorder.Body.String())
				var persisted model.SubscriptionPlan
				id := plan.Id
				if tc.valid && method == http.MethodPost {
					id = response.Data.Id
				}
				require.NoError(t, db.First(&persisted, id).Error)
				want := plan.BillingRatio
				if tc.valid {
					want = tc.ratio
				}
				assert.Equal(t, want, persisted.BillingRatio)
			}
		})
	}
}

func TestSubscriptionBillingRatioRejectsUnsafeCharges(t *testing.T) {
	db := subscriptionBillingDB(t)
	plan := model.SubscriptionPlan{Title: "invalid rate", AllowedChannelTypes: "1", BillingRatio: common.GetPointer(math.MaxFloat64)}
	require.NoError(t, db.Create(&plan).Error)
	t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
	sub := model.UserSubscription{UserId: 987, PlanId: plan.Id, Status: "active", EndTime: model.GetDBTimestamp() + 3600}
	require.NoError(t, db.Create(&sub).Error)
	_, err := model.PreConsumeUserSubscriptionWithPricing("ratio-overflow", sub.UserId, model.DefaultSubscriptionGroup, 36, 100, false)
	require.Error(t, err)
	require.NoError(t, db.First(&sub, sub.Id).Error)
	assert.Zero(t, sub.AmountUsed)
	var count int64
	require.NoError(t, db.Model(&model.SubscriptionPreConsumeRecord{}).Count(&count).Error)
	assert.Zero(t, count)
	for _, invalid := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		plan.BillingRatio = &invalid
		_, err := plan.EffectiveBillingRatio()
		assert.Error(t, err)
	}
}

// Schema copied from v1.0.0-rc.43 for the upgrade regression.
type releasedRatioSubscriptionPlan struct {
	Id int `json:"id"`

	Title    string `json:"title" gorm:"type:varchar(128);not null"`
	Subtitle string `json:"subtitle" gorm:"type:varchar(255);default:''"`

	// Display money amount (follow existing code style: float64 for money)
	PriceAmount float64 `json:"price_amount" gorm:"type:decimal(10,6);not null;default:0"`
	Currency    string  `json:"currency" gorm:"type:varchar(8);not null;default:'USD'"`

	DurationUnit  string `json:"duration_unit" gorm:"type:varchar(16);not null;default:'month'"`
	DurationValue int    `json:"duration_value" gorm:"type:int;not null;default:1"`
	CustomSeconds int64  `json:"custom_seconds" gorm:"type:bigint;not null;default:0"`

	Enabled   bool `json:"enabled" gorm:"default:true"`
	SortOrder int  `json:"sort_order" gorm:"type:int;default:0"`

	AllowBalancePay *bool `json:"allow_balance_pay"`

	// Allow falling back to wallet balance after subscription quota is exhausted (empty = true)
	AllowWalletOverflow *bool `json:"allow_wallet_overflow"`

	StripePriceId         string `json:"stripe_price_id" gorm:"type:varchar(128);default:''"`
	CreemProductId        string `json:"creem_product_id" gorm:"type:varchar(128);default:''"`
	WaffoPancakeProductId string `json:"waffo_pancake_product_id" gorm:"type:varchar(128);default:''"`

	// Max purchases per user (0 = unlimited)
	MaxPurchasePerUser int `json:"max_purchase_per_user" gorm:"type:int;default:0"`

	// Upgrade user group after purchase (empty = no change)
	UpgradeGroup string `json:"upgrade_group" gorm:"type:varchar(64);default:''"`

	// Downgrade user group on expiry (empty = revert to the group held before purchase)
	DowngradeGroup string `json:"downgrade_group" gorm:"type:varchar(64);default:''"`

	// Total quota (amount in quota units, 0 = unlimited)
	TotalAmount int64 `json:"total_amount" gorm:"type:bigint;not null;default:0"`

	// Quota reset period for plan
	QuotaResetPeriod        string `json:"quota_reset_period" gorm:"type:varchar(16);default:'never'"`
	QuotaResetCustomSeconds int64  `json:"quota_reset_custom_seconds" gorm:"type:bigint;default:0"`

	CreatedAt int64 `json:"created_at" gorm:"bigint"`
	UpdatedAt int64 `json:"updated_at" gorm:"bigint"`
}

func (releasedRatioSubscriptionPlan) TableName() string { return "subscription_plans" }

// Schema copied from v1.0.0-rc.43 for the upgrade regression.
type releasedRatioSubscriptionPreConsumeRecord struct {
	Id                 int    `json:"id"`
	RequestId          string `json:"request_id" gorm:"type:varchar(64);uniqueIndex"`
	UserId             int    `json:"user_id" gorm:"index"`
	UserSubscriptionId int    `json:"user_subscription_id" gorm:"index"`
	PreConsumed        int64  `json:"pre_consumed" gorm:"type:bigint;not null;default:0"`
	Status             string `json:"status" gorm:"type:varchar(32);index"` // consumed/refunded
	CreatedAt          int64  `json:"created_at" gorm:"bigint"`
	UpdatedAt          int64  `json:"updated_at" gorm:"bigint;index"`
}

func (releasedRatioSubscriptionPreConsumeRecord) TableName() string {
	return "subscription_pre_consume_records"
}

func TestSubscriptionBillingRatioMigration(t *testing.T) {
	for _, upgrade := range []bool{false, true} {
		t.Run(fmt.Sprintf("upgrade=%t", upgrade), func(t *testing.T) {
			db := subscriptionBillingDB(t, true)
			if upgrade {
				require.NoError(t, db.Migrator().DropTable(&model.SubscriptionPreConsumeRecord{}, &model.SubscriptionPlan{}))
				require.NoError(t, db.AutoMigrate(&releasedRatioSubscriptionPlan{}, &releasedRatioSubscriptionPreConsumeRecord{}))
			}
			// These rows are written by the released schema in upgrade mode.
			plan := releasedRatioSubscriptionPlan{Title: "existing paid plan", PriceAmount: 9.75, DurationUnit: "day", DurationValue: 30, TotalAmount: 500000, Enabled: true}
			record := releasedRatioSubscriptionPreConsumeRecord{RequestId: "existing-reservation", UserId: 12, UserSubscriptionId: 34, PreConsumed: 123, Status: "consumed"}
			require.NoError(t, db.Create(&plan).Error)
			require.NoError(t, db.Create(&record).Error)
			t.Cleanup(func() {
				require.NoError(t, db.Delete(&record).Error)
				require.NoError(t, db.Delete(&plan).Error)
			})
			for range 2 {
				require.NoError(t, db.AutoMigrate(&model.SubscriptionPlan{}, &model.SubscriptionPreConsumeRecord{}))
				var persisted model.SubscriptionPlan
				require.NoError(t, db.First(&persisted, plan.Id).Error)
				assert.Nil(t, persisted.BillingRatio)
				assert.Equal(t, []string{model.DefaultSubscriptionGroup}, persisted.EffectiveAllowedGroups())
				ratio, err := persisted.EffectiveBillingRatio()
				require.NoError(t, err)
				assert.Equal(t, 1.0, ratio)
				assert.Equal(t, plan.Title, persisted.Title)
				assert.Equal(t, plan.PriceAmount, persisted.PriceAmount)
				assert.Equal(t, plan.TotalAmount, persisted.TotalAmount)
				assert.True(t, persisted.Enabled)
				assert.Equal(t, plan.DurationValue, persisted.DurationValue)
				var reservation model.SubscriptionPreConsumeRecord
				require.NoError(t, db.First(&reservation, record.Id).Error)
				assert.Nil(t, reservation.BillingRatio)
				assert.Equal(t, record.PreConsumed, reservation.PreConsumed)
				assert.Equal(t, record.Status, reservation.Status)
				for _, field := range []string{"UserId", "UserSubscriptionId", "Status", "UpdatedAt"} {
					assert.True(t, db.Migrator().HasIndex(&model.SubscriptionPreConsumeRecord{}, field))
				}
				duplicate := model.SubscriptionPreConsumeRecord{RequestId: record.RequestId}
				assert.Error(t, db.Create(&duplicate).Error, "request id must remain unique")
			}
			var version string
			query := "SELECT version()"
			if db.Dialector.Name() == "sqlite" {
				query = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(query).Scan(&version).Error)
			t.Logf("database=%s version=%s", db.Dialector.Name(), version)
		})
	}
}

func TestNativeEpaySubscriptionChargesExistingCNYPrice(t *testing.T) {
	for _, tc := range []struct {
		name        string
		cny, legacy float64
		quantity    int
		want        string
	}{
		{"local CNY price", 300, 1155, 0, "300.00"},
		{"multiple copies", 19.99, 7.5, 3, "59.97"},
		{"legacy price fallback", 0, 20, 0, "20.00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := subscriptionBillingDB(t)
			require.NoError(t, db.AutoMigrate(&model.SubscriptionOrder{}, &model.TopUp{}))
			confirmPaymentComplianceForTest(t)
			oldAddress, oldID, oldKey := operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey
			oldMethods := operation_setting.PayMethods
			oldCallback := operation_setting.CustomCallbackAddress
			operation_setting.PayAddress = "https://pay.example/"
			operation_setting.EpayId = "test-merchant"
			operation_setting.EpayKey = "test-secret"
			operation_setting.PayMethods = []map[string]string{{"type": "alipay", "name": "Alipay"}}
			operation_setting.CustomCallbackAddress = "https://gateway.example"
			t.Cleanup(func() {
				operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey = oldAddress, oldID, oldKey
				operation_setting.PayMethods = oldMethods
				operation_setting.CustomCallbackAddress = oldCallback
			})
			plan := model.SubscriptionPlan{Title: "native epay", PriceAmount: tc.legacy, PriceCNY: tc.cny, Currency: "USD", Enabled: true, DurationUnit: model.SubscriptionDurationMonth, DurationValue: 1, TotalAmount: 1000}
			require.NoError(t, db.Create(&plan).Error)
			t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
			body, err := common.Marshal(SubscriptionPayRequest{PlanId: plan.Id, Quantity: tc.quantity, PaymentMethod: "alipay"})
			require.NoError(t, err)
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Set("id", 1)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/subscription/epay/pay", bytes.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			SubscriptionRequestEpay(c)
			require.Equal(t, http.StatusOK, recorder.Code)
			var response struct {
				Message string            `json:"message"`
				URL     string            `json:"url"`
				Data    map[string]string `json:"data"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			require.Equal(t, "success", response.Message, recorder.Body.String())
			assert.Equal(t, "https://pay.example/submit.php", response.URL)
			assert.Equal(t, tc.want, response.Data["money"])
			assert.Equal(t, "https://gateway.example/api/subscription/epay/notify", response.Data["notify_url"])
			var order model.SubscriptionOrder
			require.NoError(t, db.Where("trade_no = ?", response.Data["out_trade_no"]).First(&order).Error)
			assert.Equal(t, max(tc.quantity, 1), order.Quantity)
			assert.Equal(t, tc.want, fmt.Sprintf("%.2f", order.Money))
			assert.Equal(t, model.PaymentProviderEpay, order.PaymentProvider)
			assert.Equal(t, common.TopUpStatusPending, order.Status)
			verified, err := GetEpayClient().Verify(response.Data)
			require.NoError(t, err)
			assert.True(t, verified.VerifyStatus)
		})
	}
}

func TestNativeEpaySubscriptionReturnAndQuickFreeze(t *testing.T) {
	fixture, err := os.ReadFile("../model/testdata/holiday-cn/2027.json")
	require.NoError(t, err)
	year := time.Now().In(model.SubscriptionHolidayTimezone).Year()
	for _, y := range []int{year, year + 1} {
		data := strings.ReplaceAll(string(fixture), "2027", fmt.Sprint(y))
		require.NoError(t, model.LoadSubscriptionHolidayCalendar(y, []byte(data)))
	}
	db, user := nativeEpayFixture(t)
	plan := model.SubscriptionPlan{Title: "Monthly Pro", Enabled: true, PriceCNY: 19.99, PriceAmount: 10, FreezeCards: 2, DurationUnit: model.SubscriptionDurationMonth, DurationValue: 1, TotalAmount: 1000}
	require.NoError(t, db.Create(&plan).Error)
	t.Cleanup(func() {
		model.InvalidateSubscriptionPlanCache(plan.Id)
		require.NoError(t, db.Delete(&plan).Error)
	})
	var tradeNo string
	call := func(method, path, body string, id int, handler gin.HandlerFunc) *httptest.ResponseRecorder {
		t.Helper()
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Set("id", id)
		c.Params = gin.Params{{Key: "trade_no", Value: tradeNo}}
		c.Request = httptest.NewRequest(method, "/api/subscription/"+path, strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		handler(c)
		return recorder
	}
	buy := func(quantity string) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"plan_id":%d,"quantity":%s,"payment_method":"alipay","expected_price_cny":19.99}`, plan.Id, quantity)
		return call(http.MethodPost, "epay/pay", body, user.Id, SubscriptionRequestEpay)
	}
	for _, q := range []string{"0", "-1", "1.5", "101"} {
		require.Equal(t, http.StatusBadRequest, buy(q).Code, q)
	}
	require.NoError(t, db.Model(&plan).Update("max_purchase_per_user", 3).Error)
	model.InvalidateSubscriptionPlanCache(plan.Id)
	require.Equal(t, http.StatusBadRequest, buy("2").Code)
	require.NoError(t, db.Model(&plan).Update("max_purchase_per_user", 0).Error)
	model.InvalidateSubscriptionPlanCache(plan.Id)
	var count int64
	require.NoError(t, db.Model(&model.SubscriptionOrder{}).Where("user_id = ?", user.Id).Count(&count).Error)
	require.Zero(t, count)
	r := buy("3")
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())
	var order model.SubscriptionOrder
	require.NoError(t, db.Where("user_id = ? AND plan_id = ?", user.Id, plan.Id).First(&order).Error, r.Body.String())
	tradeNo = order.TradeNo
	get := func(id int) *httptest.ResponseRecorder {
		return call(http.MethodGet, "order/"+tradeNo+"/status", "", id, GetSubscriptionOrderStatus)
	}
	_, err = completeEpayPaidOrder(tradeNo, "alipay", "59.96", "", "")
	require.Error(t, err)
	assert.Contains(t, get(user.Id).Body.String(), `"paid":false`)
	params := epay.GenerateParams(map[string]string{"pid": operation_setting.EpayId, "out_trade_no": tradeNo, "trade_no": "provider-" + tradeNo, "type": "alipay", "trade_status": epay.StatusTradeSuccess, "money": "59.97"}, operation_setting.EpayKey)
	query := url.Values{}
	for k, v := range params {
		query.Set(k, v)
	}
	for range 2 {
		returned := call(http.MethodGet, "epay/return?"+query.Encode(), "", 0, SubscriptionEpayReturn)
		require.Equal(t, http.StatusFound, returned.Code)
		require.Equal(t, paymentReturnPath("/my-wallet?tab=subscription&subscription_order="+tradeNo), returned.Header().Get("Location"))
	}
	require.Equal(t, http.StatusForbidden, get(user.Id+1).Code)
	receipt := func() model.SubscriptionOrderReceipt {
		t.Helper()
		var res struct {
			Data model.SubscriptionOrderReceipt `json:"data"`
		}
		r := get(user.Id)
		require.NoError(t, common.Unmarshal(r.Body.Bytes(), &res))
		require.True(t, res.Data.Paid, r.Body.String())
		return res.Data
	}
	paid := receipt()
	require.Len(t, paid.SubscriptionIDs, 3)
	assert.Nil(t, paid.QuickFreeze, "first purchase should not interrupt checkout")
	assert.Equal(t, 3, paid.Quantity)
	assert.Equal(t, 6, paid.FreezeCardsGranted)
	assert.Equal(t, 6, paid.FreezeCards)
	body, err := common.Marshal(gin.H{"subscription_ids": paid.SubscriptionIDs[:2], "use_freeze_card": true})
	require.NoError(t, err)
	for range 2 {
		frozen := call(http.MethodPut, "order/"+tradeNo+"/freeze", string(body), user.Id, FreezeSubscriptionOrder)
		require.Contains(t, frozen.Body.String(), `"success":true`)
	}
	remaining := receipt()
	assert.Equal(t, paid.SubscriptionIDs[2:], remaining.SubscriptionIDs)
	if !paid.FreezePolicy.Allowed {
		assert.Equal(t, 4, remaining.FreezeCards)
	}
	// A repeat purchase can be paused while the last copy of the first order is in use.
	require.Equal(t, http.StatusOK, buy("2").Code)
	var repeat model.SubscriptionOrder
	require.NoError(t, db.Where("user_id = ? AND plan_id = ? AND id > ?", user.Id, plan.Id, order.Id).First(&repeat).Error)
	tradeNo = repeat.TradeNo
	_, err = completeEpayPaidOrder(tradeNo, "alipay", "39.98", "", "")
	require.NoError(t, err)
	repurchase := receipt()
	assert.Equal(t, &model.SubscriptionQuickFreeze{MaxQuantity: 2, UseFreezeCard: !repurchase.FreezePolicy.Allowed}, repurchase.QuickFreeze)
	assert.Len(t, repurchase.SubscriptionIDs, 2)
	assert.NotContains(t, repurchase.SubscriptionIDs, remaining.SubscriptionIDs[0])
}

func nativeEpayFixture(t *testing.T) (*gorm.DB, *model.User) {
	t.Helper()
	db := subscriptionBillingDB(t, true)
	require.NoError(t, db.AutoMigrate(&model.TopUp{}, &model.SubscriptionOrder{}, &model.SystemTask{}, &model.SystemTaskLock{}))
	confirmPaymentComplianceForTest(t)
	oldAddress, oldID, oldKey := operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey
	oldMethods, oldPrice, oldMin := operation_setting.PayMethods, operation_setting.Price, operation_setting.MinTopUp
	oldDiscount := operation_setting.GetPaymentSetting().AmountDiscount
	oldGroupRatios := common.TopupGroupRatio2JSONString()
	oldQuota := common.QuotaPerUnit
	oldUpgrade := setting.TopupUpgradeGroup
	oldDisplay := operation_setting.GetGeneralSetting().QuotaDisplayType
	operation_setting.PayAddress = "https://native-pay.example/"
	operation_setting.EpayId = "2043"
	operation_setting.EpayKey = "fixture-secret"
	operation_setting.Price = 1
	operation_setting.MinTopUp = 10
	operation_setting.PayMethods = []map[string]string{{"type": "alipay", "name": "Alipay"}}
	operation_setting.GetPaymentSetting().AmountDiscount = map[int]float64{50: 0.95, 100: 0.95, 200: 0.95, 500: 0.9}
	require.NoError(t, common.UpdateTopupGroupRatioByJSONString("{}"))
	common.QuotaPerUnit = 500000
	setting.TopupUpgradeGroup = "vip"
	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeUSD
	user := &model.User{Username: "native-parity-user", AffCode: "native-parity-aff", Group: "default", Quota: 7, Status: common.UserStatusEnabled}
	require.NoError(t, db.Create(user).Error)
	t.Cleanup(func() {
		require.NoError(t, db.Where("user_id = ?", user.Id).Delete(&model.UserSubscription{}).Error)
		require.NoError(t, db.Where("user_id = ?", user.Id).Delete(&model.SubscriptionOrder{}).Error)
		require.NoError(t, db.Where("user_id = ?", user.Id).Delete(&model.TopUp{}).Error)
		require.NoError(t, db.Where("user_id = ?", user.Id).Delete(&model.Log{}).Error)
		require.NoError(t, db.Unscoped().Delete(user).Error)
		operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey = oldAddress, oldID, oldKey
		operation_setting.PayMethods, operation_setting.Price, operation_setting.MinTopUp = oldMethods, oldPrice, oldMin
		operation_setting.GetPaymentSetting().AmountDiscount = oldDiscount
		require.NoError(t, common.UpdateTopupGroupRatioByJSONString(oldGroupRatios))
		common.QuotaPerUnit = oldQuota
		setting.TopupUpgradeGroup = oldUpgrade
		operation_setting.GetGeneralSetting().QuotaDisplayType = oldDisplay
	})
	return db, user
}

func TestNativeEpayRMBToUSDAndMigrationBenefits(t *testing.T) {
	db, user := nativeEpayFixture(t)
	// Switching to another gateway must stop new native checkouts while
	// continuing to settle already-created orders, including duplicate notices.
	operation_setting.PayMethods = nil
	require.False(t, isEpayTopUpEnabled())
	for _, tc := range []struct {
		amount int64
		money  float64
	}{
		{1, 1}, {10, 10}, {30, 30}, {50, 47.5}, {100, 95}, {200, 190}, {500, 450},
	} {
		t.Run(fmt.Sprint(tc.amount), func(t *testing.T) {
			before := model.User{}
			require.NoError(t, db.First(&before, user.Id).Error)
			for _, group := range []string{"default", "vip", "stable", "image"} {
				assert.Equal(t, tc.money, getPayMoney(tc.amount, group))
			}
			order := model.TopUp{UserId: user.Id, Amount: tc.amount, Money: tc.money, TradeNo: fmt.Sprintf("native-parity-%d", tc.amount), PaymentMethod: "alipay", PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusPending, CreateTime: common.GetTimestamp()}
			require.NoError(t, db.Create(&order).Error)
			params := epay.GenerateParams(map[string]string{"pid": "2043", "out_trade_no": order.TradeNo, "trade_no": "provider-" + order.TradeNo, "type": "alipay", "trade_status": "TRADE_SUCCESS", "money": fmt.Sprintf("%.2f", tc.money)}, operation_setting.EpayKey)
			for range 2 {
				form := url.Values{}
				for k, v := range params {
					form.Set(k, v)
				}
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest(http.MethodPost, "/api/user/epay/notify", strings.NewReader(form.Encode()))
				c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				EpayNotify(c)
				require.Equal(t, "success", recorder.Body.String())
			}
			var after model.User
			require.NoError(t, db.First(&after, user.Id).Error)
			assert.Equal(t, before.Quota+int(tc.amount)*500000, after.Quota)
			assert.Equal(t, "vip", after.Group)
			assert.Equal(t, before.AffQuota, after.AffQuota)
			require.NoError(t, db.First(&order, order.Id).Error)
			assert.Equal(t, common.TopUpStatusSuccess, order.Status)
		})
	}
	var count int64
	require.NoError(t, db.Model(&model.Log{}).Where("user_id = ? AND type = ?", user.Id, model.LogTypeTopup).Count(&count).Error)
	assert.EqualValues(t, 7, count)
}

func TestNativeEpayRejectsMismatchedCNYAmountBeforeGrantingCredit(t *testing.T) {
	db, user := nativeEpayFixture(t)
	order := model.TopUp{UserId: user.Id, Amount: 50, Money: 47.5, TradeNo: "native-invalid-cny", PaymentMethod: "alipay", PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusPending}
	require.NoError(t, db.Create(&order).Error)
	for _, money := range []string{"1", "50", "NaN", "-1", ""} {
		_, err := completeEpayPaidOrder(order.TradeNo, "alipay", money, "", "")
		require.Error(t, err)
	}
	var saved model.User
	require.NoError(t, db.First(&saved, user.Id).Error)
	assert.Equal(t, 7, saved.Quota)
	require.NoError(t, db.First(&order, order.Id).Error)
	assert.Equal(t, common.TopUpStatusPending, order.Status)
}

func TestNativeEpayReconciliationRecoversWalletAndSubscriptionWithoutCallbacks(t *testing.T) {
	db, user := nativeEpayFixture(t)
	wallet := model.TopUp{UserId: user.Id, Amount: 50, Money: 47.5, TradeNo: "native-reconcile-wallet", PaymentMethod: "alipay", PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusPending, CreateTime: common.GetTimestamp() - 600}
	unpaid := model.TopUp{UserId: user.Id, Amount: 10, Money: 10, TradeNo: "native-reconcile-unpaid", PaymentMethod: "alipay", PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusPending, CreateTime: common.GetTimestamp() - 60}
	require.NoError(t, db.Create(&wallet).Error)
	require.NoError(t, db.Create(&unpaid).Error)
	plan := model.SubscriptionPlan{Title: "native reconcile", PriceAmount: 1155, PriceCNY: 300, TotalAmount: 577500000, Enabled: true, DurationUnit: model.SubscriptionDurationMonth, DurationValue: 1, UpgradeGroup: "vip"}
	require.NoError(t, db.Create(&plan).Error)
	t.Cleanup(func() { require.NoError(t, db.Delete(&plan).Error); model.InvalidateSubscriptionPlanCache(plan.Id) })
	sub := model.SubscriptionOrder{UserId: user.Id, PlanId: plan.Id, TradeNo: "native-reconcile-sub", Money: 300, PaymentMethod: "alipay", PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusPending, CreateTime: common.GetTimestamp() - 600}
	require.NoError(t, db.Create(&sub).Error)
	fail := true
	hupijiaoTestClient(t, func(r *http.Request) (*http.Response, error) {
		if fail {
			return nil, fmt.Errorf("provider unavailable: %s", r.URL.String())
		}
		assert.Equal(t, "order", r.URL.Query().Get("act"))
		trade := r.URL.Query().Get("out_trade_no")
		status, money := "1", "47.50"
		var method any = "alipay"
		if trade == unpaid.TradeNo {
			status, money, method = "0", "10.00", false
		}
		if trade == sub.TradeNo {
			money = "300.00"
		}
		body, err := common.Marshal(map[string]any{"code": 1, "status": status, "pid": "2043", "out_trade_no": trade, "trade_no": "provider-" + trade, "type": method, "money": money})
		require.NoError(t, err)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}, nil
	})
	_, err := queryEpayOrder(context.Background(), wallet.TradeNo)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), operation_setting.EpayKey)
	result, err := runEpayReconciliation(context.Background(), epayReconcileResult{})
	require.Error(t, err)
	assert.Equal(t, 3, result.Failed)
	fail = false
	result, err = runEpayReconciliation(context.Background(), result)
	require.NoError(t, err)
	assert.Equal(t, 2, result.Settled)
	result, err = runEpayReconciliation(context.Background(), result)
	require.NoError(t, err)
	assert.Zero(t, result.Settled)
	var saved model.User
	require.NoError(t, db.First(&saved, user.Id).Error)
	assert.Equal(t, 25000007, saved.Quota)
	assert.Equal(t, "vip", saved.Group)
	var subs []model.UserSubscription
	require.NoError(t, db.Where("user_id = ?", user.Id).Find(&subs).Error)
	require.Len(t, subs, 1)
	assert.EqualValues(t, 577500000, subs[0].AmountTotal)
	require.NoError(t, db.First(&unpaid, unpaid.Id).Error)
	assert.Equal(t, common.TopUpStatusPending, unpaid.Status)
}

func TestNativeEpayQueryNormalizesGatewayStatesWithoutAcceptingMalformedPaidOrders(t *testing.T) {
	_, _ = nativeEpayFixture(t)
	var response map[string]any
	hupijiaoTestClient(t, func(r *http.Request) (*http.Response, error) {
		body, err := common.Marshal(response)
		require.NoError(t, err)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body))}, nil
	})
	for _, tc := range []struct {
		name    string
		fields  map[string]any
		status  int
		wantErr bool
	}{
		{name: "paid integer", status: 1},
		{name: "paid string", fields: map[string]any{"status": "1", "pid": "2043"}, status: 1},
		{name: "unpaid integer", fields: map[string]any{"status": 0}},
		{name: "unpaid string without selected channel", fields: map[string]any{"status": "0", "type": false}},
		{name: "unpaid null method", fields: map[string]any{"status": "0", "type": nil}},
		{name: "paid false method", fields: map[string]any{"type": false}, wantErr: true},
		{name: "paid missing method", fields: map[string]any{"type": nil}, wantErr: true},
		{name: "paid empty method", fields: map[string]any{"type": " "}, wantErr: true},
		{name: "boolean status", fields: map[string]any{"status": true}, wantErr: true},
		{name: "fractional status", fields: map[string]any{"status": 1.5}, wantErr: true},
		{name: "unknown status", fields: map[string]any{"status": "2"}, wantErr: true},
		{name: "missing status", fields: map[string]any{"status": nil}, wantErr: true},
		{name: "malformed method", fields: map[string]any{"type": map[string]any{}}, wantErr: true},
		{name: "boolean method", fields: map[string]any{"type": true}, wantErr: true},
		{name: "wrong merchant", fields: map[string]any{"pid": "2044"}, wantErr: true},
		{name: "wrong order", fields: map[string]any{"out_trade_no": "another-order"}, wantErr: true},
		{name: "missing provider order", fields: map[string]any{"trade_no": ""}, wantErr: true},
		{name: "unsuccessful query", fields: map[string]any{"code": 0}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response = map[string]any{"code": 1, "status": 1, "pid": 2043, "out_trade_no": "native-query", "trade_no": "provider-query", "type": "alipay", "money": "10.00"}
			for key, value := range tc.fields {
				if value == nil {
					delete(response, key)
				} else {
					response[key] = value
				}
			}
			result, err := queryEpayOrder(context.Background(), "native-query")
			if tc.wantErr {
				require.Error(t, err)
				assert.Nil(t, result)
				assert.NotContains(t, err.Error(), operation_setting.EpayKey)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.status, result.Status)
			assert.Equal(t, "provider-query", result.ProviderID)
			assert.Equal(t, "10.00", result.Money)
		})
	}
}

func TestSubscriptionSalesLimitAPI(t *testing.T) {
	db := subscriptionBillingDB(t)
	confirmPaymentComplianceForTest(t)
	plan := model.SubscriptionPlan{Title: "Limited", PriceAmount: 1, PriceCNY: 7, SalesLimit: 5, DisplaySoldCount: 2}
	request := func(create bool) *httptest.ResponseRecorder {
		body, err := common.Marshal(AdminUpsertSubscriptionPlanRequest{Plan: plan})
		require.NoError(t, err)
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/subscription/admin/plans", bytes.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		if create {
			AdminCreateSubscriptionPlan(c)
		} else {
			c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(plan.Id)}}
			AdminUpdateSubscriptionPlan(c)
		}
		return recorder
	}
	require.Contains(t, request(true).Body.String(), `"success":true`)
	require.NoError(t, db.First(&plan).Error)
	t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
	require.Equal(t, 5, plan.SalesLimit)
	records, err := buildSubscriptionPlanDTOs([]model.SubscriptionPlan{plan})
	require.NoError(t, err)
	require.Len(t, records, 1)
	assert.EqualValues(t, 2, records[0].SoldCount)
	assert.EqualValues(t, 3, records[0].RemainingCount)
	assert.Equal(t, 3, records[0].MaxOrderQuantity)
	limited := plan
	limited.MaxPurchasePerUser = 2
	assert.Equal(t, 1, newSubscriptionPlanDTO(limited, 0).MaxOrderQuantity)
	for i := range 3 {
		status := common.TopUpStatusSuccess
		if i == 2 {
			status = common.TopUpStatusPending
		}
		require.NoError(t, db.Create(&model.SubscriptionOrder{PlanId: plan.Id, TradeNo: fmt.Sprintf("stock-%d", i), Status: status, CreateTime: common.GetTimestamp()}).Error)
	}
	checkCatalog := func(soldOut bool) {
		records, err := buildSubscriptionPlanDTOs([]model.SubscriptionPlan{plan})
		require.NoError(t, err)
		require.Len(t, records, 1)
		assert.Equal(t, soldOut, records[0].SoldOut)
		assert.True(t, records[0].SalesUnavailable)
		assert.Zero(t, records[0].RemainingCount)
		assert.Zero(t, records[0].MaxOrderQuantity)
		expectedSold := int64(4)
		if soldOut {
			expectedSold = 5
		}
		assert.EqualValues(t, expectedSold, records[0].SoldCount)
	}
	checkCatalog(false)
	plan.SalesLimit = 4
	require.Contains(t, request(false).Body.String(), `"success":false`)
	var saved model.SubscriptionPlan
	require.NoError(t, db.First(&saved, plan.Id).Error)
	assert.Equal(t, 5, saved.SalesLimit)
	require.NoError(t, db.Model(&model.SubscriptionOrder{}).Where("plan_id = ?", plan.Id).Update("status", common.TopUpStatusSuccess).Error)
	plan.SalesLimit = 5
	checkCatalog(true)
	plan.DisplaySoldCount = 3
	require.Contains(t, request(false).Body.String(), `"success":false`)
	require.NoError(t, db.First(&saved, plan.Id).Error)
	assert.EqualValues(t, 2, saved.DisplaySoldCount, "a rejected edit cannot consume places already reserved or sold")
	plan.DisplaySoldCount = 1
	plan.SalesLimit = 4
	require.Contains(t, request(false).Body.String(), `"success":true`)
	plan.SalesLimit = 0
	require.Contains(t, request(false).Body.String(), `"success":true`)
	require.NoError(t, db.First(&saved, plan.Id).Error)
	assert.Zero(t, saved.SalesLimit)
	for _, limit := range []int{-1, 2147483648} {
		plan.SalesLimit = limit
		require.Contains(t, request(true).Body.String(), `"success":false`)
		require.Contains(t, request(false).Body.String(), `"success":false`)
	}
	plan.SalesLimit = 5
	for _, display := range []int64{-1, 2147483648} {
		plan.DisplaySoldCount = display
		require.Contains(t, request(true).Body.String(), `"success":false`)
		require.Contains(t, request(false).Body.String(), `"success":false`)
	}
	plan.DisplaySoldCount = 6
	require.Contains(t, request(true).Body.String(), `"success":false`)
	require.Contains(t, request(false).Body.String(), `"success":false`)
}

// Exercise actual purchase snapshots, resolved default/special prices, persisted
// reservations, tiered settlement and both ledgers through the public billing path.
func TestSubscriptionPerGroupWalletPricing(t *testing.T) {
	for _, tc := range []struct {
		name, userGroup, group                                             string
		rate, exchange                                                     float64
		balance, tiered, refund, retry, gift, zeroModel, retryInsufficient bool
	}{
		{name: "stable keeps purchased 1x", group: model.DefaultSubscriptionGroup, rate: 1, exchange: 1},
		{name: "default wallet price", group: "gpt-ultrafast", rate: 1.6, exchange: 1},
		{name: "user special price", userGroup: "fast内测", group: "gpt-ultrafast", rate: 1.2, exchange: 1},
		{name: "special price tiered", userGroup: "fast内测", group: "gpt-ultrafast", rate: 1.2, exchange: 1, tiered: true},
		{name: "explicit zero price", group: "free-test", rate: 0, exchange: 1, tiered: true},
		{name: "free model under paid wallet group", group: "gpt-ultrafast", rate: 1.6, exchange: 1, tiered: true, zeroModel: true},
		{name: "failure refunds exact reservation", group: "gpt-ultrafast", rate: 1.6, exchange: 1, refund: true},
		{name: "cross group retry uses frozen special price", userGroup: "fast内测", group: model.DefaultSubscriptionGroup, rate: 1.2, exchange: 1, tiered: true, retry: true},
		{name: "non tiered retry reserves higher group price", group: model.DefaultSubscriptionGroup, rate: 1.6, exchange: 1, retry: true},
		{name: "non tiered retry insufficient rejects before upstream", group: model.DefaultSubscriptionGroup, rate: 1.6, exchange: 1, retry: true, retryInsufficient: true},
		{name: "gift cannot buy wallet priced group", group: "gpt-ultrafast", exchange: 1, gift: true},
		{name: "non 1 to 1 CNY conversion", group: "gpt-ultrafast", rate: 3.2, exchange: 2},
		{name: "balance purchase uses actual wallet debit", group: "gpt-ultrafast", rate: 1.6, exchange: 7.3, balance: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := subscriptionBillingDB(t, tc.refund)
			oldSpecial := ratio_setting.GroupGroupRatio2JSONString()
			oldPrice := operation_setting.Price
			t.Cleanup(func() {
				require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(oldSpecial))
				operation_setting.Price = oldPrice
			})
			operation_setting.Price = tc.exchange
			require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"【新】GPT稳定号池":0.36,"gpt-ultrafast":0.4,"free-test":0}`))
			require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{"fast内测":{"gpt-ultrafast":0.3}}`))
			user := model.User{Username: "group-price-user", Group: tc.userGroup, Quota: 300000000, Status: common.UserStatusEnabled}
			require.NoError(t, db.Create(&user).Error)
			token := model.Token{UserId: user.Id, Key: "group-price-key", RemainQuota: 100000, Status: common.TokenStatusEnabled}
			require.NoError(t, db.Create(&token).Error)
			plan := model.SubscriptionPlan{Title: "fixed group rules", Enabled: true, PriceAmount: 100, PriceCNY: 100, TotalAmount: 200000000, DurationUnit: "month", DurationValue: 1, QuotaResetPeriod: "never", AllowedGroups: []string{model.DefaultSubscriptionGroup, "gpt-ultrafast", "free-test"}, GroupBillingRules: map[string]string{"gpt-ultrafast": "wallet", "free-test": "wallet"}, BillingRatio: common.GetPointer(1.0)}
			require.NoError(t, db.Create(&plan).Error)
			if tc.refund {
				// Refund is asynchronous. Use independent pooled transactions,
				// never concurrently query a single MySQL *sql.Tx connection.
				t.Cleanup(func() {
					for _, table := range []any{&model.SubscriptionPreConsumeRecord{}, &model.SubscriptionOrder{}, &model.UserSubscription{}, &model.Token{}, &model.TopUp{}} {
						require.NoError(t, db.Unscoped().Where("user_id = ?", user.Id).Delete(table).Error)
					}
					require.NoError(t, db.Unscoped().Delete(&user).Error)
					require.NoError(t, db.Delete(&plan).Error)
				})
			}
			t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
			if tc.gift {
				_, err := model.CreateUserSubscriptionFromPlanTx(db, user.Id, &plan, "admin")
				require.NoError(t, err)
			} else if tc.balance {
				require.NoError(t, model.PurchaseSubscriptionWithBalance(user.Id, plan.Id))
			} else {
				order := model.SubscriptionOrder{UserId: user.Id, PlanId: plan.Id, TradeNo: "group-price-order", Money: 100, Status: common.TopUpStatusPending, PaymentProvider: model.PaymentProviderEpay}
				require.NoError(t, order.Insert())
				require.NoError(t, model.CompleteSubscriptionOrder(order.TradeNo, "", model.PaymentProviderEpay, ""))
			}
			var sub model.UserSubscription
			require.NoError(t, db.Where("user_id = ?", user.Id).First(&sub).Error)
			originalSnapshot := sub.PlanSnapshot
			if tc.retryInsufficient {
				require.NoError(t, db.Model(&sub).Update("amount_total", 1200).Error)
			}
			// Later catalog edits cannot change either purchased rule or unit value.
			require.NoError(t, db.Model(&plan).Updates(map[string]any{"price_cny": 999, "total_amount": 1, "group_billing_rules": `{"gpt-ultrafast":"plan"}`}).Error)
			model.InvalidateSubscriptionPlanCache(plan.Id)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			info := &relaycommon.RelayInfo{RequestId: "per-group-price", UserId: user.Id, UserGroup: tc.userGroup, TokenId: token.Id, TokenKey: token.Key, UsingGroup: tc.group, OriginModelName: "text-test", ForcePreConsume: true, UserSetting: dto.UserSetting{QuotaWarningThreshold: -1}, PriceData: hosttypes.PriceData{PreConsumeQuotaBeforeGroup: common.GetPointer(1000.0)}}
			info.PriceData.GroupRatioInfo = helper.HandleGroupRatio(c, info)
			if tc.tiered {
				info.TieredBillingSnapshot = &billingexpr.BillingSnapshot{BillingMode: "tiered_expr", ExprString: `tier("base", p * 2)`, QuotaPerUnit: common.QuotaPerUnit, GroupRatio: info.PriceData.GroupRatioInfo.GroupRatio, EstimatedQuotaBeforeGroup: 1000, EstimatedQuotaAfterGroup: common.QuotaRound(1000 * info.PriceData.GroupRatioInfo.GroupRatio)}
			}
			if tc.zeroModel {
				info.PriceData.PreConsumeQuotaBeforeGroup = common.GetPointer(0.0)
				info.PriceData.FreeModel = true
				info.TieredBillingSnapshot.ExprString = `tier("free", fixed(0))`
				info.TieredBillingSnapshot.EstimatedQuotaBeforeGroup = 0
				info.TieredBillingSnapshot.EstimatedQuotaAfterGroup = 0
			}
			if tc.tiered {
				info.TieredBillingSnapshot.ExprHash = billingexpr.ExprHashString(info.TieredBillingSnapshot.ExprString)
			}
			reserve := common.QuotaRound(1000 * info.PriceData.GroupRatioInfo.GroupRatio)
			if tc.zeroModel {
				reserve = 0
			}
			require.Nil(t, service.PreConsumeBilling(c, reserve, info))
			require.NotNil(t, info.Billing)
			expectedReserve := common.QuotaRound(1000 * tc.rate)
			if tc.zeroModel {
				expectedReserve = 0
			}
			if tc.retry {
				expectedReserve = 1000
			}
			if tc.gift {
				assert.Equal(t, service.BillingSourceWallet, info.BillingSource)
				expectedReserve = 400
			} else {
				assert.Equal(t, service.BillingSourceSubscription, info.BillingSource)
				assert.Equal(t, expectedReserve, info.FinalPreConsumedQuota)
				if !tc.retry {
					assert.InDelta(t, tc.rate, info.SubscriptionBillingRatio, 1e-12)
				}
				// Replaying after live settings change must return the exact frozen rate,
				// including a valid zero, rather than re-resolving the user's price.
				require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"gpt-ultrafast":0.9,"free-test":1}`))
				require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{"fast内测":{"gpt-ultrafast":0.8}}`))
				replay, err := model.PreConsumeUserSubscriptionWithPricing(info.RequestId, user.Id, tc.group, 9999, 9999, true, model.SubscriptionPricingContext{UserGroup: tc.userGroup, WalletGroupRatio: 0.9})
				require.NoError(t, err)
				assert.EqualValues(t, expectedReserve, replay.PreConsumed)
				assert.Equal(t, info.SubscriptionBillingRatio, replay.BillingRatio)
				if tc.rate == 0 {
					assert.True(t, replay.UsePlanRatio)
				}
			}
			if tc.retry {
				c.Set("auto_group", "gpt-ultrafast")
				info.PriceData.GroupRatioInfo = helper.HandleGroupRatio(c, info)
				require.Nil(t, service.ValidateSubscriptionBillingGroup(info))
				retryErr := service.PrepareTieredBillingForSelectedGroup(c, info)
				if tc.retryInsufficient {
					require.NotNil(t, retryErr)
					assert.Equal(t, kittypes.ErrorCodeInsufficientUserQuota, retryErr.GetErrorCode())
					assert.Equal(t, 1000, info.Billing.GetPreConsumedQuota())
					require.NoError(t, db.First(&sub, sub.Id).Error)
					assert.EqualValues(t, 1000, sub.AmountUsed)
					require.NoError(t, db.First(&token, token.Id).Error)
					assert.Equal(t, 99000, token.RemainQuota)
					return // the relay stops on retryErr, before invoking upstream
				}
				require.Nil(t, retryErr)
				if tc.tiered {
					assert.InDelta(t, tc.rate, info.TieredBillingSnapshot.GroupRatio, 1e-12)
				} else {
					assert.Equal(t, 1600, info.PriceData.QuotaToPreConsume)
				}
				expectedReserve = common.QuotaRound(1000 * tc.rate)
				assert.Equal(t, expectedReserve, info.Billing.GetPreConsumedQuota())
			}
			actual := common.QuotaRound(500 * tc.rate)
			if tc.zeroModel {
				actual = 0
			}
			if tc.gift {
				actual = 200
			}
			if tc.refund {
				info.Billing.Refund(c)
				require.Eventually(t, func() bool {
					var got model.Token
					return db.First(&got, token.Id).Error == nil && got.RemainQuota == 100000
				}, time.Second, 10*time.Millisecond)
				actual = 0
			} else {
				if tc.tiered {
					ok, quota, _ := service.TryTieredSettle(info, billingexpr.TokenParams{P: 500})
					require.True(t, ok)
					assert.Equal(t, actual, quota)
				}
				require.NoError(t, info.Billing.Settle(actual))
				require.NoError(t, info.Billing.Settle(actual))
			}
			require.NoError(t, db.First(&sub, sub.Id).Error)
			require.NoError(t, db.First(&token, token.Id).Error)
			assert.Equal(t, 100000-actual, token.RemainQuota)
			if tc.gift {
				assert.Zero(t, sub.AmountUsed)
			} else {
				assert.EqualValues(t, actual, sub.AmountUsed)
			}
			assert.Equal(t, originalSnapshot, sub.PlanSnapshot)
		})
	}
}

func TestSubscriptionGroupBillingRulesAPI(t *testing.T) {
	db := subscriptionBillingDB(t)
	confirmPaymentComplianceForTest(t)
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"【新】GPT稳定号池":0.36,"new-priced-group":0.4}`))
	plan := model.SubscriptionPlan{Title: "per group rules API", PriceAmount: 100, PriceCNY: 100, TotalAmount: 200000000, DurationUnit: "month", DurationValue: 1, AllowedGroups: []string{model.DefaultSubscriptionGroup, "new-priced-group"}, GroupBillingRules: map[string]string{"new-priced-group": "wallet"}, PurchaseUnitValue: common.GetPointer(999.0), PurchaseUnitValueStatus: "valid", PurchaseBalanceUnitPrice: common.GetPointer(999.0)}
	save := func(p model.SubscriptionPlan, update bool) *httptest.ResponseRecorder {
		body, err := common.Marshal(AdminUpsertSubscriptionPlanRequest{Plan: p})
		require.NoError(t, err)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/subscription/admin/plans", bytes.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		if update {
			c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(plan.Id)}}
			AdminUpdateSubscriptionPlan(c)
		} else {
			AdminCreateSubscriptionPlan(c)
		}
		return rec
	}
	created := save(plan, false)
	require.Contains(t, created.Body.String(), `"success":true`)
	assert.NotContains(t, created.Body.String(), `purchase_unit_value`)
	assert.NotContains(t, created.Body.String(), `purchase_balance_unit_price`)
	require.NoError(t, db.Where("title = ?", plan.Title).First(&plan).Error)
	t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
	assert.Equal(t, map[string]string{"new-priced-group": "wallet"}, plan.GroupBillingRules)
	sub, err := model.CreateUserSubscriptionFromPlanTx(db, 123, &plan, "admin")
	require.NoError(t, err)
	original := sub.PlanSnapshot
	for _, tc := range []struct {
		name  string
		rules map[string]string
		total int64
		reset string
	}{
		{name: "unknown mode", rules: map[string]string{"new-priced-group": "0.4"}, total: 200000000},
		{name: "outside allowed groups", rules: map[string]string{"another-group": "wallet"}, total: 200000000},
		{name: "unlimited cannot convert", rules: map[string]string{"new-priced-group": "wallet"}},
		{name: "reset cannot convert", rules: map[string]string{"new-priced-group": "wallet"}, total: 200000000, reset: "daily"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := plan
			request.GroupBillingRules = tc.rules
			request.TotalAmount = tc.total
			request.QuotaResetPeriod = tc.reset
			require.Contains(t, save(request, true).Body.String(), `"success":false`)
		})
	}
	legacyClient := plan
	legacyClient.GroupBillingRules = nil
	legacyClient.PurchaseUnitValue = common.GetPointer(888.0)
	legacyClient.PurchaseUnitValueStatus = "valid"
	require.Contains(t, save(legacyClient, true).Body.String(), `"success":true`)
	var persisted model.SubscriptionPlan
	require.NoError(t, db.First(&persisted, plan.Id).Error)
	assert.Equal(t, plan.GroupBillingRules, persisted.GroupBillingRules)
	require.NoError(t, db.First(sub, sub.Id).Error)
	assert.Equal(t, original, sub.PlanSnapshot)
	clear := plan
	clear.GroupBillingRules = map[string]string{}
	require.Contains(t, save(clear, true).Body.String(), `"success":true`)
	persisted = model.SubscriptionPlan{}
	require.NoError(t, db.First(&persisted, plan.Id).Error)
	assert.Empty(t, persisted.GroupBillingRules)
	require.NoError(t, db.First(sub, sub.Id).Error)
	assert.Equal(t, original, sub.PlanSnapshot)
}

func TestSubscriptionReservationReplayKeepsFrozenGroupAccess(t *testing.T) {
	db := subscriptionBillingDB(t)
	plan := model.SubscriptionPlan{
		Title: "Stored group pricing", AllowedGroups: []string{model.DefaultSubscriptionGroup, "wallet-priced-group"},
		GroupBillingRules: map[string]string{"wallet-priced-group": "wallet"}, BillingRatio: common.GetPointer(1.0),
	}
	require.NoError(t, db.Create(&plan).Error)
	t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
	snapshot, err := common.Marshal(plan)
	require.NoError(t, err)
	sub := model.UserSubscription{
		UserId: 123, PlanId: plan.Id, PlanSnapshot: string(snapshot), Source: "hupijiao",
		Status: "active", EndTime: common.GetTimestamp() + 3600, AmountTotal: 1000, AmountUsed: 70,
	}
	require.NoError(t, db.Create(&sub).Error)
	for i, originalGroup := range []string{"", model.DefaultSubscriptionGroup} {
		requestID := fmt.Sprintf("old-reservation-%d", i)
		require.NoError(t, db.Create(&model.SubscriptionPreConsumeRecord{
			RequestId: requestID, UserId: sub.UserId, UserSubscriptionId: sub.Id,
			PreConsumed: 35, BillingRatio: common.GetPointer(1.0), UsingGroup: originalGroup, Status: "consumed",
		}).Error)
		replayed, err := model.PreConsumeUserSubscriptionWithPricing(requestID, sub.UserId, model.DefaultSubscriptionGroup, 1000, 1000, false)
		require.NoError(t, err)
		assert.EqualValues(t, 35, replayed.PreConsumed)
		assert.Equal(t, []string{model.DefaultSubscriptionGroup}, replayed.AllowedGroups)
		_, err = model.PreConsumeUserSubscriptionWithPricing(requestID, sub.UserId, "wallet-priced-group", 1000, 1000, false)
		require.Error(t, err, "a replay must not acquire a wallet group price absent from its reservation")
	}
	require.NoError(t, db.First(&sub, sub.Id).Error)
	assert.EqualValues(t, 70, sub.AmountUsed)
}

func TestSubscriptionWalletPricingCheckoutRequiresValue(t *testing.T) {
	db := subscriptionBillingDB(t)
	user := model.User{Username: "valued-checkout", Quota: 10000}
	require.NoError(t, db.Create(&user).Error)
	plan := model.SubscriptionPlan{Title: "fixed wallet pricing checkout", Enabled: true, PriceCNY: 100, PriceAmount: 0, TotalAmount: 200000000, AllowedGroups: []string{model.DefaultSubscriptionGroup}, GroupBillingRules: map[string]string{model.DefaultSubscriptionGroup: "wallet"}}
	require.NoError(t, db.Create(&plan).Error)
	t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
	for _, tc := range []struct {
		provider string
		money    float64
	}{
		{model.PaymentProviderStripe, 100}, {model.PaymentProviderCreem, 100}, {model.PaymentProviderWaffoPancake, 100}, {model.PaymentProviderEpay, 99}, {model.PaymentProviderEpay, 0},
	} {
		order := model.SubscriptionOrder{UserId: user.Id, PlanId: plan.Id, TradeNo: "invalid-wallet-checkout", Status: common.TopUpStatusPending, PaymentProvider: tc.provider, Money: tc.money}
		require.Error(t, order.Insert())
	}
	require.Error(t, model.PurchaseSubscriptionWithBalance(user.Id, plan.Id))
	var orders, subs int64
	require.NoError(t, db.Model(&model.SubscriptionOrder{}).Count(&orders).Error)
	assert.Zero(t, orders)
	require.NoError(t, db.Model(&model.UserSubscription{}).Count(&subs).Error)
	assert.Zero(t, subs)
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Equal(t, 10000, user.Quota)
	// Pure plan rules preserve the old payment methods, including legacy products.
	require.NoError(t, db.Model(&plan).Update("group_billing_rules", `{}`).Error)
	order := model.SubscriptionOrder{UserId: user.Id, PlanId: plan.Id, TradeNo: "legacy-checkout", Status: common.TopUpStatusPending, PaymentProvider: model.PaymentProviderStripe, Money: 100}
	require.NoError(t, order.Insert())
}
