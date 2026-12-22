package model

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestFinanceDatabaseMatrix(t *testing.T) {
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
			db, err := gorm.Open(driver, &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: "finance_test_"}})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			if dialect == "sqlite" {
				sqlDB.SetMaxOpenConns(1)
			}
			previousDB, previousType := DB, common.MainDatabaseType()
			DB = db
			common.SetMainDatabaseType(common.DatabaseType(dialect))
			models := []any{&FinanceEntry{}, &FinanceAudit{}, &FinanceRule{}, &FinancePeriod{}, &FinanceState{}, &FinanceAttachment{}, &FinanceCategory{}, &TopUp{}, &SubscriptionOrder{}}
			t.Cleanup(func() {
				assert.NoError(t, db.Migrator().DropTable(append(models, &financeChainReceipt{})...))
				DB = previousDB
				common.SetMainDatabaseType(previousType)
				assert.NoError(t, sqlDB.Close())
			})
			versionQuery := "SELECT version()"
			if dialect == "sqlite" {
				versionQuery = "SELECT sqlite_version()"
			}
			var version string
			require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
			t.Log("database version:", version)
			// An upgrade starts with released payment tables and preserves their data and unique keys.
			require.NoError(t, db.AutoMigrate(&TopUp{}, &SubscriptionOrder{}))
			paid, err := time.ParseInLocation("2006-01-02 15:04", "2026-11-01 00:00", financeZone)
			require.NoError(t, err)
			require.NoError(t, db.Create(&TopUp{TradeNo: "old-payment", Money: 10, Amount: 999999, PaymentMethod: "alipay", PaymentProvider: PaymentProviderHupijiao, CompleteTime: paid.Unix(), Status: common.TopUpStatusSuccess}).Error)
			for range 2 {
				require.NoError(t, db.AutoMigrate(models...))
			}
			require.Error(t, db.Create(&TopUp{TradeNo: "old-payment"}).Error)
			for _, order := range []TopUp{
				{TradeNo: "free-access", Money: 0, PaymentMethod: "virtual", PaymentProvider: "telegram_access", CompleteTime: paid.Unix() + 1, Status: common.TopUpStatusSuccess},
				{TradeNo: "prior-month", Money: 100, PaymentMethod: "alipay", PaymentProvider: PaymentProviderHupijiao, CompleteTime: paid.Unix() - 1, Status: common.TopUpStatusSuccess},
				{TradeNo: "mirror", Money: 20, PaymentMethod: "alipay", PaymentProvider: PaymentProviderHupijiao, CompleteTime: paid.Unix() + 1, Status: common.TopUpStatusSuccess},
				{TradeNo: "balance-mirror", Money: 40, PaymentMethod: "balance", PaymentProvider: PaymentProviderBalance, CompleteTime: paid.Unix() + 1, Status: common.TopUpStatusSuccess},
				{TradeNo: "small", Money: 0.83, PaymentMethod: "alipay", PaymentProvider: PaymentProviderHupijiao, CompleteTime: paid.Unix() + 1, Status: common.TopUpStatusSuccess},
				{TradeNo: "small2", Money: 0.84, PaymentMethod: "alipay", PaymentProvider: PaymentProviderHupijiao, CompleteTime: paid.Unix() + 1, Status: common.TopUpStatusSuccess},
				{TradeNo: "unpaid", Money: 100, PaymentMethod: "alipay", CompleteTime: paid.Unix() + 1, Status: common.TopUpStatusPending},
			} {
				require.NoError(t, db.Create(&order).Error)
			}
			for _, order := range []SubscriptionOrder{
				{TradeNo: "mirror", Money: 20, PaymentMethod: "alipay", PaymentProvider: PaymentProviderHupijiao, CompleteTime: paid.Unix() + 1, Status: common.TopUpStatusSuccess},
				{TradeNo: "balance-mirror", Money: 40, PaymentMethod: "balance", PaymentProvider: PaymentProviderBalance, CompleteTime: paid.Unix() + 1, Status: common.TopUpStatusSuccess},
			} {
				require.NoError(t, db.Create(&order).Error)
			}
			added, err := SyncFinanceIncome(1)
			require.NoError(t, err)
			assert.Equal(t, 4, added)
			added, err = SyncFinanceIncome(1)
			require.NoError(t, err)
			assert.Zero(t, added)
			externalAdded, err := RecordSub2FinancePayment("sub2-order", "gateway-trade", "topup", 10000, paid.Unix()+2)
			require.NoError(t, err)
			assert.True(t, externalAdded)
			externalAdded, err = RecordSub2FinancePayment("sub2-order", "gateway-trade", "topup", 10000, paid.Unix()+2)
			require.NoError(t, err)
			assert.False(t, externalAdded)
			_, err = RecordSub2FinancePayment("sub2-order", "gateway-trade", "topup", 10001, paid.Unix()+2)
			require.Error(t, err)
			_, err = RecordSub2FinancePayment("sub2-order", "different-trade", "topup", 10000, paid.Unix()+2)
			require.Error(t, err)
			_, err = RecordSub2FinancePayment("sub2-order", "gateway-trade", "subscription", 10000, paid.Unix()+2)
			require.Error(t, err)
			_, err = RecordSub2FinancePayment("other-order", "gateway-trade", "topup", 10000, paid.Unix()+2)
			require.Error(t, err, "one gateway receipt must not be counted twice")
			for _, invalid := range []int64{-1, 0, financeMaxCents + 1} {
				_, err = RecordSub2FinancePayment("invalid", "invalid", "topup", invalid, paid.Unix()+2)
				require.Error(t, err)
			}
			_, err = RecordSub2FinancePayment("invalid", "invalid", "topup", 100, paid.Unix()-1)
			require.Error(t, err, "payment predates start of ledger in Beijing")
			_, err = RecordSub2FinancePayment("invalid", "invalid", "topup", 100, time.Now().Add(time.Hour).Unix())
			require.Error(t, err)
			report, err := GetFinanceReport("2026-11", "2026-11")
			require.NoError(t, err)
			assert.Equal(t, int64(13167), report.Summary.GrossIncomeCents)
			assert.Equal(t, int64(79), report.Summary.FeeCents) // Per-payment rounding plus the Sub2API receipt.
			assert.Equal(t, int64(13088), report.Summary.NetIncomeCents)
			var externalEntry FinanceEntry
			require.NoError(t, db.Where("source_ref = ?", "sub2api:sub2-order").First(&externalEntry).Error)
			assert.Equal(t, "sub2api_hupijiao", externalEntry.Provider)
			assert.Zero(t, externalEntry.UserID, "the receipt does not belong to a New API wallet")
			var receiptCopies int64
			require.NoError(t, db.Model(&FinanceAudit{}).Where("entry_id = ?", externalEntry.ID).Count(&receiptCopies).Error)
			assert.Zero(t, receiptCopies, "the ledger entry is sufficient for receipt delivery")
			require.Error(t, ReconcileFinanceEntry(externalEntry.ID, 1, externalEntry.Version, 9999, 6, "2026-11-02", "cannot change principal"))
			require.NoError(t, ReconcileFinanceEntry(externalEntry.ID, 1, externalEntry.Version, 10000, 6, "2026-11-02", "bank statement adjustment"))
			externalAdded, err = RecordSub2FinancePayment("sub2-order", "gateway-trade", "topup", 10000, paid.Unix()+2)
			require.NoError(t, err)
			assert.False(t, externalAdded, "delivery retry after manual reconciliation must not overwrite or reject the corrected ledger entry")
			require.NoError(t, db.First(&externalEntry, externalEntry.ID).Error)
			require.EqualValues(t, 10000, externalEntry.AmountCents)
			require.True(t, externalEntry.FeeConfirmed)
			require.EqualValues(t, 6, *externalEntry.FeeCents)
			require.Equal(t, "2026-11-02", externalEntry.Date)
			require.NoError(t, SaveFinanceCategory(0, 1, "财务软件", true))
			var custom FinanceCategory
			require.NoError(t, db.Where("name = ?", "财务软件").First(&custom).Error)
			customInput := FinanceInput{Kind: "expense", Month: "2026-11", Date: "2026-11-02", AmountCents: 100, Category: custom.Code, Counterparty: "software", Payer: "西强", RequestID: "custom-expense"}
			customEntry, err := SaveFinanceEntry(0, 1, customInput)
			require.NoError(t, err)
			require.NoError(t, SaveFinanceCategory(custom.ID, 1, "财务工具", false))
			customInput.RequestID = "disabled-category"
			_, err = SaveFinanceEntry(0, 1, customInput)
			require.Error(t, err)
			require.NoError(t, db.First(customEntry, customEntry.ID).Error)
			assert.Equal(t, custom.Code, customEntry.Category)
			customInput.Category = "other"
			customInput.Payer = "第三人"
			_, err = SaveFinanceEntry(0, 1, customInput)
			require.Error(t, err)
			var categoryCount int64
			require.NoError(t, db.Model(&FinanceCategory{}).Count(&categoryCount).Error)
			assert.Equal(t, int64(9), categoryCount)
			var payment FinanceEntry
			require.NoError(t, db.Where("source_ref = ?", "old-payment").First(&payment).Error)
			require.Error(t, VoidFinanceEntry(payment.ID, 1, payment.Version, "test"))
			require.NoError(t, ReconcileFinanceEntry(payment.ID, 1, payment.Version, 1000, 6, "2026-11-01", "statement"))
			require.Error(t, ReconcileFinanceEntry(payment.ID, 1, payment.Version, 1000, 6, "2026-11-01", "stale"))
			zero := int64(0)
			receipt, err := SaveFinanceEntry(0, 1, FinanceInput{Kind: "income", Month: "2026-11", Date: "2026-11-02", AmountCents: 1000, FeeCents: &zero, Method: "wechat_offline", Note: "offline receipt", RequestID: "receipt", SourceRef: "wx-unique"})
			require.NoError(t, err)
			_, err = SaveFinanceEntry(0, 1, FinanceInput{Kind: "income", Month: "2026-11", Date: "2026-11-02", AmountCents: 1000, FeeCents: &zero, Method: "wechat_offline", Note: "offline receipt", RequestID: "receipt2", SourceRef: "wx-unique"})
			require.Error(t, err)
			in := FinanceInput{Kind: "expense", Month: "2026-11", Date: "2026-11-02", AmountCents: 1000, Category: "upstream_credit", Counterparty: "supplier", Payer: "国良", RequestID: "expense"}
			expense, err := SaveFinanceEntry(0, 1, in)
			require.NoError(t, err)
			retry, err := SaveFinanceEntry(0, 1, in)
			require.NoError(t, err)
			assert.Equal(t, expense.ID, retry.ID)
			in.Version, in.Reason, in.AmountCents = expense.Version, "correct amount", 1500
			edited, err := SaveFinanceEntry(expense.ID, 1, in)
			require.NoError(t, err)
			_, err = SaveFinanceEntry(expense.ID, 1, in)
			require.Error(t, err)
			_, err = SaveFinanceEntry(0, 1, FinanceInput{Kind: "customer_refund", Month: "2026-11", Date: "2026-11-03", AmountCents: 1001, RelatedID: receipt.ID, RequestID: "over-refund"})
			require.Error(t, err)
			// Concurrent refunds cannot collectively exceed the original payment.
			var wg sync.WaitGroup
			results := make(chan error, 2)
			for i := range 2 {
				wg.Go(func() {
					_, e := SaveFinanceEntry(0, 1, FinanceInput{Kind: "supplier_refund", Month: "2026-11", Date: "2026-11-03", AmountCents: 1000, RelatedID: expense.ID, RequestID: fmt.Sprintf("refund-%d", i)})
					results <- e
				})
			}
			wg.Wait()
			close(results)
			successes := 0
			for e := range results {
				if e == nil {
					successes++
				}
			}
			assert.Equal(t, 1, successes)
			require.Error(t, VoidFinanceEntry(expense.ID, 1, edited.Version, "has refund"))
			history := []FinanceInput{{Kind: "historical_income", Month: "2026-10", AmountCents: 527000, SourceRef: "sheet1:income:oct"}, {Kind: "expense", Month: "2026-10", AmountCents: 67207, Category: "other", Counterparty: "historical supplier", Payer: "国良", SourceRef: "sheet1:gl"}}
			preview, err := PreviewFinanceImport(history)
			require.NoError(t, err)
			require.Zero(t, preview.Errors)
			added, err = CommitFinanceImport(history, preview.Hash, 1)
			require.NoError(t, err)
			assert.Equal(t, 2, added)
			preview, err = PreviewFinanceImport(history)
			require.NoError(t, err)
			assert.Equal(t, 2, preview.Duplicates)
			added, err = CommitFinanceImport(history, preview.Hash, 1)
			require.NoError(t, err)
			assert.Zero(t, added)
			history[0].AmountCents++
			bad, err := PreviewFinanceImport(history)
			require.NoError(t, err)
			assert.Equal(t, 1, bad.Errors)
			_, err = CommitFinanceImport(history, preview.Hash, 1)
			require.Error(t, err)
			report, err = GetFinanceReport("2026-10", "2026-10")
			require.NoError(t, err)
			assert.True(t, report.Summary.HistoricalNet)
			assert.Equal(t, int64(459793), report.Summary.BalanceCents)
			assert.Zero(t, report.Summary.FeeCents)
			require.NoError(t, SetFinancePeriod("2026-10", true, 1, "confirmed history"))
			_, err = SaveFinanceEntry(0, 1, FinanceInput{Kind: "expense", Month: "2026-10", Date: "2026-10-02", AmountCents: 100, Category: "other", Counterparty: "supplier", Payer: "国良", RequestID: "locked"})
			require.Error(t, err)
			require.NoError(t, SetFinancePeriod("2026-10", false, 1, "correction"))
			attachment, err := AddFinanceAttachment(expense.ID, 1, "receipt.pdf", "application/pdf", make([]byte, 100000))
			require.NoError(t, err)
			var saved FinanceAttachment
			require.NoError(t, db.First(&saved, attachment.ID).Error)
			assert.Len(t, saved.Content, 100000)
			var old TopUp
			require.NoError(t, db.Where("trade_no = ?", "old-payment").First(&old).Error)
			assert.Equal(t, float64(10), old.Money)
			assert.Equal(t, int64(999999), old.Amount)
			require.NoError(t, db.AutoMigrate(models...))
			var count int64
			require.NoError(t, db.Model(&FinanceAudit{}).Where("entry_id = ?", expense.ID).Count(&count).Error)
			assert.GreaterOrEqual(t, count, int64(3))

			t.Run("direct Alipay income preserves actual fees and avoids duplicate receipts", func(t *testing.T) {
				before, err := GetFinanceReport("2026-11", "2026-11")
				require.NoError(t, err)
				fee := int64(123)
				input := FinanceInput{Kind: "income", Month: "2026-11", Date: "2026-11-03", AmountCents: 50000, FeeCents: &fee, Method: "alipay_offline", Note: "direct transfer", RequestID: "alipay-receipt", SourceRef: "alipay-direct-unique"}
				receipt, err := SaveFinanceEntry(0, 1, input)
				require.NoError(t, err)
				assert.Equal(t, "alipay_offline", receipt.Method)
				assert.Equal(t, "manual", receipt.Source)
				require.NotNil(t, receipt.FeeCents)
				assert.Equal(t, fee, *receipt.FeeCents)
				assert.True(t, receipt.FeeConfirmed)
				retry, err := SaveFinanceEntry(0, 1, input)
				require.NoError(t, err)
				assert.Equal(t, receipt.ID, retry.ID)
				after, err := GetFinanceReport("2026-11", "2026-11")
				require.NoError(t, err)
				assert.Equal(t, int64(50000), after.Summary.GrossIncomeCents-before.Summary.GrossIncomeCents)
				assert.Equal(t, fee, after.Summary.FeeCents-before.Summary.FeeCents)
				assert.Equal(t, int64(49877), after.Summary.NetIncomeCents-before.Summary.NetIncomeCents)
				input.RequestID = "alipay-duplicate"
				_, err = SaveFinanceEntry(0, 1, input)
				require.Error(t, err)
				input.SourceRef = "mirror"
				_, err = SaveFinanceEntry(0, 1, input)
				require.Error(t, err)
				input.SourceRef = receipt.SourceRef
				input.Version, input.Reason = receipt.Version, "confirm no transfer fee"
				input.FeeCents = &zero
				edited, err := SaveFinanceEntry(receipt.ID, 1, input)
				require.NoError(t, err)
				assert.Equal(t, "alipay_offline", edited.Method)
				require.NotNil(t, edited.FeeCents)
				assert.Zero(t, *edited.FeeCents)
			})
			t.Run("usdt wallet", testFinanceWallet)
			t.Run("concurrent Sub2API receipts", func(t *testing.T) {
				type outcome struct {
					added bool
					err   error
				}
				const copies = 6
				done := make(chan outcome, copies)
				at := paid.AddDate(0, 1, 0)
				for range copies {
					go func() {
						added, err := RecordSub2FinancePayment("concurrent", "same-trade", "topup", 100, at.Unix())
						done <- outcome{added, err}
					}()
				}
				inserts := 0
				for range copies {
					result := <-done
					assert.NoError(t, result.err)
					if result.added {
						inserts++
					}
				}
				require.Equal(t, 1, inserts)
				var e FinanceEntry
				require.NoError(t, db.Where("source_ref = ?", "sub2api:concurrent").First(&e).Error)
				assert.Equal(t, "2026-12-01", e.Date)
				assert.Equal(t, "2026-12", e.Month)
				require.NoError(t, ReconcileFinanceEntry(e.ID, 1, e.Version, 100, 1, e.Date, "confirm fee"))
				// Simulate a closed period without closing the live calendar month.
				require.NoError(t, db.Create(&FinancePeriod{Month: e.Month, Locked: true}).Error)
				_, err := RecordSub2FinancePayment("locked", "locked", "topup", 100, at.Unix())
				require.Error(t, err)
				added, err := RecordSub2FinancePayment("concurrent", "same-trade", "topup", 100, at.Unix())
				require.NoError(t, err)
				require.False(t, added)
				require.NoError(t, db.Model(&FinancePeriod{}).Where("month = ?", e.Month).Update("locked", false).Error)
				added, err = RecordSub2FinancePayment("locked", "locked", "topup", 100, at.Unix())
				require.NoError(t, err)
				require.True(t, added)
			})
		})
	}
}

