package model

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Plan schema from v1.0.0-rc.41 (2035a82aeb5414253a728bd937d4b8f97aa99b9b).
type releasedSubscriptionPlan struct {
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

func (releasedSubscriptionPlan) TableName() string { return "subscription_plans" }

func TestSubscriptionPlanMigration(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			dsn := "local"
			switch dialect {
			case "mysql":
				dsn = os.Getenv("TEST_MYSQL_DSN")
			case "postgres":
				dsn = os.Getenv("TEST_POSTGRES_DSN")
			}
			if dsn == "" {
				t.Skip("test database DSN is not configured")
			}
			oldPath := common.SQLitePath
			common.SQLitePath = filepath.Join(t.TempDir(), "plans.db")
			t.Cleanup(func() { common.SQLitePath = oldPath })
			t.Setenv("SUBSCRIPTION_PLAN_TEST_DSN", dsn)
			db, dbType, err := chooseDB("SUBSCRIPTION_PLAN_TEST_DSN", false)
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			oldDB := DB
			oldType := common.MainDatabaseType()
			DB = db
			common.SetMainDatabaseType(dbType)
			t.Cleanup(func() {
				DB = oldDB
				common.SetMainDatabaseType(oldType)
				require.NoError(t, sqlDB.Close())
			})
			var version string
			versionQuery := "SELECT version()"
			if dialect == "sqlite" {
				versionQuery = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
			t.Logf("database=%s version=%s", dialect, version)

			for _, mode := range []string{"fresh", "released_upgrade", "current_upgrade"} {
				t.Run(mode, func(t *testing.T) {
					require.False(t, db.Migrator().HasTable(&SubscriptionPlan{}), "use an isolated test database")
					t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(&SubscriptionPlan{})) })
					var existingID int
					if mode == "released_upgrade" {
						require.NoError(t, db.AutoMigrate(&releasedSubscriptionPlan{}))
						previous := releasedSubscriptionPlan{Title: "existing paid plan", PriceAmount: 9.75, TotalAmount: 500000, Enabled: true}
						require.NoError(t, db.Create(&previous).Error)
						existingID = previous.Id
					}
					if mode == "current_upgrade" {
						// The exact pre-feature schema, including current custom fields.
						require.NoError(t, db.AutoMigrate(&SubscriptionPlan{}))
						previous := SubscriptionPlan{Title: "existing paid plan", PriceAmount: 9.75, TotalAmount: 500000, Enabled: true}
						require.NoError(t, db.Create(&previous).Error)
						existingID = previous.Id
						require.NoError(t, db.Migrator().DropColumn(&SubscriptionPlan{}, "SalesLimit"))
						require.NoError(t, db.Migrator().DropColumn(&SubscriptionPlan{}, "FreezeCards"))
						require.NoError(t, db.Migrator().DropColumn(&SubscriptionPlan{}, "GroupBillingRules"))
					}
					var currentID int
					for pass := range 2 {
						if dialect == "sqlite" {
							require.NoError(t, ensureSubscriptionPlanTableSQLite())
						} else {
							require.NoError(t, db.AutoMigrate(&SubscriptionPlan{}))
						}
						if existingID > 0 {
							var previous SubscriptionPlan
							require.NoError(t, db.First(&previous, existingID).Error)
							assert.Equal(t, "existing paid plan", previous.Title)
							assert.Equal(t, 9.75, previous.PriceAmount)
							assert.EqualValues(t, 500000, previous.TotalAmount)
							assert.True(t, previous.Enabled)
							assert.Empty(t, previous.AllowedChannelTypes)
							assert.Equal(t, []string{DefaultSubscriptionGroup}, previous.EffectiveAllowedGroups())
							assert.Nil(t, previous.BillingRatio)
							assert.Empty(t, previous.GroupBillingRules)
							assert.Zero(t, previous.SalesLimit)
							assert.Zero(t, previous.FreezeCards)
							ratio, err := previous.EffectiveBillingRatio()
							require.NoError(t, err)
							assert.Equal(t, 1.0, ratio)
						}
						if pass == 0 {
							current := SubscriptionPlan{GroupBillingRules: map[string]string{"claude混池": "wallet"}, Title: "Group plan", AllowedGroups: []string{DefaultSubscriptionGroup, "claude混池"}, PriceAmount: 100, PriceCNY: 300, TotalAmount: 577500000, AllowedChannelTypes: "1", BillingRatio: common.GetPointer(0.75), Enabled: true, SalesLimit: 30}
							require.NoError(t, db.Create(&current).Error)
							currentID = current.Id
						}
						var current SubscriptionPlan
						require.NoError(t, db.First(&current, currentID).Error)
						assert.Equal(t, "1", current.AllowedChannelTypes)
						assert.Equal(t, []string{DefaultSubscriptionGroup, "claude混池"}, current.AllowedGroups)
						assert.Equal(t, map[string]string{"claude混池": "wallet"}, current.GroupBillingRules)
						require.NotNil(t, current.BillingRatio)
						assert.Equal(t, 0.75, *current.BillingRatio)
						assert.Equal(t, 300.0, current.PriceCNY)
						assert.Equal(t, 30, current.SalesLimit)
						duplicate := SubscriptionPlan{Id: currentID, Title: "duplicate primary key"}
						assert.Error(t, db.Create(&duplicate).Error)
						var count int64
						require.NoError(t, db.Model(&SubscriptionPlan{}).Count(&count).Error)
						expected := int64(1)
						if existingID > 0 {
							expected++
						}
						assert.Equal(t, expected, count)
					}
				})
			}
		})
	}
}

