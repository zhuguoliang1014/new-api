package controller

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// callLogHandler runs a log handler as the given user and returns the JSON
// lines of the response.
func callLogHandler(t *testing.T, handler gin.HandlerFunc, userId int, role int, query string) []map[string]any {
	t.Helper()
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/log?"+query, nil)
	ctx.Set("id", userId)
	ctx.Set("role", role)
	handler(ctx)
	var lines []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(recorder.Body.String()), "\n") {
		var value map[string]any
		require.NoError(t, common.UnmarshalJsonStr(line, &value))
		lines = append(lines, value)
	}
	return lines
}

func exportedRequestIds(lines []map[string]any) []any {
	ids := make([]any, 0, len(lines))
	for _, line := range lines[:len(lines)-1] {
		ids = append(ids, line["request_id"])
	}
	return ids
}

// seedExportLogs stores logs of two users: three in the last hour and one
// from 400 days ago.
func seedExportLogs(t *testing.T, mainDB *gorm.DB, logDB *gorm.DB, now int64) {
	t.Helper()
	require.NoError(t, mainDB.Create(&model.Channel{Id: 9, Name: "primary"}).Error)
	logs := []model.Log{
		{UserId: 1, Username: "alice", CreatedAt: now - 3600, Type: model.LogTypeConsume, ModelName: "gpt-a", ChannelId: 9, Quota: 10, RequestId: "a-1", Other: `{"admin_info":{"use_channel":["9"]}}`},
		{UserId: 2, Username: "bob", CreatedAt: now - 1800, Type: model.LogTypeConsume, ModelName: "gpt-b", ChannelId: 9, Quota: 20, RequestId: "b-1"},
		{UserId: 1, Username: "alice", CreatedAt: now - 60, Type: model.LogTypeError, ModelName: "gpt-a", RequestId: "a-2"},
		{UserId: 1, Username: "alice", CreatedAt: now - 400*24*3600, Type: model.LogTypeConsume, ModelName: "gpt-a", RequestId: "a-old"},
	}
	for i := range logs {
		require.NoError(t, logDB.Create(&logs[i]).Error)
	}
}

func useLogExportDatabases(t *testing.T, mainDB *gorm.DB, logDB *gorm.DB, mainType common.DatabaseType, logType common.DatabaseType) {
	t.Helper()
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	previousRedis, previousMemory := common.RedisEnabled, common.MemoryCacheEnabled
	model.DB, model.LOG_DB = mainDB, logDB
	common.SetDatabaseTypes(mainType, logType)
	common.RedisEnabled, common.MemoryCacheEnabled = false, false
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMain, previousLog)
		common.RedisEnabled, common.MemoryCacheEnabled = previousRedis, previousMemory
	})
}

