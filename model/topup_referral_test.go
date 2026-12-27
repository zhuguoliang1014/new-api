package model

import (
	"errors"
	"os"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestTopUpReferralSettlementDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(":memory:")
			case "mysql":
				if os.Getenv("TEST_MYSQL_DSN") == "" {
					t.Skip("TEST_MYSQL_DSN not configured")
				}
				driver = mysql.Open(os.Getenv("TEST_MYSQL_DSN"))
			case "postgres":
				if os.Getenv("TEST_POSTGRES_DSN") == "" {
					t.Skip("TEST_POSTGRES_DSN not configured")
				}
				driver = postgres.Open(os.Getenv("TEST_POSTGRES_DSN"))
			}
			db, err := gorm.Open(driver, &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: "referral_test_"}})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			if dialect == "sqlite" {
				sqlDB.SetMaxOpenConns(1)
			}
			previousDB, previousLogDB := DB, LOG_DB
			previousType := common.MainDatabaseType()
			previousQPU := common.QuotaPerUnit
			payment := operation_setting.GetPaymentSetting()
			previousPayment := *payment
			common.OptionMapRWMutex.Lock()
			previousOptions := common.OptionMap
			common.OptionMap = map[string]string{"ReferralRewardPercent": "5"}
			common.OptionMapRWMutex.Unlock()
			DB, LOG_DB = db, db
			versionSQL := "SELECT version()"
			if dialect == "sqlite" {
				versionSQL = "SELECT sqlite_version()"
			}
			var version string
			require.NoError(t, db.Raw(versionSQL).Scan(&version).Error)
			t.Logf("database version: %s", version)
			common.SetMainDatabaseType(common.DatabaseType(dialect))
			common.QuotaPerUnit = 500000
			payment.ComplianceConfirmed, payment.ComplianceTermsVersion = true, operation_setting.CurrentComplianceTermsVersion
			t.Cleanup(func() {
				assert.NoError(t, db.Migrator().DropTable(&TopUp{}, &User{}, &Log{}, &SubscriptionOrder{}, &SubscriptionPlan{}, &UserSubscription{}, &WalletCreditEmail{}, &GiftQuota{}))
				DB, LOG_DB = previousDB, previousLogDB
				common.SetMainDatabaseType(previousType)
				common.QuotaPerUnit = previousQPU
				*payment = previousPayment
				common.OptionMapRWMutex.Lock()
				common.OptionMap = previousOptions
				common.OptionMapRWMutex.Unlock()
				assert.NoError(t, sqlDB.Close())
			})
			require.NoError(t, db.AutoMigrate(&User{}, &TopUp{}, &Log{}, &SubscriptionOrder{}, &SubscriptionPlan{}, &UserSubscription{}, &WalletCreditEmail{}, &GiftQuota{}))
			// Upgrade a representative old table with an existing order and unique index.
			for _, col := range []string{"ReferralUserId", "ReferralQuota", "ReferralPercent", "BonusCents"} {
				require.NoError(t, db.Migrator().DropColumn(&TopUp{}, col))
			}
			require.NoError(t, db.Table("referral_test_top_ups").Create(map[string]any{"id": 990, "trade_no": "legacy-success", "status": common.TopUpStatusSuccess, "money": 100}).Error)
			require.NoError(t, db.AutoMigrate(&TopUp{}))
			require.NoError(t, db.AutoMigrate(&TopUp{}))
			var legacy TopUp
			require.NoError(t, db.First(&legacy, 990).Error)
			assert.Equal(t, common.TopUpStatusSuccess, legacy.Status)
			assert.Zero(t, legacy.ReferralQuota)
			assert.Zero(t, legacy.BonusCents)
			require.Error(t, db.Create(&TopUp{TradeNo: "legacy-success"}).Error)
			inviter := &User{Id: 8101, Username: "reward_inviter", Email: "referrer@example.com", Status: common.UserStatusEnabled, AffCode: "reward_a"}
			invitee := &User{Id: 8102, Username: "reward_invitee", Email: "buyer@example.com", Status: common.UserStatusEnabled, InviterId: inviter.Id, AffCode: "reward_b"}
			require.NoError(t, db.Create(inviter).Error)
			require.NoError(t, db.Create(invitee).Error)
			checkReceipts := func(t *testing.T, want ...string) {
				t.Helper()
				var entries []WalletCreditEmail
				require.NoError(t, db.Where("status = ?", "queued").Find(&entries).Error)
				var kinds []string
				for _, entry := range entries {
					var mail WalletCreditEmailSnapshot
					require.NoError(t, common.UnmarshalJsonStr(entry.Snapshot, &mail))
					kinds = append(kinds, mail.Kind)
					switch mail.Kind {
					case EmailReferralCredited:
						assert.Equal(t, inviter.Email, mail.Recipient)
						assert.NotEmpty(t, mail.Amount)
						assert.NotContains(t, entry.Snapshot, invitee.Email)
					case EmailSubscriptionPurchased:
						assert.Equal(t, invitee.Email, mail.Recipient)
						assert.Equal(t, 1, mail.Quantity)
						assert.NotEmpty(t, mail.PlanTitle)
					}
				}
				assert.ElementsMatch(t, want, kinds)
				require.NoError(t, db.Where("status = ?", "queued").Delete(&WalletCreditEmail{}).Error)
			}
			for _, tc := range []struct {
				name, provider string
				complete       func(string) error
			}{
				{"hupijiao", PaymentProviderHupijiao, func(trade string) error { return RechargeByHupijiao(trade, 100) }},
				{"epay", PaymentProviderEpay, func(trade string) error { _, err := RechargeEpay(trade, "alipay", ""); return err }},
				{"manual", PaymentProviderHupijiao, func(trade string) error { return ManualCompleteTopUp(trade, "") }},
			} {
				t.Run(tc.name, func(t *testing.T) {
					require.NoError(t, db.Model(inviter).Updates(map[string]any{"aff_quota": 0, "aff_history": 0}).Error)
					amount := int64(100)
					if tc.provider == PaymentProviderHupijiao {
						amount = 10000
					}
					var before User
					require.NoError(t, db.First(&before, invitee.Id).Error)
					order := &TopUp{UserId: invitee.Id, Amount: amount, BonusCents: 500, Money: 100, TradeNo: "referral-" + tc.name, PaymentProvider: tc.provider, PaymentMethod: "alipay", Status: common.TopUpStatusPending, CreateTime: common.GetTimestamp()}
					require.NoError(t, db.Create(order).Error)
					var wg sync.WaitGroup
					results := make(chan error, 2)
					for range 2 {
						wg.Go(func() { results <- tc.complete(order.TradeNo) })
					}
					wg.Wait()
					close(results)
					for err := range results {
						require.NoError(t, err)
					}
					require.NoError(t, db.First(inviter, inviter.Id).Error)
					assert.Equal(t, 2500000, inviter.AffQuota)
					assert.Equal(t, 2500000, inviter.AffHistoryQuota)
					assert.Zero(t, inviter.Quota)
					require.NoError(t, db.First(order, order.Id).Error)
					assert.Equal(t, inviter.Id, order.ReferralUserId)
					assert.Equal(t, 2500000, order.ReferralQuota)
					assert.Equal(t, float64(5), order.ReferralPercent)
					var after User
					require.NoError(t, db.First(&after, invitee.Id).Error)
					assert.Equal(t, before.Quota+52500000, after.Quota)
					assert.Equal(t, 105.0, normalizeTopUpRecordAmount(order))
					assert.EqualValues(t, 500, order.BonusCents)
					assert.Equal(t, 100.0, order.Money)
					checkReceipts(t, EmailReferralCredited)
				})
			}
			t.Run("reward uses paid amount rather than promotional quota", func(t *testing.T) {
				order := &TopUp{UserId: invitee.Id, Amount: 50000, Money: 80, TradeNo: "discount-reward", PaymentProvider: PaymentProviderHupijiao, Status: common.TopUpStatusPending, CreateTime: common.GetTimestamp()}
				require.NoError(t, db.Create(order).Error)
				require.NoError(t, RechargeByHupijiao(order.TradeNo, 80))
				require.NoError(t, db.First(order, order.Id).Error)
				assert.Equal(t, 2000000, order.ReferralQuota)
				checkReceipts(t, EmailReferralCredited)
			})
			for _, provider := range []string{SubscriptionPaymentProviderHupijiao, PaymentProviderEpay} {
				t.Run("subscription purchase rewards once through "+provider, func(t *testing.T) {
					require.NoError(t, db.Model(inviter).Updates(map[string]any{"aff_quota": 0, "aff_history": 0}).Error)
					plan := &SubscriptionPlan{Title: "Referral subscription", PriceCNY: 100, PriceAmount: 100, Currency: "USD", DurationUnit: SubscriptionDurationMonth, DurationValue: 1, Enabled: true, TotalAmount: 50000000}
					require.NoError(t, db.Create(plan).Error)
					order := &SubscriptionOrder{UserId: invitee.Id, PlanId: plan.Id, Money: 100, TradeNo: "subscription-reward-" + provider, PaymentMethod: "alipay", PaymentProvider: provider, Status: common.TopUpStatusPending, CreateTime: common.GetTimestamp()}
					require.NoError(t, order.Insert())
					if provider == PaymentProviderEpay {
						require.NoError(t, db.Create(&TopUp{UserId: invitee.Id, Money: 100, TradeNo: order.TradeNo, PaymentProvider: provider, Status: common.TopUpStatusPending, CreateTime: common.GetTimestamp()}).Error)
					}
					var buyerBefore User
					require.NoError(t, db.First(&buyerBefore, invitee.Id).Error)
					var wg sync.WaitGroup
					results := make(chan error, 2)
					for range 2 {
						wg.Go(func() {
							if provider == SubscriptionPaymentProviderHupijiao {
								results <- CompleteHupijiaoSubscriptionOrder(order.TradeNo, 100, "{}")
							} else {
								results <- CompleteSubscriptionOrder(order.TradeNo, "{}", provider, "alipay")
							}
						})
					}
					wg.Wait()
					close(results)
					for err := range results {
						require.NoError(t, err)
					}
					require.NoError(t, db.First(inviter, inviter.Id).Error)
					assert.Equal(t, 2500000, inviter.AffQuota)
					assert.Equal(t, 2500000, inviter.AffHistoryQuota)
					var receipt TopUp
					require.NoError(t, db.Where("trade_no = ?", order.TradeNo).First(&receipt).Error)
					assert.Equal(t, 2500000, receipt.ReferralQuota)
					assert.Equal(t, inviter.Id, receipt.ReferralUserId)
					assert.Zero(t, receipt.Amount)
					assert.Zero(t, receipt.BonusCents)
					var buyerAfter User
					require.NoError(t, db.First(&buyerAfter, invitee.Id).Error)
					assert.Equal(t, buyerBefore.Quota, buyerAfter.Quota, "subscription must not credit the wallet")
					var count int64
					require.NoError(t, db.Model(&UserSubscription{}).Where("user_id = ? AND plan_id = ?", invitee.Id, plan.Id).Count(&count).Error)
					assert.Equal(t, int64(1), count)
					checkReceipts(t, EmailSubscriptionPurchased, EmailReferralCredited)
				})
			}
			t.Run("balance subscription does not reward twice after a wallet recharge", func(t *testing.T) {
				require.NoError(t, db.Model(inviter).Updates(map[string]any{"aff_quota": 0, "aff_history": 0}).Error)
				plan := &SubscriptionPlan{Title: "Balance subscription", PriceAmount: 1, Currency: "USD", DurationUnit: SubscriptionDurationMonth, DurationValue: 1, Enabled: true, TotalAmount: 500000}
				require.NoError(t, db.Create(plan).Error)
				require.NoError(t, PurchaseSubscriptionWithBalance(invitee.Id, plan.Id))
				require.NoError(t, db.First(inviter, inviter.Id).Error)
				assert.Zero(t, inviter.AffQuota)
				checkReceipts(t, EmailSubscriptionPurchased)
			})
			t.Run("failed subscription payment rolls back receipt and rewards", func(t *testing.T) {
				require.NoError(t, db.Model(inviter).Updates(map[string]any{"aff_quota": 0, "aff_history": 0}).Error)
				order := &SubscriptionOrder{UserId: invitee.Id, PlanId: 999999, Money: 100, TradeNo: "subscription-invalid-plan", PaymentMethod: "alipay", PaymentProvider: SubscriptionPaymentProviderHupijiao, Status: common.TopUpStatusPending, CreateTime: common.GetTimestamp()}
				// Seed a historical invalid order directly: new checkout validation
				// rejects it before the settlement rollback path can be exercised.
				require.NoError(t, db.Create(order).Error)
				require.Error(t, CompleteHupijiaoSubscriptionOrder(order.TradeNo, 100, "{}"))
				require.NoError(t, db.First(inviter, inviter.Id).Error)
				assert.Zero(t, inviter.AffQuota)
				require.NoError(t, db.First(order, order.Id).Error)
				assert.Equal(t, common.TopUpStatusPending, order.Status)
				var receiptCount int64
				require.NoError(t, db.Model(&TopUp{}).Where("trade_no = ?", order.TradeNo).Count(&receiptCount).Error)
				assert.Zero(t, receiptCount)
				checkReceipts(t)
			})

			for _, name := range []string{"disabled", "compliance", "self", "banned", "overflow", "rollback"} {
				t.Run(name, func(t *testing.T) {
					require.NoError(t, db.Model(inviter).Updates(map[string]any{"aff_quota": 0, "aff_history": 0, "status": common.UserStatusEnabled}).Error)
					require.NoError(t, db.Model(invitee).Update("inviter_id", inviter.Id).Error)
					common.OptionMapRWMutex.Lock()
					common.OptionMap["ReferralRewardPercent"] = "5"
					common.OptionMapRWMutex.Unlock()
					payment.ComplianceConfirmed = true
					switch name {
					case "disabled":
						common.OptionMapRWMutex.Lock()
						common.OptionMap["ReferralRewardPercent"] = "0"
						common.OptionMapRWMutex.Unlock()
					case "compliance":
						payment.ComplianceConfirmed = false
					case "self":
						require.NoError(t, db.Model(invitee).Update("inviter_id", invitee.Id).Error)
					case "banned":
						require.NoError(t, db.Model(inviter).Update("status", common.UserStatusDisabled).Error)
					case "overflow":
						require.NoError(t, db.Model(inviter).Update("aff_quota", common.MaxWalletQuota).Error)
					}
					order := &TopUp{UserId: invitee.Id, Amount: 10000, Money: 100, TradeNo: "boundary-" + name, PaymentProvider: PaymentProviderHupijiao, Status: common.TopUpStatusPending, CreateTime: common.GetTimestamp()}
					require.NoError(t, db.Create(order).Error)
					if name == "rollback" {
						require.NoError(t, db.Model(invitee).Update("quota", common.MaxWalletQuota).Error)
						require.Error(t, RechargeByHupijiao(order.TradeNo, 100))
					} else {
						require.NoError(t, RechargeByHupijiao(order.TradeNo, 100))
					}
					require.NoError(t, db.First(order, order.Id).Error)
					assert.Zero(t, order.ReferralQuota)
					checkReceipts(t)
					if name == "rollback" {
						assert.Equal(t, common.TopUpStatusPending, order.Status)
					}
				})
			}
			t.Run("customer mail lifecycle", testCustomerEmailLifecycle)
		})
	}
}