func TestFinanceManualIncomeRejectsInvalidMethodPeriodAndFee(t *testing.T) {
	zero, excessive := int64(0), int64(1001)
	for _, test := range []struct {
		name, method, month, date string
		fee                       *int64
	}{
		{"unsupported method", "bank", "2026-11", "2026-11-02", &zero},
		{"automatic method", "alipay", "2026-11", "2026-11-02", &zero},
		{"historical period", "alipay_offline", "2026-10", "2026-10-02", &zero},
		{"missing fee", "alipay_offline", "2026-11", "2026-11-02", nil},
		{"excessive fee", "alipay_offline", "2026-11", "2026-11-02", &excessive},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := FinanceInput{Kind: "income", Month: test.month, Date: test.date, Method: test.method, AmountCents: 1000, FeeCents: test.fee, Note: "receipt"}
			require.Error(t, normalizeFinanceInput(&input, false))
		})
	}
}

func TestFinanceCentsRejectsLossyValues(t *testing.T) {
	for _, input := range []string{"0.001", "-1", "NaN", "9999999999999999999"} {
		_, err := FinanceCents(input)
		require.Error(t, err, input)
	}
	got, err := FinanceCents("10.06")
	require.NoError(t, err)
	assert.Equal(t, int64(1006), got)
}