func TestSubscriptionSalesDatabaseMatrix(t *testing.T) {
	year := time.Now().In(SubscriptionHolidayTimezone).Year()
	setupSubscriptionCalendars(t, year, year+1)
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			dsn := "local"
			if dialect == "mysql" {
				dsn = os.Getenv("TEST_MYSQL_DSN")
			}
			if dialect == "postgres" {
				dsn = os.Getenv("TEST_POSTGRES_DSN")
			}
			if dsn == "" {
				t.Skip("test database DSN is not configured")
			}
			var db *gorm.DB
			var err error
			if dialect == "sqlite" {
				db, err = gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "sales.db")+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"), &gorm.Config{})
			} else {
				t.Setenv("SUBSCRIPTION_SALES_TEST_DSN", dsn)
				db, _, err = chooseDB("SUBSCRIPTION_SALES_TEST_DSN", false)
			}
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(4)
			previousDB, previousLogDB := DB, LOG_DB
			previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
			DB, LOG_DB = db, db
			common.SetDatabaseTypes(common.DatabaseType(dialect), common.DatabaseType(dialect))
			initCol()
			models := []any{&SubscriptionPlan{}, &SubscriptionOrder{}, &UserSubscription{}, &User{}, &TopUp{}, &Log{}}
			require.False(t, db.Migrator().HasTable(&SubscriptionPlan{}), "use an isolated test database")
			t.Cleanup(func() {
				assert.NoError(t, db.Migrator().DropTable(models...))
				DB, LOG_DB = previousDB, previousLogDB
				common.SetDatabaseTypes(previousMain, previousLog)
				initCol()
				assert.NoError(t, sqlDB.Close())
			})
			versionQuery := "SELECT version()"
			if dialect == "sqlite" {
				versionQuery = "SELECT sqlite_version()"
			}
			var version string
			require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
			t.Logf("database=%s version=%s", dialect, version)
			require.NoError(t, db.AutoMigrate(models...))
			newPlan := func(limit int) *SubscriptionPlan {
				p := &SubscriptionPlan{Title: "limited plan", Enabled: true, SalesLimit: limit, PriceAmount: 1, PriceCNY: 7, TotalAmount: 1000, DurationUnit: SubscriptionDurationDay, DurationValue: 1}
				require.NoError(t, db.Create(p).Error)
				InvalidateSubscriptionPlanCache(p.Id)
				return p
			}
			user := &User{Username: "stock-buyer", Status: common.UserStatusEnabled, Quota: 10000000, Group: "default"}
			require.NoError(t, db.Create(user).Error)
			newOrder := func(p *SubscriptionPlan, provider, suffix string) *SubscriptionOrder {
				return &SubscriptionOrder{PlanId: p.Id, UserId: user.Id, Money: 7, TradeNo: fmt.Sprintf("sales-%d-%s", p.Id, suffix), PaymentProvider: provider, PaymentMethod: "alipay", Status: common.TopUpStatusPending}
			}
			salesFor := func(p *SubscriptionPlan) SubscriptionSalesCounts {
				counts, err := GetSubscriptionSalesCounts([]int{p.Id})
				require.NoError(t, err)
				return counts[p.Id]
			}
			t.Run("multi_purchase", func(t *testing.T) {
				buyer := User{Username: "multi-buyer", AffCode: "multi-buyer", Quota: 5000000, Group: "default"}
				require.NoError(t, db.Create(&buyer).Error)
				p := newPlan(5)
				p.FreezeCards, p.PriceCNY, p.DiscountRate, p.DiscountEndsAt = 2, 9.99, common.GetPointer(0.8), common.GetTimestamp()+3600
				require.NoError(t, db.Save(p).Error)
				// An older copy of the same plan must never be selected by the prompt.
				old := UserSubscription{UserId: buyer.Id, PlanId: p.Id, Status: "active", EndTime: common.GetTimestamp() + 3600, FreezeCardsGranted: 1}
				require.NoError(t, db.Create(&old).Error)
				order := newOrder(p, PaymentProviderEpay, "three")
				order.UserId, order.Quantity, order.Money = buyer.Id, 3, 7.99
				require.Error(t, order.Insert(), "a single unit price cannot pay for three")
				order.Money = 23.97
				require.NoError(t, order.Insert())
				assert.Equal(t, SubscriptionSalesCounts{Reserved: 3}, salesFor(p))
				_, err := PurchaseSubscriptionsWithBalance(buyer.Id, p.Id, 3, common.GetPointer(0.8))
				require.Error(t, err)
				assert.ErrorIs(t, db.Transaction(func(tx *gorm.DB) error { return ValidateSubscriptionSalesLimitTx(tx, p.Id, 2, 0) }), ErrSubscriptionSalesLimitTooLow)
				require.NoError(t, db.Model(p).Updates(map[string]any{"freeze_cards": 0, "title": "edited", "total_amount": 999}).Error)
				for range 2 {
					require.NoError(t, CompleteSubscriptionOrder(order.TradeNo, "paid", PaymentProviderEpay, "alipay"))
				}
				assert.Equal(t, SubscriptionSalesCounts{Sold: 3}, salesFor(p))
				paid := GetSubscriptionOrderByTradeNo(order.TradeNo)
				receipt, err := GetSubscriptionOrderReceipt(paid)
				require.NoError(t, err)
				require.Len(t, receipt.SubscriptionIDs, 3)
				assert.Equal(t, &SubscriptionQuickFreeze{MaxQuantity: 3, UseFreezeCard: !receipt.FreezePolicy.Allowed}, receipt.QuickFreeze)
				t.Run("missing_calendar_preserves_grants_and_cards", func(t *testing.T) {
					setupSubscriptionCalendars(t)
					before, err := GetSubscriptionOrderReceipt(paid)
					require.NoError(t, err)
					assert.Nil(t, before.QuickFreeze)
					assert.False(t, before.FreezePolicy.CalendarAvailable)
					require.ErrorContains(t, FreezeSubscriptionOrder(buyer.Id, paid.TradeNo, receipt.SubscriptionIDs, true), "holiday calendar is unavailable")
					after, err := GetSubscriptionOrderReceipt(paid)
					require.NoError(t, err)
					assert.Equal(t, receipt.SubscriptionIDs, after.SubscriptionIDs)
					assert.Equal(t, receipt.FreezeCards, after.FreezeCards)
				})
				assert.NotContains(t, receipt.SubscriptionIDs, old.Id)
				assert.Equal(t, "limited plan", receipt.PlanTitle)
				assert.Equal(t, 6, receipt.FreezeCards)
				assert.Equal(t, 6, receipt.FreezeCardsGranted)
				rows, err := subscriptionPurchaseRows(receipt.SubscriptionIDs)
				require.NoError(t, err)
				require.Len(t, rows, 3)
				for _, row := range rows {
					assert.EqualValues(t, 1000, row.AmountTotal)
					assert.InDelta(t, 7.99, row.Money, 1e-9)
				}
				var grant UserSubscription
				require.NoError(t, db.First(&grant, receipt.SubscriptionIDs[0]).Error)
				assert.Equal(t, 2, grant.FreezeCardsGranted)
				fact, err := verifyFinanceGrant(db, &grant)
				require.NoError(t, err)
				assert.Equal(t, "7.99", fact.Paid)
				assert.Error(t, FreezeSubscriptionOrder(user.Id, paid.TradeNo, receipt.SubscriptionIDs, true))
				assert.Error(t, FreezeSubscriptionOrder(buyer.Id, paid.TradeNo, []int{receipt.SubscriptionIDs[0], old.Id}, true))
				if !receipt.FreezePolicy.Allowed {
					assert.Error(t, FreezeSubscriptionOrder(buyer.Id, paid.TradeNo, receipt.SubscriptionIDs, false))
					require.NoError(t, db.Model(&buyer).UpdateColumn("freeze_cards", 1).Error)
					assert.Error(t, FreezeSubscriptionOrder(buyer.Id, paid.TradeNo, receipt.SubscriptionIDs, true))
					unchanged, err := GetSubscriptionOrderReceipt(paid)
					require.NoError(t, err)
					assert.Equal(t, 1, unchanged.FreezeCards)
					assert.Equal(t, &SubscriptionQuickFreeze{MaxQuantity: 1, UseFreezeCard: true}, unchanged.QuickFreeze)
					assert.Len(t, unchanged.SubscriptionIDs, 3)
					require.NoError(t, db.Model(&buyer).UpdateColumn("freeze_cards", 6).Error)
				}
				for range 2 {
					require.NoError(t, FreezeSubscriptionOrder(buyer.Id, paid.TradeNo, receipt.SubscriptionIDs[:2], true))
				}
				remaining, err := GetSubscriptionOrderReceipt(paid)
				require.NoError(t, err)
				assert.Equal(t, receipt.SubscriptionIDs[2:], remaining.SubscriptionIDs)
				if !receipt.FreezePolicy.Allowed {
					assert.Equal(t, 4, remaining.FreezeCards)
				}
				require.NoError(t, db.Model(&UserSubscription{}).Where("id = ?", receipt.SubscriptionIDs[2]).Update("amount_used", 1000).Error)
				exhausted, err := GetSubscriptionOrderReceipt(paid)
				require.NoError(t, err)
				assert.Empty(t, exhausted.SubscriptionIDs)
				assert.Nil(t, exhausted.QuickFreeze)
				assert.Equal(t, 6, exhausted.FreezeCardsGranted)
				tradeNo, err := PurchaseSubscriptionsWithBalance(buyer.Id, p.Id, 2, common.GetPointer(0.8))
				require.NoError(t, err)
				balance := GetSubscriptionOrderByTradeNo(tradeNo)
				require.NotNil(t, balance)
				assert.Equal(t, 1.6, balance.Money)
				assert.Equal(t, 2, balance.Quantity)
				assert.Equal(t, SubscriptionSalesCounts{Sold: 5}, salesFor(p))
				var copies int64
				require.NoError(t, db.Model(&UserSubscription{}).Where("subscription_order_id = ?", balance.Id).Count(&copies).Error)
				assert.EqualValues(t, 2, copies)
				require.NoError(t, db.First(&buyer, buyer.Id).Error)
				assert.Equal(t, 4200000, buyer.Quota)
				p = newPlan(0)
				require.NoError(t, db.Model(p).Update("max_purchase_per_user", 3).Error)
				for _, quantity := range []int{-1, 0, 2, MaxSubscriptionOrderQuantity + 1} {
					_, err := PurchaseSubscriptionsWithBalance(buyer.Id, p.Id, quantity, nil)
					assert.Error(t, err)
				}
				assert.Empty(t, salesFor(p))
			})
			t.Run("subscription_order_history", func(t *testing.T) {
				previousUnit := common.QuotaPerUnit
				common.QuotaPerUnit = 500_000
				t.Cleanup(func() { common.QuotaPerUnit = previousUnit })
				p := newPlan(0)
				p.Title, p.PriceCNY, p.TotalAmount = "Original plan", 39.2, 140_000_000
				require.NoError(t, db.Save(p).Error)
				pair := newOrder(p, PaymentProviderHupijiao, "pair")
				pair.Quantity, pair.Money = 2, 78.4
				single := newOrder(p, PaymentProviderHupijiao, "single")
				single.Money = 39.2
				for _, order := range []*SubscriptionOrder{pair, single} {
					require.NoError(t, order.Insert())
					require.NoError(t, CompleteHupijiaoSubscriptionOrder(order.TradeNo, order.Money, "paid"))
				}
				// The order must still describe the original purchase after catalog changes.
				require.NoError(t, db.Model(p).Updates(map[string]any{"title": "Revised plan", "total_amount": 0}).Error)
				legacy := newOrder(p, PaymentProviderEpay, "legacy")
				require.NoError(t, db.Create(legacy).Error)
				records := BuildTopUpRecords([]*TopUp{
					GetTopUpByTradeNo(pair.TradeNo), GetTopUpByTradeNo(single.TradeNo),
					{TradeNo: legacy.TradeNo}, {TradeNo: "recharge", Amount: 10, Money: 78.4},
				})
				require.Len(t, records, 4)
				assert.Equal(t, "subscription", records[0].OrderType)
				assert.Equal(t, "Original plan", records[0].OrderTitle)
				assert.Equal(t, 2, records[0].SubscriptionQuantity)
				assert.Equal(t, common.GetPointer(280.0), records[0].SubscriptionUnitAmount)
				assert.Equal(t, 560.0, records[0].Amount)
				assert.Equal(t, 78.4, records[0].Money)
				assert.Equal(t, "CNY", records[0].PaymentCurrency)
				assert.Equal(t, 1, records[1].SubscriptionQuantity)
				assert.Equal(t, 280.0, records[1].Amount)
				assert.Equal(t, 39.2, records[1].Money)
				assert.Equal(t, "Revised plan", records[2].OrderTitle)
				assert.Equal(t, common.GetPointer(0.0), records[2].SubscriptionUnitAmount)
				assert.Zero(t, records[3].SubscriptionQuantity)
				assert.Nil(t, records[3].SubscriptionUnitAmount)
				assert.Equal(t, 10.0, records[3].Amount)
			})
			t.Run("quick_freeze_requires_usable_prior_copy", func(t *testing.T) {
				buyer := User{Username: "prompt-buyer", AffCode: "prompt-buyer", Quota: 5000000, Group: "default"}
				require.NoError(t, db.Create(&buyer).Error)
				p := newPlan(0)
				require.NoError(t, db.Model(p).Update("freeze_cards", 1).Error)
				now := common.GetTimestamp()
				// The same title on a different plan and another user's grant must not qualify.
				require.NoError(t, db.Create(&[]UserSubscription{
					{UserId: buyer.Id, PlanId: newPlan(0).Id, Status: "active", EndTime: now + 3600},
					{UserId: user.Id, PlanId: p.Id, Status: "active", EndTime: now + 3600},
				}).Error)
				buy := func(quantity int) *SubscriptionOrder {
					t.Helper()
					tradeNo, err := PurchaseSubscriptionsWithBalance(buyer.Id, p.Id, quantity, nil)
					require.NoError(t, err)
					return GetSubscriptionOrderByTradeNo(tradeNo)
				}
				read := func(order *SubscriptionOrder) *SubscriptionOrderReceipt {
					t.Helper()
					receipt, err := GetSubscriptionOrderReceipt(order)
					require.NoError(t, err)
					return receipt
				}
				first := buy(2)
				assert.Nil(t, read(first).QuickFreeze)
				single := buy(1)
				assert.Nil(t, read(single).QuickFreeze)
				repeat := buy(2)
				assert.Nil(t, read(first).QuickFreeze, "a later order cannot turn a first purchase into a repeat")
				require.NoError(t, db.Model(&UserSubscription{}).Where("subscription_order_id = ?", first.Id).Update("amount_used", 1000).Error)
				for _, tc := range []struct {
					status    string
					end, used int64
					prompt    bool
				}{
					{"active", now + 3600, 999, true},
					{"active", now + 3600, 1000, false},
					{"active", now - 1, 0, false},
					{"frozen", now + 3600, 0, false},
					{"cancelled", now + 3600, 0, false},
					{"active", now + 3600, 0, true},
				} {
					require.NoError(t, db.Model(&UserSubscription{}).Where("subscription_order_id = ?", single.Id).Updates(map[string]any{
						"status": tc.status, "end_time": tc.end, "amount_used": tc.used,
					}).Error)
					assert.Equal(t, tc.prompt, read(repeat).QuickFreeze != nil, "%+v", tc)
				}
				require.NoError(t, db.Model(&UserSubscription{}).Where("subscription_order_id = ?", repeat.Id).Update("status", "frozen").Error)
				assert.Nil(t, read(repeat).QuickFreeze)
				require.NoError(t, db.Model(p).Update("freeze_cards", 0).Error)
				assert.Nil(t, read(buy(2)).QuickFreeze, "cards left in the wallet do not count as a gift on this order")
			})
			t.Run("paid_units_must_match_checkout", func(t *testing.T) {
				p := newPlan(3)
				order := newOrder(p, PaymentProviderCreem, "units")
				order.Quantity, order.Money = 3, 3
				require.NoError(t, order.Insert())
				require.Error(t, CompleteSubscriptionOrder(order.TradeNo, "paid", PaymentProviderCreem, "", 1))
				assert.Equal(t, SubscriptionSalesCounts{Reserved: 3}, salesFor(p))
				require.NoError(t, CompleteSubscriptionOrder(order.TradeNo, "paid", PaymentProviderCreem, "", 3))
				assert.Equal(t, SubscriptionSalesCounts{Sold: 3}, salesFor(p))
			})
			t.Run("batch_checkout_at_stock_limit", func(t *testing.T) {
				buyer := User{Username: "batch-buyer", AffCode: "batch-buyer", Group: "default"}
				require.NoError(t, db.Create(&buyer).Error)
				p := newPlan(MaxSubscriptionOrderQuantity)
				p.FreezeCards, p.PriceCNY = 1, 0.01
				require.NoError(t, db.Save(p).Error)
				order := newOrder(p, SubscriptionPaymentProviderHupijiao, "full-stock")
				order.UserId, order.Quantity, order.Money = buyer.Id, MaxSubscriptionOrderQuantity, 1
				require.NoError(t, order.Insert())
				require.Error(t, CompleteHupijiaoSubscriptionOrder(order.TradeNo, 0.99, ""))
				assert.Equal(t, SubscriptionSalesCounts{Reserved: MaxSubscriptionOrderQuantity}, salesFor(p))
				for range 2 {
					require.NoError(t, CompleteHupijiaoSubscriptionOrder(order.TradeNo, 1, "verified"))
				}
				receipt, err := GetSubscriptionOrderReceipt(GetSubscriptionOrderByTradeNo(order.TradeNo))
				require.NoError(t, err)
				require.Len(t, receipt.SubscriptionIDs, MaxSubscriptionOrderQuantity)
				assert.Nil(t, receipt.QuickFreeze)
				assert.Equal(t, MaxSubscriptionOrderQuantity, receipt.FreezeCards)
				assert.Equal(t, SubscriptionSalesCounts{Sold: MaxSubscriptionOrderQuantity}, salesFor(p))
			})
			t.Run("promotion_order_terms_and_zero_stock", func(t *testing.T) {
				p := newPlan(1)
				p.DiscountRate = common.GetPointer(0.8)
				p.DiscountEndsAt = common.GetTimestamp() + 3600
				p.PriceCNY = 100
				require.NoError(t, db.Save(p).Error)
				quote := p.PurchaseQuote(common.GetTimestamp())
				order := newOrder(p, SubscriptionPaymentProviderHupijiao, "discount")
				order.Money = 80
				order.QuotedPlan = &quote
				require.NoError(t, order.Insert())
				require.NoError(t, db.Model(p).Updates(map[string]any{"title": "edited", "total_amount": 1, "allowed_channel_types": "14"}).Error)
				require.NoError(t, CompleteHupijiaoSubscriptionOrder(order.TradeNo, 80, ""))
				var sub UserSubscription
				require.NoError(t, db.Where("plan_id = ?", p.Id).First(&sub).Error)
				require.EqualValues(t, 1000, sub.AmountTotal)
				snapshot, err := subscriptionPlanFromSnapshot(sub.PlanSnapshot, nil)
				require.NoError(t, err)
				require.Equal(t, 80.0, snapshot.PriceCNY)
				require.Equal(t, "limited plan", snapshot.Title)
				p2 := newPlan(0)
				require.NoError(t, db.Model(p2).Update("limited_sale", true).Error)
				require.ErrorIs(t, newOrder(p2, PaymentProviderEpay, "zero").Insert(), ErrSubscriptionSoldOut)
				require.NoError(t, db.Model(p2).Update("sales_limit", 1).Error)
				require.NoError(t, newOrder(p2, PaymentProviderEpay, "restock").Insert())
			})

			t.Run("reservation_completes_once_and_cancellation_does_not_restock", func(t *testing.T) {
				p := newPlan(1)
				order := newOrder(p, PaymentProviderEpay, "first")
				require.NoError(t, order.Insert())
				assert.ErrorIs(t, newOrder(p, PaymentProviderEpay, "blocked").Insert(), ErrSubscriptionSalesReserved)
				require.NoError(t, CompleteSubscriptionOrder(order.TradeNo, "", PaymentProviderEpay, "alipay"))
				require.NoError(t, CompleteSubscriptionOrder(order.TradeNo, "", PaymentProviderEpay, "alipay"))
				assert.Equal(t, SubscriptionSalesCounts{Sold: 1}, salesFor(p))
				var subs int64
				require.NoError(t, db.Model(&UserSubscription{}).Where("plan_id = ?", p.Id).Count(&subs).Error)
				assert.EqualValues(t, 1, subs)
				require.NoError(t, db.Model(&UserSubscription{}).Where("plan_id = ?", p.Id).Update("status", "cancelled").Error)
				assert.ErrorIs(t, PurchaseSubscriptionWithBalance(user.Id, p.Id), ErrSubscriptionSoldOut)
				var after User
				require.NoError(t, db.First(&after, user.Id).Error)
				assert.Equal(t, user.Quota, after.Quota, "sold-out attempts must not debit the wallet")
			})

			t.Run("closed_orders_release_stock_and_cannot_be_reactivated", func(t *testing.T) {
				for _, provider := range []string{PaymentProviderStripe, PaymentProviderEpay, SubscriptionPaymentProviderHupijiao} {
					p := newPlan(1)
					order := newOrder(p, provider, "timeout")
					require.NoError(t, order.Insert())
					require.NoError(t, ExpireSubscriptionOrder(order.TradeNo, provider))
					assert.Equal(t, SubscriptionSalesCounts{}, salesFor(p))
					require.NoError(t, newOrder(p, provider, "replacement").Insert())
					if provider == SubscriptionPaymentProviderHupijiao {
						assert.ErrorIs(t, CompleteHupijiaoSubscriptionOrder(order.TradeNo, 7, "verified receipt"), ErrSubscriptionPaymentClosed)
					} else {
						assert.ErrorIs(t, CompleteSubscriptionOrder(order.TradeNo, "verified receipt", provider, "alipay"), ErrSubscriptionPaymentClosed)
					}
					assert.Equal(t, SubscriptionSalesCounts{Reserved: 1}, salesFor(p))
					var subscriptions int64
					require.NoError(t, db.Model(&UserSubscription{}).Where("plan_id = ?", p.Id).Count(&subscriptions).Error)
					assert.Zero(t, subscriptions)
				}
			})
			t.Run("thirty_minute_expiry_and_callback_race_never_reopens_order", func(t *testing.T) {
				p := newPlan(1)
				order := newOrder(p, SubscriptionPaymentProviderHupijiao, "thirty-minute-race")
				require.NoError(t, order.Insert())
				now := common.GetTimestamp()
				require.NoError(t, db.Model(order).Update("create_time", now-1800).Error)
				mirror := &TopUp{UserId: user.Id, TradeNo: order.TradeNo, Money: 7, PaymentProvider: order.PaymentProvider, PaymentMethod: "alipay", Status: common.TopUpStatusPending, CreateTime: now - 1800}
				require.NoError(t, db.Create(mirror).Error)
				results := make(chan error, 2)
				start := make(chan struct{})
				go func() { <-start; _, err := ExpirePendingSubscriptionOrders(now-1800, 100); results <- err }()
				go func() {
					<-start
					results <- CompleteHupijiaoSubscriptionOrder(order.TradeNo, 7, "authenticated late receipt")
				}()
				close(start)
				for range 2 {
					err := <-results
					if err != nil {
						require.ErrorIs(t, err, ErrSubscriptionPaymentClosed)
					}
				}
				require.NoError(t, db.First(order, order.Id).Error)
				require.Equal(t, common.TopUpStatusExpired, order.Status)
				require.NoError(t, db.First(mirror, mirror.Id).Error)
				require.Equal(t, common.TopUpStatusExpired, mirror.Status)
				require.Positive(t, mirror.PaymentReceivedAfterClose)
				require.Equal(t, SubscriptionSalesCounts{}, salesFor(p))
				require.NoError(t, newOrder(p, PaymentProviderEpay, "after-timeout").Insert())
				require.ErrorIs(t, CompleteHupijiaoSubscriptionOrder(order.TradeNo, 7, "repeat receipt"), ErrSubscriptionPaymentClosed)
				wallet := &TopUp{UserId: user.Id, TradeNo: fmt.Sprintf("matrix-wallet-expiry-%d", p.Id), Money: 5, PaymentProvider: PaymentProviderHupijiao, Status: common.TopUpStatusPending, CreateTime: now - 1800}
				require.NoError(t, db.Create(wallet).Error)
				_, err := ExpirePendingTopUpOrders(now-1800, 100)
				require.NoError(t, err)
				require.NoError(t, db.First(wallet, wallet.Id).Error)
				require.Equal(t, common.TopUpStatusExpired, wallet.Status)
				require.Equal(t, SubscriptionSalesCounts{Reserved: 1}, salesFor(p))
			})

			t.Run("display_sales_consume_stock_without_creating_orders_and_gifts_do_not", func(t *testing.T) {
				p := newPlan(5)
				require.NoError(t, db.Model(p).Update("display_sold_count", 2).Error)
				_, err := AdminBindSubscription(user.Id, p.Id, "")
				require.NoError(t, err)
				assert.Equal(t, SubscriptionSalesCounts{}, salesFor(p))
				for range 3 {
					require.NoError(t, PurchaseSubscriptionWithBalance(user.Id, p.Id))
				}
				assert.ErrorIs(t, PurchaseSubscriptionWithBalance(user.Id, p.Id), ErrSubscriptionSoldOut)
				assert.ErrorIs(t, newOrder(p, PaymentProviderEpay, "full").Insert(), ErrSubscriptionSoldOut)
				assert.Equal(t, SubscriptionSalesCounts{Sold: 3}, salesFor(p))
			})
			t.Run("unlimited_stays_unlimited_and_lower_caps_protect_existing_orders", func(t *testing.T) {
				p := newPlan(0)
				require.NoError(t, db.Model(p).Update("display_sold_count", 999).Error)
				require.NoError(t, newOrder(p, PaymentProviderEpay, "one").Insert())
				require.NoError(t, newOrder(p, PaymentProviderEpay, "two").Insert())
				assert.Equal(t, SubscriptionSalesCounts{Reserved: 2}, salesFor(p))
				assert.Error(t, db.Transaction(func(tx *gorm.DB) error { return ValidateSubscriptionSalesLimitTx(tx, p.Id, 1000, 999) }))
				require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
					if err := ValidateSubscriptionSalesLimitTx(tx, p.Id, 1001, 999); err != nil {
						return err
					}
					return tx.Model(p).Update("sales_limit", 1001).Error
				}))
				assert.ErrorIs(t, newOrder(p, PaymentProviderEpay, "three").Insert(), ErrSubscriptionSalesReserved)
			})
			t.Run("balance_and_external_checkout_compete_for_last_place", func(t *testing.T) {
				p := newPlan(3)
				require.NoError(t, db.Model(p).Update("display_sold_count", 2).Error)
				var before User
				require.NoError(t, db.First(&before, user.Id).Error)
				var results [2]error
				start := make(chan struct{})
				var wg sync.WaitGroup
				wg.Add(2)
				go func() { defer wg.Done(); <-start; results[0] = PurchaseSubscriptionWithBalance(user.Id, p.Id) }()
				go func() { defer wg.Done(); <-start; results[1] = newOrder(p, PaymentProviderEpay, "concurrent").Insert() }()
				close(start)
				wg.Wait()
				successful := 0
				for _, err := range results {
					if err == nil {
						successful++
					} else {
						assert.True(t, err == ErrSubscriptionSoldOut || err == ErrSubscriptionSalesReserved, "unexpected error: %v", err)
					}
				}
				assert.Equal(t, 1, successful)
				counts := salesFor(p)
				assert.EqualValues(t, 1, counts.Sold+counts.Reserved)
				var after User
				require.NoError(t, db.First(&after, user.Id).Error)
				expectedQuota := before.Quota
				if results[0] == nil {
					expectedQuota -= int(common.QuotaPerUnit)
				}
				assert.Equal(t, expectedQuota, after.Quota)
			})
			t.Run("display_sales_edit_and_checkout_share_the_same_last_place", func(t *testing.T) {
				p := newPlan(3)
				require.NoError(t, db.Model(p).Update("display_sold_count", 1).Error)
				require.NoError(t, newOrder(p, PaymentProviderEpay, "first").Insert())
				var results [2]error
				start := make(chan struct{})
				var wg sync.WaitGroup
				wg.Go(func() {
					<-start
					results[0] = db.Transaction(func(tx *gorm.DB) error {
						if err := ValidateSubscriptionSalesLimitTx(tx, p.Id, 3, 2); err != nil {
							return err
						}
						return tx.Model(p).Update("display_sold_count", 2).Error
					})
				})
				wg.Go(func() { <-start; results[1] = newOrder(p, PaymentProviderEpay, "last").Insert() })
				close(start)
				wg.Wait()
				accepted := 0
				for _, err := range results {
					if err == nil {
						accepted++
					} else {
						assert.True(t, errors.Is(err, ErrSubscriptionSalesReserved) || errors.Is(err, ErrSubscriptionSalesLimitTooLow), "unexpected error: %v", err)
					}
				}
				assert.Equal(t, 1, accepted)
				require.NoError(t, db.First(p, p.Id).Error)
				counts := salesFor(p)
				assert.EqualValues(t, 3, counts.Sold+counts.Reserved+p.DisplaySoldCount)
			})
		})
	}
}

