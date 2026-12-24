package controller

import (
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestFinanceFeedBillingDatabaseMatrix(t *testing.T) {
	for _, tc := range []struct {
		kind, env string
		typ       common.DatabaseType
	}{
		{"sqlite", "", common.DatabaseTypeSQLite}, {"mysql", "AUDIT_MYSQL_DSN", common.DatabaseTypeMySQL}, {"postgres", "AUDIT_POSTGRES_DSN", common.DatabaseTypePostgreSQL},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			dsn := os.Getenv(tc.env)
			if tc.env != "" && dsn == "" {
				t.Skip(tc.env + " is not configured")
			}
			db, _ := newAuditTestDatabase(t, tc.kind, dsn)
			useLogExportDatabases(t, db, db, tc.typ, tc.typ)
			t.Setenv("LOG_SQL_DSN", "")
			require.NoError(t, model.InitLogDB())
			require.NoError(t, db.AutoMigrate(&model.UserSubscription{}, &model.SubscriptionOrder{}, &model.TopUp{}, &model.Log{}))
			zone := time.FixedZone("Asia/Shanghai", 8*3600)
			day := time.Now().In(zone).AddDate(0, 0, -1).Format(time.DateOnly)
			midnight, err := time.ParseInLocation(time.DateOnly, day, zone)
			require.NoError(t, err)
			stamp := midnight.Unix() + 3600
			const snap = `{"id":8,"total_amount":55000000,"quota_reset_period":"never","price_cny":24,"purchase_unit_value_status":"valid"}`
			const provider = model.PaymentProviderHupijiao
			const status = common.TopUpStatusSuccess
			ent := model.UserSubscription{Id: 8, PlanId: 8, UserId: 3, CreatedAt: stamp + 1, StartTime: stamp + 1, AmountTotal: 55000000, Source: provider, PlanSnapshot: snap}
			gift := model.UserSubscription{Id: 9, UserId: 4, PlanId: 8, Source: "admin", CreatedAt: stamp}
			require.NoError(t, db.Session(&gorm.Session{SkipHooks: true}).Create(&[]model.UserSubscription{ent, gift}).Error)
			order := model.SubscriptionOrder{UserId: 3, PlanId: 8, TradeNo: "paid", PaymentMethod: "alipay", PaymentProvider: provider, Money: 24, Status: status, CompleteTime: stamp, PlanSnapshot: snap, ProviderPayload: `{"total_fee":"24.00"}`}
			require.NoError(t, db.Create(&order).Error)
			balance := model.SubscriptionOrder{UserId: 6, PlanId: 8, TradeNo: "wallet-funded", PaymentMethod: model.PaymentMethodBalance, PaymentProvider: model.PaymentProviderBalance, Money: 30, Status: status, CompleteTime: stamp}
			require.NoError(t, db.Create(&balance).Error)
			topUp := model.TopUp{UserId: 3, Status: status, TradeNo: "paid", Money: 24, PaymentMethod: "alipay", PaymentProvider: provider, CompleteTime: stamp}
			require.NoError(t, db.Create(&topUp).Error)
			topUp.Id = 0
			topUp.TradeNo = "recharge"
			topUp.Money = 10.01
			require.NoError(t, db.Create(&topUp).Error)
			rows := []model.Log{
				{UserId: 3, CreatedAt: stamp + 60, Type: model.LogTypeConsume, ChannelId: 18, Quota: 500000, Group: "alpha", Other: `{"billing_source":"wallet"}`},
				{UserId: 3, CreatedAt: stamp + 90, Type: model.LogTypeConsume, ChannelId: 21, Quota: 200000, Group: "alpha"},
				{UserId: 3, CreatedAt: stamp + 120, Type: model.LogTypeConsume, ChannelId: 18, Quota: 100000, Group: "beta", Other: `{"billing_source":"subscription","subscription_id":8,"subscription_total":55000000,"billing_group_ratio":2}`},
				{UserId: 4, CreatedAt: stamp + 120, Type: model.LogTypeConsume, Quota: 15, Other: `{"billing_source":"subscription","subscription_id":9}`},
				{UserId: 3, CreatedAt: midnight.Unix() + 86400, Type: model.LogTypeConsume, Quota: 999999},
				{UserId: 3, CreatedAt: stamp + 20, Type: model.LogTypeRefund, Quota: 1234},
			}
			if tc.kind == "sqlite" {
				// Also verify a log store without access to the order tables.
				separate, _ := newAuditTestDatabase(t, "sqlite", "")
				require.NoError(t, separate.AutoMigrate(&model.Log{}))
				model.LOG_DB = separate
			}
			require.NoError(t, model.LOG_DB.Create(&rows).Error)
			query := "from=" + day + "&to=" + day
			doc := callLogHandler(t, GetFinanceUsage, 1, common.RoleRootUser, query)[0]
			require.Equal(t, true, doc["success"], doc)
			data := doc["data"].(map[string]any)
			require.Len(t, data["usage"], 3)
			require.Equal(t, map[string]any{day: map[string]any{"0": float64(1), "18": float64(2), "21": float64(1)}}, data["channel_requests"])
			require.Len(t, data["grants"], 2)
			facts, err := model.ReadFinanceUsage(midnight.Unix(), midnight.Unix()+86400)
			require.NoError(t, err)
			grants := map[int]model.FinanceGrant{}
			for _, g := range facts.Grants {
				grants[g.ID] = g
			}
			require.Equal(t, "receipt_snapshot", grants[8].Verified)
			require.Equal(t, "24", grants[8].Paid)
			require.Equal(t, "gift", grants[9].Verified)
			for _, r := range facts.Usage {
				require.Equal(t, day, r.Day)
				if r.Subscription == nil {
					require.Equal(t, int64(700000), r.Quota)
					require.Equal(t, 2, r.Requests)
					require.Equal(t, "alpha", r.Group)
				}
			}
			payments := callLogHandler(t, GetFinancePayments, 1, common.RoleRootUser, query)[0]
			require.Equal(t, true, payments["success"], payments)
			receipts := payments["data"].([]any)
			require.Len(t, receipts, 2)
			require.Equal(t, "recharge", receipts[0].(map[string]any)["order_id"])
			require.EqualValues(t, 1001, receipts[0].(map[string]any)["amount_cents"])
			require.Equal(t, "subscription", receipts[1].(map[string]any)["business"])
			for _, payload := range []string{`{"source":"poll","open_order_id":"fixture"}`, `{"total_fee":"23.99"}`} {
				require.NoError(t, db.Model(&order).Update("provider_payload", payload).Error)
				missing, err := model.ReadFinanceUsage(midnight.Unix(), midnight.Unix()+86400)
				require.NoError(t, err)
				for _, grant := range missing.Grants {
					if grant.ID == 8 {
						require.Empty(t, grant.Verified)
						require.Equal(t, "provider_amount", grant.Reason)
						if payload == `{"total_fee":"23.99"}` {
							require.Empty(t, grant.PendingOrder)
						} else {
							require.Equal(t, "paid", grant.PendingOrder)
						}
					}
				}
				unconfirmed, err := model.ReadFinancePayments(midnight.Unix(), midnight.Unix()+86400)
				require.NoError(t, err)
				require.True(t, unconfirmed[1].Review)
			}
			require.NoError(t, db.Model(&order).Update("provider_payload", `{"total_fee":"24.00"}`).Error)
			// One payment cannot back two entitlements. Ambiguous data must stay unresolved.
			ent.Id = 10
			ent.CreatedAt = stamp
			require.NoError(t, db.Session(&gorm.Session{SkipHooks: true}).Create(&ent).Error)
			facts, err = model.ReadFinanceUsage(midnight.Unix(), midnight.Unix()+86400)
			require.NoError(t, err)
			for _, g := range facts.Grants {
				if g.ID == 8 {
					require.Empty(t, g.Verified)
					require.Empty(t, g.Paid)
				}
			}
			require.Equal(t, false, callLogHandler(t, GetFinanceUsage, 1, common.RoleRootUser, "from=2025-01-01&to=2025-01-08")[0]["success"])
		})
	}
}