func TestLogExportDatabaseMatrix(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousMaster := common.IsMasterNode
	common.IsMasterNode = true
	t.Cleanup(func() { common.IsMasterNode = previousMaster })
	for _, tc := range []struct {
		kind, env string
		typ       common.DatabaseType
	}{
		{"sqlite", "", common.DatabaseTypeSQLite},
		{"mysql", "AUDIT_MYSQL_DSN", common.DatabaseTypeMySQL},
		{"postgres", "AUDIT_POSTGRES_DSN", common.DatabaseTypePostgreSQL},
		{"clickhouse", "AUDIT_CLICKHOUSE_DSN", common.DatabaseTypeClickHouse},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			dsn := os.Getenv(tc.env)
			if tc.env != "" && dsn == "" {
				t.Skip(tc.env + " is not configured")
			}
			db, isolatedDSN := newAuditTestDatabase(t, tc.kind, dsn)
			mainDB, mainType := db, tc.typ
			if tc.kind == "clickhouse" {
				mainDB, _ = newAuditTestDatabase(t, "sqlite", "")
				mainType = common.DatabaseTypeSQLite
			}
			useLogExportDatabases(t, mainDB, db, mainType, tc.typ)
			require.NoError(t, mainDB.AutoMigrate(&model.Channel{}))
			if tc.kind == "sqlite" {
				previousPath := common.SQLitePath
				t.Cleanup(func() { common.SQLitePath = previousPath })
				common.SQLitePath, isolatedDSN = isolatedDSN, "local"
			}
			t.Setenv("LOG_SQL_DSN", isolatedDSN)
			require.NoError(t, model.InitLogDB())
			pool, err := model.LOG_DB.DB()
			require.NoError(t, err)
			t.Cleanup(func() { _ = pool.Close() })
			versionSQL := "SELECT version()"
			if tc.kind == "sqlite" {
				versionSQL = "SELECT sqlite_version()"
			}
			var version string
			require.NoError(t, model.LOG_DB.Raw(versionSQL).Scan(&version).Error)
			t.Logf("log database: %s %s", tc.kind, version)
			now := time.Now().Unix()
			seedExportLogs(t, mainDB, model.LOG_DB, now)
			query := fmt.Sprintf("start_timestamp=%d&end_timestamp=%d", now-2*24*3600, now+3600)

			listed := callLogHandler(t, GetUserLogs, 1, common.RoleCommonUser, query)[0]
			require.Equal(t, true, listed["success"])
			assert.EqualValues(t, 2, listed["data"].(map[string]any)["total"])
			listed = callLogHandler(t, GetAllLogs, 3, common.RoleAdminUser, query+"&username=alice")[0]
			require.Equal(t, true, listed["success"])
			assert.EqualValues(t, 2, listed["data"].(map[string]any)["total"])

			own := callLogHandler(t, ExportUserLogs, 1, common.RoleCommonUser, query)
			require.Len(t, own, 3)
			assert.Equal(t, []any{"a-2", "a-1"}, exportedRequestIds(own))
			assert.Equal(t, map[string]any{"success": true, "message": "", "data": map[string]any{"count": float64(2)}}, own[2])
			assert.Equal(t, float64(1), own[0]["id"], "user exports carry list positions, not row ids")
			assert.Empty(t, own[1]["channel_name"])
			assert.NotContains(t, own[1]["other"], "admin_info")

			all := callLogHandler(t, ExportAllLogs, 3, common.RoleAdminUser, query+"&model_name=gpt-%25")
			require.Len(t, all, 4)
			assert.Equal(t, []any{"a-2", "b-1", "a-1"}, exportedRequestIds(all))
			assert.Equal(t, "primary", all[2]["channel_name"])
			assert.Contains(t, all[2]["other"], "admin_info")
			assert.Equal(t, true, all[3]["success"])

			t.Run("usage statistics", verifyLogStatsUserScope)

			t.Run("database outage", func(t *testing.T) {
				verifyDatabaseOutageResponses(t, query)
			})
		})
	}
}

func verifyLogStatsUserScope(t *testing.T) {
	const username = "usage%"
	now := time.Now().Unix()
	logs := []model.Log{
		{UserId: 41, Username: "before-rename", Type: model.LogTypeConsume, CreatedAt: now - 300, Quota: 11},
		{UserId: 41, Username: username, Type: model.LogTypeConsume, CreatedAt: now, Quota: 2, PromptTokens: 3, CompletionTokens: 4},
		{UserId: 42, Username: "usage-team", Type: model.LogTypeConsume, CreatedAt: now - 300, Quota: 23},
		{UserId: 42, Username: "usage-team", Type: model.LogTypeConsume, CreatedAt: now, Quota: 5, PromptTokens: 8, CompletionTokens: 2},
	}
	require.NoError(t, model.LOG_DB.Create(&logs).Error)

	selfStat := func(c *gin.Context) {
		c.Set("username", username)
		GetLogsSelfStat(c)
	}
	historical := fmt.Sprintf("start_timestamp=%d&end_timestamp=%d", now-600, now-120)
	own := callLogHandler(t, selfStat, 41, common.RoleCommonUser, historical)[0]
	require.Equal(t, true, own["success"])
	assert.Equal(t, map[string]any{"quota": 11.0, "rpm": 1.0, "tpm": 7.0}, own["data"])

	missingID := callLogHandler(t, selfStat, 0, common.RoleCommonUser, "")[0]
	assert.Equal(t, false, missingID["success"])

	admin := callLogHandler(t, GetLogsStat, 3, common.RoleAdminUser, "username=usage%25")[0]
	require.Equal(t, true, admin["success"])
	assert.Equal(t, map[string]any{"quota": 30.0, "rpm": 2.0, "tpm": 17.0}, admin["data"])
}