// The reservation schema immediately before group-specific pricing.
type preGroupSubscriptionReservation struct {
	Id                 int
	RequestId          string `gorm:"type:varchar(64);uniqueIndex"`
	UserId             int    `gorm:"index"`
	UserSubscriptionId int    `gorm:"index"`
	PreConsumed        int64  `gorm:"type:bigint;not null;default:0"`
	BillingRatio       *float64
	Status             string `gorm:"type:varchar(32);index"`
	CreatedAt          int64  `gorm:"bigint"`
	UpdatedAt          int64  `gorm:"bigint;index"`
}

func (preGroupSubscriptionReservation) TableName() string { return "subscription_pre_consume_records" }

func TestSubscriptionReservationPricingMigration(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			dsn := "local"
			if dialect == "mysql" {
				dsn = os.Getenv("TEST_MYSQL_DSN")
			}
			if dialect == "postgres" {
				dsn = os.Getenv("TEST_POSTGRES_DSN")
			}
			if dsn == "" {
				t.Skip("test database DSN is not configured")
			}
			oldPath := common.SQLitePath
			common.SQLitePath = filepath.Join(t.TempDir(), "reservations.db")
			t.Cleanup(func() { common.SQLitePath = oldPath })
			t.Setenv("SUBSCRIPTION_RESERVATION_TEST_DSN", dsn)
			db, _, err := chooseDB("SUBSCRIPTION_RESERVATION_TEST_DSN", false)
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			for _, upgrade := range []bool{false, true} {
				t.Run(fmt.Sprintf("upgrade=%t", upgrade), func(t *testing.T) {
					require.False(t, db.Migrator().HasTable(&SubscriptionPreConsumeRecord{}), "use an isolated database")
					t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(&SubscriptionPreConsumeRecord{})) })
					if upgrade {
						require.NoError(t, db.AutoMigrate(&preGroupSubscriptionReservation{}))
						require.NoError(t, db.Create(&preGroupSubscriptionReservation{RequestId: "legacy-reservation", UserId: 1, UserSubscriptionId: 2, PreConsumed: 123, BillingRatio: common.GetPointer(1.0), Status: "consumed"}).Error)
					}
					for pass := range 2 {
						require.NoError(t, db.AutoMigrate(&SubscriptionPreConsumeRecord{}))
						if upgrade {
							var old SubscriptionPreConsumeRecord
							require.NoError(t, db.Where("request_id = ?", "legacy-reservation").First(&old).Error)
							require.EqualValues(t, 123, old.PreConsumed)
							require.Equal(t, 1.0, *old.BillingRatio)
							require.Empty(t, old.GroupRates)
						}
						if pass == 0 {
							record := SubscriptionPreConsumeRecord{RequestId: "new-zero-price", BillingRatio: common.GetPointer(0.0), UsingGroup: "group-any-name", GroupBillingRule: "wallet", GroupRates: map[string]float64{"group-any-name": 0, "another-group": 1.6}, PurchaseUnitValue: common.GetPointer(0.25), PurchaseBalanceUnitPrice: common.GetPointer(1.0), Status: "consumed"}
							require.NoError(t, db.Create(&record).Error)
						}
						var got SubscriptionPreConsumeRecord
						require.NoError(t, db.Where("request_id = ?", "new-zero-price").First(&got).Error)
						require.Equal(t, map[string]float64{"group-any-name": 0, "another-group": 1.6}, got.GroupRates)
						require.NotNil(t, got.BillingRatio)
						require.Zero(t, *got.BillingRatio)
						require.Equal(t, "wallet", got.GroupBillingRule)
						require.Equal(t, 0.25, *got.PurchaseUnitValue)
						require.Error(t, db.Create(&SubscriptionPreConsumeRecord{RequestId: "new-zero-price"}).Error, "request id uniqueness survives migration")
					}
				})
			}
		})
	}
}

func TestSubscriptionRemainderDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			dsn := map[string]string{"sqlite": "local", "mysql": os.Getenv("TEST_MYSQL_DSN"), "postgres": os.Getenv("TEST_POSTGRES_DSN")}[dialect]
			if dsn == "" {
				t.Skip("isolated test database not configured")
			}
			oldPath, oldDB, oldLog := common.SQLitePath, DB, LOG_DB
			oldMainType, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
			oldUnit := common.QuotaPerUnit
			common.SQLitePath = filepath.Join(t.TempDir(), "remainder.db")
			common.QuotaPerUnit = 500_000
			t.Cleanup(func() {
				common.SQLitePath, DB, LOG_DB = oldPath, oldDB, oldLog
				common.QuotaPerUnit = oldUnit
				common.SetDatabaseTypes(oldMainType, oldLogType)
				initCol()
			})
			t.Setenv("REMAINDER_TEST_DSN", dsn)
			db, kind, err := chooseDB("REMAINDER_TEST_DSN", false)
			require.NoError(t, err)
			require.Equal(t, dialect, string(kind))
			DB, LOG_DB = db, db
			common.SetDatabaseTypes(kind, kind)
			initCol()
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			sqlDB.SetMaxOpenConns(4)
			versionSQL := "SELECT version()"
			if dialect == "sqlite" {
				versionSQL = "SELECT sqlite_version()"
				sqlDB.SetMaxOpenConns(1)
			}
			var version string
			require.NoError(t, db.Raw(versionSQL).Scan(&version).Error)
			t.Logf("%s version: %s", dialect, version)
			tables := []any{&User{}, &UserSubscription{}, &SubscriptionPreConsumeRecord{}, &Log{}, &SubscriptionRemainderCredit{}}
			for _, table := range tables {
				require.False(t, db.Migrator().HasTable(table), "use a fresh, isolated test database")
			}
			useUserCacheMiniRedis(t)
			now := GetDBTimestamp()
			for _, upgrade := range []bool{false, true} {
				t.Run(fmt.Sprintf("upgrade=%t", upgrade), func(t *testing.T) {
					t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(tables...)) })
					if upgrade {
						// The previous schema differs only by the absence of the receipt table.
						require.NoError(t, db.AutoMigrate(tables[:4]...))
						require.NoError(t, db.Create(&SubscriptionPreConsumeRecord{RequestId: "old", Status: "consumed", PreConsumed: 123}).Error)
					}
					for range 2 {
						require.NoError(t, db.AutoMigrate(tables...))
					}
					assert.True(t, db.Migrator().HasIndex(&SubscriptionRemainderCredit{}, "LogPending"))
					if !upgrade {
						return
					}
					var old SubscriptionPreConsumeRecord
					require.NoError(t, db.Where("request_id = ?", "old").First(&old).Error)
					assert.EqualValues(t, 123, old.PreConsumed)
					require.Error(t, db.Create(&SubscriptionPreConsumeRecord{RequestId: "old"}).Error)
					user := createReserveTestUser(t, 37)
					require.NoError(t, populateUserCache(user))
					newSub := func(total, used int64, status string) UserSubscription {
						return UserSubscription{UserId: user.Id, AmountTotal: total, AmountUsed: used, StartTime: now - 60, EndTime: now + 3600, Status: status}
					}
					subs := []UserSubscription{
						newSub(5_000_000, 4_975_000, "active"),   // 99.5%, exactly five cents
						newSub(5_000_000, 4_974_999, "active"),   // still rounds to 99%
						newSub(20_000_000, 19_950_000, "active"), // no sweeping ten cents or more
						newSub(50_000, 49_999, "active"),         // single point
						newSub(50_000, 50_000, "active"),
						newSub(0, 10_000, "active"),
						newSub(50_000, 49_999, "frozen"),
						newSub(50_000, 49_999, "cancelled"),
						newSub(50_000, 49_999, "active"),
						newSub(50_000, 49_999, "active"),
					}
					subs[8].EndTime, subs[9].NextResetTime = now-1, now-1
					require.NoError(t, db.Create(&subs).Error)
					var group sync.WaitGroup
					for range 2 {
						group.Go(func() { assert.NoError(t, ProcessSubscriptionRemainders(1)) })
					}
					group.Wait()
					assert.Equal(t, 25_038, getUserQuotaFromDB(t, user.Id))
					cache, err := cacheGetUserBase(user.Id)
					require.NoError(t, err)
					assert.Equal(t, 25_038, cache.Quota)
					for i, sub := range subs {
						want := sub.AmountUsed
						if i == 0 || i == 3 {
							want = sub.AmountTotal
						}
						require.NoError(t, db.First(&sub, sub.Id).Error)
						assert.Equal(t, want, sub.AmountUsed, "subscription %d", i)
					}
					logs, n, err := GetUserLogs(user.Id, LogFilter{Type: LogTypeSystem}, 0, 10)
					require.NoError(t, err)
					assert.EqualValues(t, 2, n)
					require.Len(t, logs, 2)
					assert.NotEqual(t, logs[0].RequestId, logs[1].RequestId)

					// When a balance cannot be increased, the subscription must keep all its points.
					tail := newSub(50_000, 49_990, "active")
					require.NoError(t, db.Create(&tail).Error)
					require.NoError(t, db.Model(&user).Update("quota", common.MaxWalletQuota).Error)
					require.ErrorIs(t, ProcessSubscriptionRemainders(2), ErrTopUpQuotaLimitExceeded)
					require.NoError(t, db.First(&tail, tail.Id).Error)
					assert.EqualValues(t, 49_990, tail.AmountUsed)
					assert.Equal(t, common.MaxWalletQuota, getUserQuotaFromDB(t, user.Id))
					require.NoError(t, db.Model(&user).Update("quota", 25_038).Error)

					// A failed independent log write is retried without replaying the transfer.
					separate, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
					require.NoError(t, err)
					logConn, err := separate.DB()
					require.NoError(t, err)
					logConn.SetMaxOpenConns(1)
					LOG_DB = separate
					common.SetLogDatabaseType(common.DatabaseTypeSQLite)
					t.Cleanup(func() { LOG_DB = db; common.SetLogDatabaseType(kind); require.NoError(t, logConn.Close()) })
					require.Error(t, ProcessSubscriptionRemainders(2), "log database not yet migrated")
					assert.Equal(t, 25_048, getUserQuotaFromDB(t, user.Id))
					require.NoError(t, separate.AutoMigrate(&Log{}))
					require.NoError(t, ProcessSubscriptionRemainders(2))
					require.NoError(t, db.Model(&SubscriptionRemainderCredit{}).Where("user_subscription_id = ?", tail.Id).Update("log_pending", true).Error)
					require.NoError(t, ProcessSubscriptionRemainders(2))
					_, n, err = GetUserLogs(user.Id, LogFilter{Type: LogTypeSystem}, 0, 10)
					require.NoError(t, err)
					assert.EqualValues(t, 1, n)
					assert.Equal(t, 25_048, getUserQuotaFromDB(t, user.Id))
				})
			}
		})
	}
}