func TestReferralRewardPercentRejectsInvalidSettings(t *testing.T) {
	for _, value := range []string{"", "-1", "101", "NaN", "+Inf", "five"} {
		require.Error(t, validateOptionValue("ReferralRewardPercent", value))
	}
	for _, value := range []string{"0", "5", "5.5", "100"} {
		require.NoError(t, validateOptionValue("ReferralRewardPercent", value))
	}
}

func testCustomerEmailLifecycle(t *testing.T) {
	user := User{Username: "notice_owner", Email: "member@example.com", Status: common.UserStatusEnabled, AffCode: "notify"}
	require.NoError(t, DB.Create(&user).Error)
	plan := SubscriptionPlan{Title: "Original", DurationUnit: SubscriptionDurationMonth, DurationValue: 1, QuotaResetPeriod: SubscriptionResetDaily, TotalAmount: 500000}
	require.NoError(t, DB.Create(&plan).Error)
	grant := func(tx *gorm.DB) error {
		_, err := grantSubscriptionsTx(tx, user.Id, &plan, "order", 9090, 2)
		return err
	}
	rollback := errors.New("cancel order")
	require.ErrorIs(t, DB.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, grant(tx))
		return rollback
	}), rollback)
	read := func() map[string]WalletCreditEmailSnapshot {
		t.Helper()
		var entries []WalletCreditEmail
		require.NoError(t, DB.Where("user_id = ?", user.Id).Find(&entries).Error)
		messages := make(map[string]WalletCreditEmailSnapshot)
		for _, entry := range entries {
			var s WalletCreditEmailSnapshot
			require.NoError(t, common.UnmarshalJsonStr(entry.Snapshot, &s))
			require.NotContains(t, messages, s.Kind, "one receipt per event, even with multiple copies")
			messages[s.Kind] = s
		}
		return messages
	}
	require.Empty(t, read())
	require.NoError(t, DB.Transaction(grant))
	require.Equal(t, 2, read()[EmailSubscriptionPurchased].Quantity)
	now := GetDBTimestamp()
	subs := func() *gorm.DB { return DB.Model(&UserSubscription{}).Where("user_id = ?", user.Id) }
	require.NoError(t, DB.Model(&plan).Update("title", "Changed").Error)
	require.NoError(t, subs().Updates(map[string]any{"start_time": now - 3*86400, "end_time": now + 3600, "next_reset_time": now - 5, "amount_used": 300}).Error)
	_, err := ResetDueSubscriptions(100)
	require.NoError(t, err)
	require.Equal(t, "Original", read()[EmailSubscriptionReset].PlanTitle)
	gifts := []GiftQuota{
		{UserID: user.Id, Reference: "a", GrantedAt: now - 86400, ExpiresAt: now + 3600, Remaining: 500000},
		{UserID: user.Id, Reference: "b", GrantedAt: now - 86400, ExpiresAt: now + 3600, Remaining: 600000},
		{UserID: user.Id, Reference: "used", GrantedAt: now - 86400, ExpiresAt: now + 600},
		{UserID: user.Id, Reference: "new", GrantedAt: now, ExpiresAt: now + 7200, Remaining: 500000},
	}
	require.NoError(t, DB.Create(&gifts).Error)
	for range 2 {
		require.NoError(t, QueueUpcomingExpiryEmails())
	}
	notices := read()
	require.Len(t, notices, 4)
	upcoming := notices[EmailSubscriptionExpiring]
	require.Equal(t, "Original", upcoming.PlanTitle)
	check := func(s WalletCreditEmailSnapshot, expected bool) {
		t.Helper()
		eligible, err := s.PrepareForDelivery(&user)
		require.NoError(t, err)
		require.Equal(t, expected, eligible, s.Kind)
	}
	check(upcoming, true)
	check(notices[EmailSubscriptionReset], true)
	gift := notices[EmailGiftExpiring]
	require.NoError(t, DB.Model(&gifts[0]).Update("remaining", 200000).Error)
	eligible, err := gift.PrepareForDelivery(&user)
	require.NoError(t, err)
	require.True(t, eligible)
	assert.Equal(t, walletCreditEmailAmount(800000), gift.Amount)
	require.NoError(t, DB.Model(&GiftQuota{}).Where("user_id = ?", user.Id).Update("remaining", 0).Error)
	check(gift, false)
	require.NoError(t, subs().Update("status", "frozen").Error)
	check(upcoming, false)
	check(notices[EmailSubscriptionReset], false)
	require.NoError(t, subs().Updates(map[string]any{"status": "active", "end_time": now + 86400}).Error)
	check(upcoming, false)
	require.NoError(t, subs().Update("end_time", now-10).Error)
	count, err := ExpireDueSubscriptions(1)
	require.NoError(t, err)
	require.Equal(t, 2, count)
	check(read()[EmailSubscriptionExpired], true)
	change := func(status int) error {
		user.Status = status
		return DB.Transaction(func(tx *gorm.DB) error { return user.UpdateWithTx(tx, false) })
	}
	require.NoError(t, change(common.UserStatusDisabled))
	disabled := read()[EmailAccountDisabled]
	check(disabled, true)
	require.NoError(t, change(common.UserStatusDisabled))
	require.NoError(t, change(common.UserStatusEnabled))
	check(disabled, false)
	enabled := read()[EmailAccountEnabled]
	check(enabled, true)
	user.Email = "changed@example.com"
	check(enabled, false)

	// A missing outbox cannot roll back a security decision. PostgreSQL
	// needs a savepoint to recover the parent transaction after this error.
	require.NoError(t, DB.Migrator().DropTable(&WalletCreditEmail{}))
	require.NoError(t, change(common.UserStatusDisabled))
	var updated User
	require.NoError(t, DB.First(&updated, user.Id).Error)
	assert.Equal(t, common.UserStatusDisabled, updated.Status)
}