// Test-only writer to exercise archived pre-Hub receipts. No production callback accepts these.
var sub2FinanceIdentifier = regexp.MustCompile("^[a-zA-Z0-9_.-]+$")

// RecordSub2FinancePayment records one income entry for a signed Sub2API receipt.
func RecordSub2FinancePayment(orderID, providerTradeNo, business string, amountCents, paidAt int64) (bool, error) {
	if len(orderID) > 64 || !sub2FinanceIdentifier.MatchString(orderID) ||
		len(providerTradeNo) > 128 || !sub2FinanceIdentifier.MatchString(providerTradeNo) ||
		amountCents <= 0 || amountCents > financeMaxCents || paidAt <= 0 ||
		(business != "topup" && business != "subscription") {
		return false, financeInvalid("Invalid Sub2API payment notification")
	}
	now := time.Now()
	date := time.Unix(paidAt, 0).In(financeZone)
	month := date.Format("2006-01")
	if month < FinanceStartMonth || paidAt > now.Add(5*time.Minute).Unix() {
		return false, financeInvalid("Invalid Sub2API payment date")
	}
	sourceRef := "sub2api:" + orderID
	entryKey := financePaymentKey("sub2api:hupijiao:" + providerTradeNo)
	const provider = "sub2api_hupijiao"
	added := false
	err := financeWrite(func(tx *gorm.DB) error {
		var existing FinanceEntry
		switch err := tx.Where("entry_key = ? OR source_ref = ?", entryKey, sourceRef).Take(&existing).Error; {
		case err == nil:
			// Reconciliation can change the ledger date and fee; a retry must not undo those edits.
			if existing.EntryKey == entryKey && existing.SourceRef == sourceRef &&
				existing.Source == "payment" && existing.Provider == provider &&
				existing.Business == business && existing.AmountCents == amountCents {
				return nil
			}
			return financeInvalid("Sub2API payment reference was already recorded with different data")
		case !errors.Is(err, gorm.ErrRecordNotFound):
			return err
		}
		if err := financeOpen(tx, month); err != nil {
			return err
		}
		var rules []FinanceRule
		if err := tx.Order("effective ASC, id ASC").Find(&rules).Error; err != nil {
			return err
		}
		entry := FinanceEntry{
			EntryKey: entryKey, Kind: "income", Month: month, Date: date.Format("2006-01-02"),
			AmountCents: amountCents, Currency: "CNY", Method: PaymentMethodAlipay, Provider: provider,
			Business: business, Source: "payment", SourceRef: sourceRef, Version: 1,
			Note:      "Sub2API Hupijiao order " + orderID + "; provider trade " + providerTradeNo,
			CreatedAt: now.Unix(), UpdatedAt: now.Unix(),
		}
		entry.estimatePaymentFee(rules)
		if err := tx.Create(&entry).Error; err != nil {
			return err
		}
		added = true
		return nil
	})
	return added, err
}