// Return the same transport error a driver reports during an outage, including
// for the raw Rows path used by Scan. The other pool operations stay available.
type unavailableQueryPool struct {
	gorm.ConnPool
	cause error
}

func (p unavailableQueryPool) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, p.cause
}

func verifyDatabaseOutageResponses(t *testing.T, query string) {
	t.Helper()
	mainDB, logDB := model.DB, model.LOG_DB
	t.Cleanup(func() { model.DB, model.LOG_DB = mainDB, logDB })
	outage := &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(10, 23, 47, 81), Port: 5900}, Err: os.ErrDeadlineExceeded}
	unavailable := logDB.Session(&gorm.Session{Context: t.Context()})
	unavailable.Statement.ConnPool = unavailableQueryPool{unavailable.Statement.ConnPool, outage}

	const message = "Database error, please contact the administrator"
	want := map[string]any{"success": false, "message": message, "message_key": message}
	if !common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		model.DB = unavailable
		// The log query succeeds, then reading the channel names fails.
		assert.Equal(t, want, callLogHandler(t, GetAllLogs, 3, common.RoleAdminUser, query)[0])
		assert.Equal(t, want, callLogHandler(t, GetUserQuotaDates, 1, common.RoleCommonUser, query)[0])
		assert.Equal(t, want, callLogHandler(t, GetDashboardPerfMetricsSummary, 3, common.RoleAdminUser, query)[0])
	}
	model.DB, model.LOG_DB = mainDB, unavailable
	assert.Equal(t, want, callLogHandler(t, GetAllLogs, 3, common.RoleAdminUser, query)[0])
	invalid := callLogHandler(t, GetAllLogs, 3, common.RoleAdminUser, "model_name=%25%25")[0]
	assert.Equal(t, "The search pattern cannot contain consecutive % wildcards", invalid["message_key"])

	var count int
	err := unavailable.Raw("SELECT 1").Scan(&count).Error
	require.ErrorIs(t, err, outage)
	assert.EqualError(t, err, message)
}

func TestLogExportRules(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, _ := newAuditTestDatabase(t, "sqlite", "")
	useLogExportDatabases(t, db, db, common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Log{}, &model.QuotaData{}))
	now := time.Now().Unix()
	seedExportLogs(t, db, db, now)
	logSetting := operation_setting.GetLogSetting()
	previousSetting := *logSetting
	t.Cleanup(func() { *logSetting = previousSetting })
	recent := fmt.Sprintf("start_timestamp=%d&end_timestamp=%d", now-2*24*3600, now)
	tooLong := fmt.Sprintf("start_timestamp=%d&end_timestamp=%d", now-366*24*3600, now)

	t.Run("time range", func(t *testing.T) {
		rejected := callLogHandler(t, ExportAllLogs, 3, common.RoleAdminUser, tooLong)
		require.Len(t, rejected, 1)
		assert.Equal(t, false, rejected[0]["success"])
		assert.Equal(t, "The time range cannot exceed {{days}} days", rejected[0]["message_key"])
		assert.Equal(t, map[string]any{"days": float64(365)}, rejected[0]["message_params"])

		assert.Equal(t, false, callLogHandler(t, GetUserLogs, 1, common.RoleCommonUser, tooLong)[0]["success"])
		assert.Equal(t, false, callLogHandler(t, GetLogsSelfStat, 1, common.RoleCommonUser, tooLong)[0]["success"])
		assert.Equal(t, true, callLogHandler(t, GetUserLogs, 3, common.RoleAdminUser, tooLong)[0]["success"], "administrators search their own logs without a limit")

		// The dashboard follows the same range instead of its old one-month limit.
		fortyDays := fmt.Sprintf("start_timestamp=%d&end_timestamp=%d", now-40*24*3600, now)
		for _, handler := range []gin.HandlerFunc{GetUserQuotaDates, GetUserFlowQuotaDates} {
			assert.Equal(t, "The time range cannot exceed {{days}} days", callLogHandler(t, handler, 1, common.RoleCommonUser, tooLong)[0]["message_key"])
			assert.Equal(t, true, callLogHandler(t, handler, 1, common.RoleCommonUser, fortyDays)[0]["success"])
		}

		// Without a start, a user's search reaches back the whole range.
		listed := callLogHandler(t, GetUserLogs, 1, common.RoleCommonUser, "")[0]
		assert.Equal(t, true, listed["success"])
		assert.EqualValues(t, 2, listed["data"].(map[string]any)["total"])

		logSetting.MaxRangeDays = 400
		assert.Equal(t, true, callLogHandler(t, GetUserLogs, 1, common.RoleCommonUser, tooLong)[0]["success"])
		logSetting.MaxRangeDays = previousSetting.MaxRangeDays
	})

	t.Run("user export switch", func(t *testing.T) {
		logSetting.UserExportEnabled = false
		t.Cleanup(func() { logSetting.UserExportEnabled = previousSetting.UserExportEnabled })
		disabled := callLogHandler(t, ExportUserLogs, 1, common.RoleCommonUser, recent)
		require.Len(t, disabled, 1)
		assert.Equal(t, "Log export is disabled", disabled[0]["message_key"])
		assert.Equal(t, true, callLogHandler(t, ExportUserLogs, 3, common.RoleAdminUser, recent)[0]["success"], "administrators export their own logs even when users cannot")
	})

	t.Run("one export per user", func(t *testing.T) {
		release, ok, err := service.AcquireLogExportLock(1)
		require.NoError(t, err)
		require.True(t, ok)
		busy := callLogHandler(t, ExportUserLogs, 1, common.RoleCommonUser, recent)
		require.Len(t, busy, 1)
		assert.Equal(t, "Another log export is running. Try again after it finishes.", busy[0]["message_key"])
		other := callLogHandler(t, ExportUserLogs, 2, common.RoleCommonUser, recent)
		assert.Equal(t, true, other[len(other)-1]["success"], "other users are not blocked")
		release()
		assert.Len(t, callLogHandler(t, ExportUserLogs, 1, common.RoleCommonUser, recent), 3)
	})
}

func TestAcquireLogExportLock(t *testing.T) {
	for _, useRedis := range []bool{false, true} {
		t.Run(fmt.Sprintf("redis=%v", useRedis), func(t *testing.T) {
			previousRedis, previousClient := common.RedisEnabled, common.RDB
			common.RedisEnabled = useRedis
			if useRedis {
				server := miniredis.RunT(t)
				common.RDB = redis.NewClient(&redis.Options{Addr: server.Addr()})
				require.NoError(t, common.RDB.Ping(context.Background()).Err())
			}
			t.Cleanup(func() { common.RedisEnabled, common.RDB = previousRedis, previousClient })

			release, ok, err := service.AcquireLogExportLock(1)
			require.NoError(t, err)
			require.True(t, ok)
			_, ok, err = service.AcquireLogExportLock(1)
			require.NoError(t, err)
			assert.False(t, ok, "a second export of the same user must wait")
			releaseOther, ok, err := service.AcquireLogExportLock(2)
			require.NoError(t, err)
			assert.True(t, ok)
			releaseOther()
			release()
			releaseAgain, ok, err := service.AcquireLogExportLock(1)
			require.NoError(t, err)
			assert.True(t, ok, "a finished export frees the user")
			releaseAgain()
		})
	}
}

func TestLogActualCostDatabaseMatrix(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousMaster := common.IsMasterNode
	common.IsMasterNode = true
	t.Cleanup(func() { common.IsMasterNode = previousMaster })
	for _, tc := range []struct {
		kind, env string
		typ       common.DatabaseType
	}{
		{"sqlite", "", common.DatabaseTypeSQLite},
		{"mysql", "AUDIT_MYSQL_DSN", common.DatabaseTypeMySQL},
		{"postgres", "AUDIT_POSTGRES_DSN", common.DatabaseTypePostgreSQL},
		{"clickhouse", "AUDIT_CLICKHOUSE_DSN", common.DatabaseTypeClickHouse},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			dsn := os.Getenv(tc.env)
			if tc.env != "" && dsn == "" {
				t.Skip(tc.env + " is not configured")
			}
			db, isolatedDSN := newAuditTestDatabase(t, tc.kind, dsn)
			mainDB, mainType := db, tc.typ
			if tc.kind == "clickhouse" {
				mainDB, _ = newAuditTestDatabase(t, "sqlite", "")
				mainType = common.DatabaseTypeSQLite
			}
			useLogExportDatabases(t, mainDB, db, mainType, tc.typ)
			if tc.kind != "clickhouse" {
				t.Setenv("LOG_SQL_DSN", "")
				require.NoError(t, model.InitLogDB())
			}
			require.NoError(t, mainDB.AutoMigrate(&model.SubscriptionPlan{}, &model.UserSubscription{}, &model.SubscriptionOrder{}))
			if tc.kind == "clickhouse" {
				t.Setenv("LOG_SQL_DSN", isolatedDSN)
				require.NoError(t, model.InitLogDB())
			} else {
				require.NoError(t, db.AutoMigrate(&model.Log{}))
			}
			versionSQL := "SELECT version()"
			if tc.kind == "sqlite" {
				versionSQL = "SELECT sqlite_version()"
			}
			var version string
			require.NoError(t, model.LOG_DB.Raw(versionSQL).Scan(&version).Error)
			t.Logf("actual cost database: %s %s", tc.kind, version)
			now := time.Now().Unix()
			// The current plan grants 1980 at 550 CNY. The original purchase
			// cost 500 and granted 1930; neither current value may rewrite history.
			plan := model.SubscriptionPlan{Id: 1, Title: "historical", PriceCNY: 550, TotalAmount: 990000000, QuotaResetPeriod: model.SubscriptionResetNever}
			require.NoError(t, mainDB.Create(&plan).Error)
			subs := []model.UserSubscription{
				{Id: 1, UserId: 1, PlanId: 1, AmountTotal: 965000000, CreatedAt: now - 100},
				{Id: 2, UserId: 2, PlanId: 1, AmountTotal: 577500000, CreatedAt: now - 200},
				{Id: 3, UserId: 3, PlanId: 1, AmountTotal: 577500000, CreatedAt: now - 300},
			}
			require.NoError(t, mainDB.Session(&gorm.Session{SkipHooks: true}).Create(&subs).Error)
			orders := []model.SubscriptionOrder{
				{UserId: 1, PlanId: 1, Money: 500, TradeNo: "paid-original", Status: common.TopUpStatusSuccess, CompleteTime: now - 100, PaymentProvider: model.PaymentProviderHupijiao},
				{UserId: 2, PlanId: 1, Money: 300, TradeNo: "paid-300", Status: common.TopUpStatusSuccess, CompleteTime: now - 200, PaymentProvider: model.PaymentProviderEpay},
			}
			require.NoError(t, mainDB.Create(&orders).Error)
			logs := []model.Log{
				{UserId: 1, Username: "alice", CreatedAt: now - 10, Type: model.LogTypeConsume, ModelName: "gpt-a", TokenName: "key-a", ChannelId: 9, Group: "vip", Quota: 5000000, Other: `{"billing_source":"wallet"}`},
				{UserId: 1, Username: "alice", CreatedAt: now - 10, Type: model.LogTypeConsume, ModelName: "gpt-a", TokenName: "key-a", ChannelId: 9, Group: "vip", Quota: 5000000, Other: `{"billing_source":"subscription","subscription_id":1,"subscription_total":965000000,"billing_group_ratio":2}`},
				{UserId: 2, Username: "bob", CreatedAt: now - 10, Type: model.LogTypeConsume, ModelName: "gpt-b", Quota: 5000000, Other: `{"billing_source":"subscription","subscription_id":2,"subscription_total":577500000}`},
				{UserId: 3, Username: "estimate", CreatedAt: now - 10, Type: model.LogTypeConsume, ModelName: "gpt-c", Quota: 5000000, Other: `{"billing_source":"subscription","subscription_id":3}`},
				{UserId: 4, Username: "missing", CreatedAt: now - 10, Type: model.LogTypeConsume, Quota: 5000000, Other: `{"billing_source":"subscription","subscription_id":999}`},
				{UserId: 1, Username: "alice", CreatedAt: now - 10000, Type: model.LogTypeConsume, ModelName: "gpt-a", Quota: 5000000},
				{UserId: 1, Username: "alice", CreatedAt: now - 10, Type: model.LogTypeRefund, ModelName: "gpt-a", Quota: 5000000},
			}
			for i := range logs {
				require.NoError(t, model.LOG_DB.Create(&logs[i]).Error)
			}
			query := fmt.Sprintf("start_timestamp=%d&end_timestamp=%d", now-100, now+100)
			for _, handler := range []gin.HandlerFunc{GetLogsStat, func(c *gin.Context) { c.Set("username", "alice"); GetLogsSelfStat(c) }} {
				response := callLogHandler(t, handler, 1, common.RoleRootUser, query+"&username=alice&model_name=gpt-%25&token_name=key-a&channel=9&group=vip")[0]
				require.Equal(t, true, response["success"], response)
				data := response["data"].(map[string]any)
				assert.EqualValues(t, 10000000, data["quota"])
				assert.InDelta(t, 10+10.0*500/1930, data["actual_cost_cny"], 1e-10)
				assert.Equal(t, false, data["actual_cost_estimated"])
				assert.EqualValues(t, 2, data["rpm"])
			}
			for _, check := range []struct {
				username  string
				cost      float64
				estimated bool
				unknown   bool
			}{
				{"bob", 10.0 * 300 / 1155, false, false},
				{"estimate", 10.0 * 550 / 1155, true, false},
				{"missing", 0, false, true},
				{"nobody", 0, false, false},
			} {
				response := callLogHandler(t, GetLogsStat, 1, common.RoleRootUser, query+"&username="+check.username)[0]
				require.Equal(t, true, response["success"], response)
				data := response["data"].(map[string]any)
				if check.unknown {
					assert.Nil(t, data["actual_cost_cny"])
				} else {
					assert.InDelta(t, check.cost, data["actual_cost_cny"], 1e-10)
				}
				assert.Equal(t, check.estimated, data["actual_cost_estimated"])
			}
			for _, role := range []int{common.RoleCommonUser, common.RoleAdminUser, common.RoleGuestUser} {
				for _, handler := range []gin.HandlerFunc{GetLogsStat, func(c *gin.Context) { c.Set("username", "alice"); GetLogsSelfStat(c) }} {
					response := callLogHandler(t, handler, 1, role, query+"&username=alice&include_actual_cost=true&role=100")[0]
					require.Equal(t, true, response["success"], response)
					data := response["data"].(map[string]any)
					assert.EqualValues(t, 10000000, data["quota"])
					assert.NotContains(t, data, "actual_cost_cny", "role %d", role)
					assert.NotContains(t, data, "actual_cost_estimated", "role %d", role)
					assert.Contains(t, data, "rpm")
					assert.Contains(t, data, "tpm")
				}
			}
			// Never pick an arbitrary order if multiple successful payments
			// match the same historical subscription timestamp.
			require.NoError(t, mainDB.Create(&model.SubscriptionOrder{UserId: 2, PlanId: 1, Money: 999, TradeNo: "ambiguous", Status: common.TopUpStatusSuccess, CompleteTime: now - 200, PaymentProvider: model.PaymentProviderHupijiao}).Error)
			ambiguous := callLogHandler(t, GetLogsStat, 1, common.RoleRootUser, query+"&username=bob")[0]
			require.Equal(t, true, ambiguous["success"])
			ambiguousData := ambiguous["data"].(map[string]any)
			assert.Equal(t, true, ambiguousData["actual_cost_estimated"])
			assert.InDelta(t, 10.0*550/1155, ambiguousData["actual_cost_cny"], 1e-10)
			// Recurring grants cannot be costed as though one cycle were the
			// entire paid allowance. The API must expose an unknown amount.
			require.NoError(t, mainDB.Model(&model.SubscriptionPlan{}).Where("id = ?", plan.Id).Update("quota_reset_period", model.SubscriptionResetDaily).Error)
			response := callLogHandler(t, GetLogsStat, 1, common.RoleRootUser, query+"&username=bob")[0]
			require.Equal(t, true, response["success"])
			assert.Nil(t, response["data"].(map[string]any)["actual_cost_cny"])
			// Non-root statistics must not depend on private purchase records.
			require.NoError(t, mainDB.Migrator().DropTable(&model.SubscriptionOrder{}))
			for _, handler := range []gin.HandlerFunc{GetLogsStat, func(c *gin.Context) { c.Set("username", "alice"); GetLogsSelfStat(c) }} {
				response := callLogHandler(t, handler, 1, common.RoleAdminUser, query+"&username=alice")[0]
				require.Equal(t, true, response["success"], response)
				data := response["data"].(map[string]any)
				assert.EqualValues(t, 10000000, data["quota"])
				assert.NotContains(t, data, "actual_cost_cny")
				assert.NotContains(t, data, "actual_cost_estimated")
			}
		})
	}
}

func TestLogSubscriptionPurchaseRatioDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			if dialect != "sqlite" {
				env := "TEST_SUBSCRIPTION_MYSQL_DSN"
				if dialect == "postgres" {
					env = "TEST_SUBSCRIPTION_POSTGRES_DSN"
				}
				if os.Getenv(env) == "" {
					t.Skip(env + " is not configured")
				}
			}
			t.Setenv("TEST_SUBSCRIPTION_CONTROLLER_DIALECT", dialect)
			t.Run("purchase rates", testPopulateSubscriptionPurchaseRatios)
			t.Run("log lists", testLogListsShowPurchasedPlanMultiplierWithoutChangingBilling)
		})
	}
}

func testPopulateSubscriptionPurchaseRatios(t *testing.T) {
	db := subscriptionBillingDB(t)
	versionQuery := "SELECT version()"
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		versionQuery = "SELECT sqlite_version()"
	}
	var version string
	require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
	t.Logf("purchase ratio database: %s", version)
	sub := model.UserSubscription{Id: 7, UserId: 3, PlanId: 2, AmountTotal: 1000 * int64(common.QuotaPerUnit), CreatedAt: 100}
	require.NoError(t, db.Session(&gorm.Session{SkipHooks: true}).Create(&sub).Error)
	order := model.SubscriptionOrder{UserId: 3, PlanId: 2, Money: 180, Status: common.TopUpStatusSuccess, PaymentProvider: model.PaymentProviderHupijiao, TradeNo: "original", CompleteTime: 100}
	require.NoError(t, db.Create(&order).Error)
	metadata := fmt.Sprintf(`{"billing_source":"subscription","billing_ratio_source":"subscription_unit","billing_group_ratio":1,"subscription_id":7,"subscription_total":%d}`, sub.AmountTotal)
	log := &model.Log{UserId: 3, Type: model.LogTypeConsume, Quota: 5000, Other: metadata}
	require.NoError(t, model.PopulateSubscriptionPurchaseRatios([]*model.Log{log}, 1))
	var other map[string]any
	require.NoError(t, common.UnmarshalJsonStr(log.Other, &other))
	assert.InDelta(t, 0.18, other["subscription_purchase_ratio"], 1e-12)
	assert.EqualValues(t, 1, other["billing_group_ratio"])
	assert.Equal(t, 5000, log.Quota)

	t.Run("normalizes against the wallet recharge price", func(t *testing.T) {
		normalized := &model.Log{UserId: 3, Type: model.LogTypeConsume, Other: metadata}
		require.NoError(t, model.PopulateSubscriptionPurchaseRatios([]*model.Log{normalized}, 0.5))
		require.NoError(t, common.UnmarshalJsonStr(normalized.Other, &other))
		assert.InDelta(t, 0.36, other["subscription_purchase_ratio"], 1e-12)
	})
	t.Run("uses the logged allowance after the subscription amount changes", func(t *testing.T) {
		require.NoError(t, db.Model(&model.UserSubscription{}).Where("id = ?", sub.Id).Update("amount_total", 2000*int64(common.QuotaPerUnit)).Error)
		historical := &model.Log{UserId: 3, Type: model.LogTypeConsume, Other: metadata}
		require.NoError(t, model.PopulateSubscriptionPurchaseRatios([]*model.Log{historical}, 1))
		require.NoError(t, common.UnmarshalJsonStr(historical.Other, &other))
		assert.InDelta(t, 0.18, other["subscription_purchase_ratio"], 1e-12)
	})
	t.Run("unsupported payment currency stays unknown", func(t *testing.T) {
		require.NoError(t, db.Model(&model.SubscriptionOrder{}).Where("id = ?", order.Id).Update("payment_provider", model.PaymentProviderStripe).Error)
		defer db.Model(&model.SubscriptionOrder{}).Where("id = ?", order.Id).Update("payment_provider", model.PaymentProviderHupijiao)
		unsupported := &model.Log{UserId: 3, Type: model.LogTypeConsume, Other: metadata}
		require.NoError(t, model.PopulateSubscriptionPurchaseRatios([]*model.Log{unsupported}, 1))
		assert.Equal(t, metadata, unsupported.Other)
	})
	t.Run("invalid recharge price leaves logs available", func(t *testing.T) {
		unknown := &model.Log{UserId: 3, Type: model.LogTypeConsume, Other: metadata}
		require.NoError(t, model.PopulateSubscriptionPurchaseRatios([]*model.Log{unknown}, 0))
		assert.Equal(t, metadata, unknown.Other)
	})
	t.Run("does not attach another user's purchase", func(t *testing.T) {
		foreign := &model.Log{UserId: 4, Type: model.LogTypeConsume, Other: metadata}
		require.NoError(t, model.PopulateSubscriptionPurchaseRatios([]*model.Log{foreign}, 1))
		assert.Equal(t, metadata, foreign.Other)
	})
	t.Run("ambiguous orders stay unknown", func(t *testing.T) {
		order.Id = 0
		order.TradeNo = "ambiguous"
		require.NoError(t, db.Create(&order).Error)
		ambiguous := &model.Log{UserId: 3, Type: model.LogTypeConsume, Other: metadata}
		require.NoError(t, model.PopulateSubscriptionPurchaseRatios([]*model.Log{ambiguous}, 1))
		assert.Equal(t, metadata, ambiguous.Other)
	})
}

func testLogListsShowPurchasedPlanMultiplierWithoutChangingBilling(t *testing.T) {
	db := subscriptionBillingDB(t)
	confirmPaymentComplianceForTest(t)
	previousAddress, previousID, previousKey := operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey
	previousMethods, previousPrice := operation_setting.PayMethods, operation_setting.Price
	t.Cleanup(func() {
		operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey = previousAddress, previousID, previousKey
		operation_setting.PayMethods, operation_setting.Price = previousMethods, previousPrice
	})
	operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey = "https://payments.example", "test", "test"
	operation_setting.PayMethods = []map[string]string{{"type": model.PaymentMethodAlipay}}
	operation_setting.Price = 0.5
	now := time.Now().Unix()
	sub := model.UserSubscription{Id: 7, UserId: 3, PlanId: 2, AmountTotal: int64(1000 * common.QuotaPerUnit), CreatedAt: now - 100}
	require.NoError(t, db.Session(&gorm.Session{SkipHooks: true}).Create(&sub).Error)
	require.NoError(t, db.Create(&model.SubscriptionOrder{UserId: 3, PlanId: 2, Money: 90, TradeNo: "paid", PaymentProvider: model.PaymentProviderHupijiao, Status: common.TopUpStatusSuccess, CompleteTime: sub.CreatedAt}).Error)
	other := fmt.Sprintf(`{"billing_source":"subscription","billing_ratio_source":"subscription_unit","billing_group_ratio":1,"subscription_id":7,"subscription_total":%d}`, sub.AmountTotal)
	log := model.Log{UserId: 3, CreatedAt: now, Type: model.LogTypeConsume, Quota: 5000, Other: other}
	require.NoError(t, db.Create(&log).Error)
	for _, handler := range []gin.HandlerFunc{GetAllLogs, GetUserLogs} {
		response := callLogHandler(t, handler, 3, common.RoleRootUser, "")[0]
		require.Equal(t, true, response["success"])
		items := response["data"].(map[string]any)["items"].([]any)
		require.Len(t, items, 1)
		item := items[0].(map[string]any)
		var metadata map[string]any
		require.NoError(t, common.UnmarshalJsonStr(item["other"].(string), &metadata))
		assert.InDelta(t, 0.18, metadata["subscription_purchase_ratio"], 1e-12)
		assert.EqualValues(t, 1, metadata["billing_group_ratio"])
		assert.EqualValues(t, 5000, item["quota"])
	}
	var stored model.Log
	require.NoError(t, db.First(&stored, log.Id).Error)
	assert.Equal(t, other, stored.Other)
	assert.Equal(t, 5000, stored.Quota)
}
