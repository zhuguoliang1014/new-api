package model

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type FinanceSummary struct {
	Month               string                       `json:"month"`
	NetIncomeCents      int64                        `json:"net_income_cents"`
	GrossIncomeCents    int64                        `json:"gross_income_cents"`
	FeeCents            int64                        `json:"fee_cents"`
	ExpenseCents        int64                        `json:"expense_cents"`
	CustomerRefundCents int64                        `json:"customer_refund_cents"`
	SupplierRefundCents int64                        `json:"supplier_refund_cents"`
	FeeRefundCents      int64                        `json:"fee_refund_cents"`
	BalanceCents        int64                        `json:"balance_cents"`
	HistoricalNet       bool                         `json:"historical_net"`
	EstimatedFees       int                          `json:"estimated_fees"`
	Unresolved          int                          `json:"unresolved"`
	Count               int                          `json:"count"`
	Categories          map[string]int64             `json:"categories"`
	CNYBalanceCents     int64                        `json:"cny_balance_cents"`
	Wallet              FinanceWalletSummary         `json:"wallet"`
	CryptoBalances      map[string]decimal.Decimal   `json:"crypto_balances"`
	CryptoCash          map[string]FinanceCryptoCash `json:"crypto_cash,omitempty"`
}

type FinanceCryptoCash struct {
	NetIncome decimal.Decimal `json:"net_income"`
	Expense   decimal.Decimal `json:"expense"`
	Surplus   decimal.Decimal `json:"surplus"`
}

type FinanceReport struct {
	Categories []FinanceCategory `json:"categories"`
	Summary    FinanceSummary    `json:"summary"`
	Months     []FinanceSummary  `json:"months"`
	Periods    []FinancePeriod   `json:"periods"`
	Rules      []FinanceRule     `json:"rules"`
	SyncedAt   int64             `json:"synced_at"`
}

type FinanceFilter struct {
	From, To, Kind, Search, Source, Category, Payer string
	IncludeVoided                                   bool
	Page, PageSize                                  int
}

func financeQuery(db *gorm.DB, filter FinanceFilter) *gorm.DB {
	q := db.Model(&FinanceEntry{}).Where("month >= ? AND month <= ?", filter.From, filter.To)
	if !filter.IncludeVoided {
		q = q.Where("voided = ?", false)
	}
	if filter.Kind == "wallet" {
		q = q.Where("(currency IN ? AND wallet_amount <> ?) OR kind = ?", []string{"USDT", "USDC"}, "", "opening_balance")
	} else if filter.Kind == "income" {
		q = q.Where("kind IN ?", []string{"income", "historical_income"})
	} else if filter.Kind == "refunds" {
		q = q.Where("kind IN ?", []string{"customer_refund", "supplier_refund", "fee_refund"})
	} else if filter.Kind != "" {
		q = q.Where("kind = ?", filter.Kind)
	}
	if filter.Source != "" {
		q = q.Where("source = ?", filter.Source)
	}
	if filter.Category != "" {
		q = q.Where("category = ?", filter.Category)
	}
	if filter.Payer != "" {
		q = q.Where("payer = ?", filter.Payer)
	}
	if filter.Search != "" {
		pattern := "%" + filter.Search + "%"
		walletPattern := "%" + financeWalletReference(filter.Search) + "%"
		q = q.Where("(source_ref LIKE ? OR wallet_ref LIKE ? OR counterparty LIKE ? OR note LIKE ? OR payer LIKE ?)", pattern, walletPattern, pattern, pattern, pattern)
	}
	return q
}

func ListFinanceEntries(filter FinanceFilter) ([]FinanceEntry, int64, error) {
	rows := []FinanceEntry{}
	var total int64
	if err := financeQuery(DB, filter).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PageSize < 1 || filter.PageSize > 100 {
		filter.PageSize = 50
	}
	err := financeQuery(DB, filter).Order("month DESC, date DESC, id DESC").Offset((filter.Page - 1) * filter.PageSize).Limit(filter.PageSize).Find(&rows).Error
	return rows, total, err
}

func ExportFinanceEntries(filter FinanceFilter) ([]FinanceEntry, error) {
	rows := []FinanceEntry{}
	err := financeQuery(DB, filter).Order("month DESC, date DESC, id DESC").Limit(50001).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) > 50000 {
		return nil, financeInvalid("Export at most 50000 records; select a shorter period")
	}
	return rows, nil
}

func financeAccumulate(summary *FinanceSummary, row FinanceEntry, walletAmount decimal.Decimal) {
	if row.Voided {
		return
	}
	summary.Count++
	if financeCryptoCurrency(row.Currency) && row.WalletAmount != "" {
		if row.Currency == "USDT" {
			summary.Wallet.accumulate(row, walletAmount)
		}
		// Opening balances and currency exchanges affect wallet balances only.
		if row.Kind == "income" || row.Kind == "expense" {
			if summary.CryptoCash == nil {
				summary.CryptoCash = make(map[string]FinanceCryptoCash)
			}
			cash := summary.CryptoCash[row.Currency]
			if row.Kind == "income" {
				cash.NetIncome = cash.NetIncome.Add(walletAmount)
			} else {
				cash.Expense = cash.Expense.Add(walletAmount)
			}
			cash.Surplus = cash.NetIncome.Sub(cash.Expense)
			summary.CryptoCash[row.Currency] = cash
		}
		return
	}
	if row.Currency != "CNY" || (row.Kind == "income" && row.FeeCents == nil) {
		summary.Unresolved++
		return
	}
	switch row.Kind {
	case "historical_income":
		summary.NetIncomeCents += row.AmountCents
		summary.HistoricalNet = true
	case "income":
		summary.GrossIncomeCents += row.AmountCents
		summary.FeeCents += *row.FeeCents
		summary.NetIncomeCents += row.AmountCents - *row.FeeCents
		if !row.FeeConfirmed {
			summary.EstimatedFees++
		}
	case "expense":
		summary.ExpenseCents += row.AmountCents
		summary.Categories[row.Category] += row.AmountCents
	case "customer_refund":
		summary.CustomerRefundCents += row.AmountCents
	case "supplier_refund":
		summary.SupplierRefundCents += row.AmountCents
	case "fee_refund":
		summary.FeeRefundCents += row.AmountCents
	}
	summary.BalanceCents += financeCNYMovement(row)
}

func financeCNYMovement(row FinanceEntry) int64 {
	switch row.Kind {
	case "income":
		if row.FeeCents != nil {
			return row.AmountCents - *row.FeeCents
		}
	case "historical_income", "supplier_refund", "fee_refund":
		return row.AmountCents
	case "expense", "customer_refund":
		return -row.AmountCents
	}
	return 0
}

func GetFinanceReport(from, to string) (*FinanceReport, error) {
	result := &FinanceReport{Summary: FinanceSummary{Categories: map[string]int64{}}, Months: []FinanceSummary{}, Periods: []FinancePeriod{}, Rules: []FinanceRule{}}
	monthly := map[string]*FinanceSummary{}
	start, _ := time.Parse("2006-01", from)
	end, _ := time.Parse("2006-01", to)
	for month := start; !month.After(end); month = month.AddDate(0, 1, 0) {
		key := month.Format("2006-01")
		monthly[key] = &FinanceSummary{Month: key, Categories: map[string]int64{}}
	}
	// One SELECT snapshot prevents concurrent edits from moving rows between batches.
	rows, err := DB.Model(&FinanceEntry{}).Where("voided = ? AND month <= ?", false, to).Order("month ASC, date ASC, CASE WHEN kind = 'opening_balance' THEN 0 ELSE 1 END ASC, id ASC").Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type endingBalance struct {
		cnyCents int64
		crypto   map[string]decimal.Decimal
	}
	running := endingBalance{crypto: map[string]decimal.Decimal{"USDT": decimal.Zero, "USDC": decimal.Zero}}
	balances := map[string]endingBalance{"": {crypto: maps.Clone(running.crypto)}}
	for rows.Next() {
		var row FinanceEntry
		if err := DB.ScanRows(rows, &row); err != nil {
			return nil, err
		}
		var walletAmount decimal.Decimal
		if row.WalletAmount != "" && financeCryptoCurrency(row.Currency) {
			var err error
			walletAmount, err = decimal.NewFromString(row.WalletAmount)
			if err != nil {
				return nil, err
			}
			running.crypto[row.Currency] = financeWalletBalanceAfter(running.crypto[row.Currency], walletAmount, row.Kind)
		}
		switch {
		case row.Kind == "opening_balance" && row.Currency == "CNY":
			running.cnyCents = row.AmountCents
		case row.Kind == "wallet_exchange":
			running.cnyCents += row.AmountCents
		case row.Currency == "CNY":
			running.cnyCents += financeCNYMovement(row)
		}
		key := row.Month
		if key < from {
			key = ""
		}
		balances[key] = endingBalance{cnyCents: running.cnyCents, crypto: maps.Clone(running.crypto)}
		if summary := monthly[row.Month]; summary != nil {
			financeAccumulate(&result.Summary, row, walletAmount)
			financeAccumulate(summary, row, walletAmount)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	balance := balances[""]
	for month := start; !month.After(end); month = month.AddDate(0, 1, 0) {
		key := month.Format("2006-01")
		if current, ok := balances[key]; ok {
			balance = current
		}
		monthly[key].Wallet.Balance, monthly[key].CNYBalanceCents = balance.crypto["USDT"], balance.cnyCents
		monthly[key].CryptoBalances = balance.crypto
	}
	result.Summary.Wallet.Balance, result.Summary.CNYBalanceCents = balance.crypto["USDT"], balance.cnyCents
	result.Summary.CryptoBalances = balance.crypto
	for month := end; !month.Before(start); month = month.AddDate(0, -1, 0) {
		result.Months = append(result.Months, *monthly[month.Format("2006-01")])
	}
	if err := DB.Where("month >= ? AND month <= ?", from, to).Find(&result.Periods).Error; err != nil {
		return nil, err
	}
	if err := DB.Order("effective DESC, id DESC").Find(&result.Rules).Error; err != nil {
		return nil, err
	}
	var state FinanceState
	if err := DB.First(&state, 1).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	result.SyncedAt = state.SyncedAt
	result.Categories = []FinanceCategory{}
	if err := DB.Order("id ASC").Find(&result.Categories).Error; err != nil {
		return nil, err
	}
	if len(result.Categories) == 0 {
		result.Categories = defaultFinanceCategories()
	}
	return result, nil
}

func financeRate(rules []FinanceRule, method, date string) (int, bool) {
	rate, found := 0, false
	if method == PaymentMethodAlipay {
		rate, found = 60, true
	}
	for _, rule := range rules {
		if rule.Method == method && rule.Effective <= date {
			rate, found = rule.RateBPS, true
		}
	}
	return rate, found
}

// SyncFinanceIncome snapshots successful external payments without changing
// orders, balances, referrals, or user quotas. It is safe to retry.
func SyncFinanceIncome(actor int) (int, error) {
	added := 0
	err := financeWrite(func(tx *gorm.DB) error {
		cutoff, _ := time.ParseInLocation("2006-01", FinanceStartMonth, financeZone)
		var rules []FinanceRule
		if err := tx.Order("effective ASC, id ASC").Find(&rules).Error; err != nil {
			return err
		}
		// Subscriptions are authoritative when mirrored by a TopUp with the same trade number.
		var subscriptions []SubscriptionOrder
		if err := tx.Where("complete_time >= ?", cutoff.Unix()).Find(&subscriptions).Error; err != nil {
			return err
		}
		subByTrade := make(map[string]SubscriptionOrder, len(subscriptions))
		for _, sub := range subscriptions {
			subByTrade[sub.TradeNo] = sub
		}
		var recorded []string
		if err := tx.Model(&FinanceEntry{}).Where("source = ?", "payment").Pluck("source_ref", &recorded).Error; err != nil {
			return err
		}
		seen := make(map[string]bool, len(recorded))
		for _, trade := range recorded {
			seen[trade] = true
		}
		var batch []TopUp
		if err := tx.Where("status = ? AND complete_time >= ?", common.TopUpStatusSuccess, cutoff.Unix()).FindInBatches(&batch, 500, func(_ *gorm.DB, _ int) error {
			trades := make([]string, 0, len(batch))
			for _, topup := range batch {
				trades = append(trades, topup.TradeNo)
			}
			var mirrors []string
			if err := tx.Model(&SubscriptionOrder{}).Where("trade_no IN ?", trades).Pluck("trade_no", &mirrors).Error; err != nil {
				return err
			}
			mirrored := make(map[string]bool, len(mirrors))
			for _, trade := range mirrors {
				mirrored[trade] = true
			}
			var walletIDs []int
			for _, topup := range batch {
				if !mirrored[topup.TradeNo] && topup.PaymentProvider == financeChainUSDTProvider {
					walletIDs = append(walletIDs, topup.Id)
				}
			}
			walletReceipts := map[int]financeChainReceipt{}
			if len(walletIDs) > 0 && tx.Migrator().HasTable(&financeChainReceipt{}) {
				var receipts []financeChainReceipt
				if err := tx.Where("top_up_id IN ? AND disposition = ?", walletIDs, "credited").Find(&receipts).Error; err != nil {
					return err
				}
				for _, receipt := range receipts {
					walletReceipts[receipt.TopUpID] = receipt
				}
			}
			for _, topup := range batch {
				if mirrored[topup.TradeNo] {
					continue
				}
				if _, ok := subByTrade[topup.TradeNo]; ok {
					continue
				}
				if receipt, ok := walletReceipts[topup.Id]; ok {
					n, err := syncFinanceWalletReceipt(tx, topup, receipt, actor)
					if err != nil {
						return err
					}
					added += n
					continue
				}
				if seen[topup.TradeNo] {
					continue
				}
				n, err := financeSnapshotPayment(tx, rules, topup.TradeNo, topup.UserId, topup.Money, topup.PaymentMethod, topup.PaymentProvider, "topup", topup.CompleteTime, actor)
				if err != nil {
					return err
				}
				added += n
			}
			return nil
		}).Error; err != nil {
			return err
		}
		for _, sub := range subscriptions {
			if sub.Status != common.TopUpStatusSuccess || seen[sub.TradeNo] {
				continue
			}
			n, err := financeSnapshotPayment(tx, rules, sub.TradeNo, sub.UserId, sub.Money, sub.PaymentMethod, sub.PaymentProvider, "subscription", sub.CompleteTime, actor)
			if err != nil {
				return err
			}
			added += n
		}
		return tx.Model(&FinanceState{}).Where("id = ?", 1).Update("synced_at", time.Now().Unix()).Error
	})
	return added, err
}

func financeSnapshotPayment(tx *gorm.DB, rules []FinanceRule, trade string, user int, money float64, method, provider, business string, paidAt int64, actor int) (int, error) {
	if method == PaymentMethodBalance || provider == PaymentProviderBalance {
		return 0, nil
	}
	if money == 0 || provider == "telegram_access" {
		return 0, nil
	}
	if strings.TrimSpace(trade) == "" || math.IsNaN(money) || math.IsInf(money, 0) || money <= 0 {
		return 0, financeInvalid("A successful payment has invalid financial data")
	}
	key := financePaymentKey(trade)
	var count int64
	if err := tx.Model(&FinanceEntry{}).Where("entry_key = ?", key).Count(&count).Error; err != nil {
		return 0, err
	}
	if count > 0 {
		return 0, nil
	}
	date := time.Unix(paidAt, 0).In(financeZone)
	entry := FinanceEntry{EntryKey: key, Kind: "income", Month: date.Format("2006-01"), Date: date.Format("2006-01-02"),
		Currency: inferPaymentCurrency(method, provider), Method: method, Provider: provider, Business: business, Source: "payment", SourceRef: trade,
		UserID: user, Version: 1, CreatedBy: actor, UpdatedBy: actor, CreatedAt: time.Now().Unix(), UpdatedAt: time.Now().Unix()}
	amount := decimal.NewFromFloat(money).String()
	if financeCryptoCurrency(entry.Currency) {
		if !financeWalletAmount.MatchString(amount) {
			return 0, financeInvalid("A successful payment has invalid financial data")
		}
		entry.WalletAmount = amount
	} else {
		cents, err := FinanceCents(amount)
		if err != nil {
			return 0, err
		}
		entry.AmountCents = cents
	}
	if err := financeOpen(tx, entry.Month); err != nil {
		return 0, financeInvalid("A closed month contains an unrecorded payment; reopen it and synchronize again")
	}
	if entry.Currency == "CNY" {
		if rate, ok := financeRate(rules, method, entry.Date); ok {
			fee := (entry.AmountCents*int64(rate) + 5000) / 10000
			entry.FeeCents, entry.RateBPS = &fee, rate
		}
	}
	if err := tx.Create(&entry).Error; err != nil {
		return 0, err
	}
	return 1, nil
}

func financePaymentKey(trade string) string {
	return fmt.Sprintf("payment:%x", sha256.Sum256([]byte(trade)))
}

var sub2FinanceIdentifier = regexp.MustCompile("^[a-zA-Z0-9_.-]+$")

// RecordSub2FinancePayment idempotently records a payment confirmed by Sub2API.
// The caller authenticates the event; this function owns fee calculation and
// the finance ledger's period and duplicate checks.
func RecordSub2FinancePayment(orderID, providerTradeNo, business string, amountCents, paidAt int64) (bool, error) {
	if len(orderID) > 64 || !sub2FinanceIdentifier.MatchString(orderID) ||
		len(providerTradeNo) > 128 || !sub2FinanceIdentifier.MatchString(providerTradeNo) ||
		amountCents <= 0 || amountCents > financeMaxCents || paidAt <= 0 ||
		(business != "topup" && business != "subscription") {
		return false, financeInvalid("Invalid Sub2API payment notification")
	}
	type sub2Receipt struct {
		OrderID         string `json:"order_id"`
		ProviderTradeNo string `json:"provider_trade_no"`
		Business        string `json:"business"`
		AmountCents     int64  `json:"amount_cents"`
		PaidAt          int64  `json:"paid_at"`
	}
	receipt := sub2Receipt{OrderID: orderID, ProviderTradeNo: providerTradeNo, Business: business, AmountCents: amountCents, PaidAt: paidAt}
	date := time.Unix(paidAt, 0).In(financeZone)
	if date.Format("2006-01") < FinanceStartMonth || paidAt > time.Now().Add(5*time.Minute).Unix() {
		return false, financeInvalid("Invalid Sub2API payment date")
	}
	sourceRef := "sub2api:" + orderID
	// The unique entry key binds the gateway transaction. financeWrite also
	// serializes the independent check on the merchant order reference.
	entryKey := financePaymentKey("sub2api:hupijiao:" + providerTradeNo)
	added := false
	err := financeWrite(func(tx *gorm.DB) error {
		var existing FinanceEntry
		err := tx.Where("entry_key = ?", entryKey).First(&existing).Error
		if err == nil {
			var original FinanceAudit
			if err := tx.Where("entry_id = ? AND action = ?", existing.ID, "sub2api_receipt").First(&original).Error; err != nil {
				return fmt.Errorf("load immutable Sub2API receipt for finance entry %d: %w", existing.ID, err)
			}
			var originalReceipt sub2Receipt
			if err := common.Unmarshal([]byte(original.Before), &originalReceipt); err != nil {
				return fmt.Errorf("decode immutable Sub2API receipt for finance entry %d: %w", existing.ID, err)
			}
			if existing.SourceRef != sourceRef || existing.Method != PaymentMethodAlipay || existing.Provider != "sub2api_hupijiao" ||
				originalReceipt != receipt {
				return financeInvalid("Sub2API payment reference was already recorded with different data")
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := tx.Where("source_ref = ?", sourceRef).First(&existing).Error; err == nil {
			return financeInvalid("A financial entry already uses this Sub2API payment reference")
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := financeOpen(tx, date.Format("2006-01")); err != nil {
			return err
		}
		var rules []FinanceRule
		if err := tx.Order("effective ASC, id ASC").Find(&rules).Error; err != nil {
			return err
		}
		entry := FinanceEntry{
			EntryKey: entryKey, Kind: "income", Month: date.Format("2006-01"), Date: date.Format("2006-01-02"),
			AmountCents: amountCents, Currency: "CNY", Method: PaymentMethodAlipay, Provider: "sub2api_hupijiao",
			Business: business, Source: "payment", SourceRef: sourceRef, Version: 1,
			CreatedAt: time.Now().Unix(), UpdatedAt: time.Now().Unix(),
		}
		if rate, ok := financeRate(rules, PaymentMethodAlipay, entry.Date); ok {
			fee := (amountCents*int64(rate) + 5000) / 10000
			entry.FeeCents, entry.RateBPS = &fee, rate
		}
		entry.Note = "Sub2API Hupijiao order " + orderID + "; provider trade " + providerTradeNo
		if err := tx.Create(&entry).Error; err != nil {
			return err
		}
		if err := financeAudit(tx, entry.ID, 0, "sub2api_receipt", "Immutable Sub2API Hupijiao receipt", receipt, &entry); err != nil {
			return err
		}
		added = true
		return nil
	})
	return added, err
}

func ReconcileFinanceEntry(id, actor, version int, amount, fee int64, date, reason string) error {
	if strings.TrimSpace(reason) == "" || len([]rune(reason)) > 500 || amount <= 0 || amount > financeMaxCents || fee < 0 || fee > amount {
		return financeInvalid("Invalid reconciliation amount or reason")
	}
	parsed, err := time.Parse("2006-01-02", date)
	if err != nil || parsed.Format("2006-01") < FinanceStartMonth {
		return financeInvalid("Invalid reconciliation date")
	}
	return financeWrite(func(tx *gorm.DB) error {
		var entry FinanceEntry
		if err := tx.First(&entry, id).Error; err != nil {
			return err
		}
		if entry.Source != "payment" || entry.Version != version {
			return financeInvalid("This financial entry changed; refresh before saving")
		}
		if err := financeOpen(tx, entry.Month); err != nil {
			return err
		}
		if err := financeOpen(tx, parsed.Format("2006-01")); err != nil {
			return err
		}
		var children int64
		if err := tx.Model(&FinanceEntry{}).Where("related_id = ? AND voided = ?", id, false).Count(&children).Error; err != nil {
			return err
		}
		if children > 0 {
			return financeInvalid("An entry with refunds cannot be edited or voided")
		}
		if financeCryptoCurrency(entry.Currency) {
			return financeInvalid("Receipts are recorded in their original currency")
		}
		if entry.Currency == "CNY" && amount != entry.AmountCents {
			return financeInvalid("The platform payment amount cannot be changed")
		}
		before := entry
		entry.Currency, entry.AmountCents, entry.FeeCents, entry.FeeConfirmed = "CNY", amount, &fee, true
		entry.Date, entry.Month, entry.Version, entry.UpdatedBy, entry.UpdatedAt = date, parsed.Format("2006-01"), entry.Version+1, actor, time.Now().Unix()
		if err := tx.Save(&entry).Error; err != nil {
			return err
		}
		return financeAudit(tx, id, actor, "reconcile", reason, before, entry)
	})
}

func AddFinanceRule(rule FinanceRule, actor int) error {
	day, err := time.Parse("2006-01-02", rule.Effective)
	if err != nil || rule.RateBPS < 0 || rule.RateBPS > 10000 || len(rule.Method) > 50 || rule.Method == "" {
		return financeInvalid("Invalid payment fee rule")
	}
	// Rules are append-only; historical snapshots are corrected explicitly via reconciliation.
	if day.Format("2006-01-02") < time.Now().In(financeZone).Format("2006-01-02") {
		return financeInvalid("New fee rules cannot take effect in the past")
	}
	rule.ID, rule.CreatedBy, rule.CreatedAt = 0, actor, time.Now().Unix()
	return financeWrite(func(tx *gorm.DB) error {
		if err := financeOpen(tx, day.Format("2006-01")); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&FinanceEntry{}).Where("source = ? AND method = ? AND date >= ?", "payment", rule.Method, rule.Effective).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return financeInvalid("Payments already use this date range; choose a later effective date")
		}
		if err := tx.Create(&rule).Error; err != nil {
			return err
		}
		return financeAudit(tx, 0, actor, "fee_rule", "", nil, rule)
	})
}

func SetFinancePeriod(month string, locked bool, actor int, reason string) error {
	if !FinanceMonthValid(month) || strings.TrimSpace(reason) == "" || len([]rune(reason)) > 500 {
		return financeInvalid("A valid month and a reason are required")
	}
	if locked && month >= time.Now().In(financeZone).Format("2006-01") {
		return financeInvalid("Only completed months can be closed")
	}
	if locked {
		if _, err := SyncFinanceIncome(actor); err != nil {
			return err
		}
	}
	return financeWrite(func(tx *gorm.DB) error {
		if locked {
			var count int64
			if err := tx.Model(&FinanceEntry{}).Where("month = ? AND voided = ? AND ((currency = ? AND kind = ? AND (fee_cents IS NULL OR fee_confirmed = ?)) OR (currency <> ? AND (currency NOT IN ? OR wallet_amount IS NULL OR wallet_amount = ?)))", month, false, "CNY", "income", false, "CNY", []string{"USDT", "USDC"}, "").Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return financeInvalid("Reconcile payment fees and currency before closing this month")
			}
		}
		var period FinancePeriod
		err := tx.Where("month = ?", month).First(&period).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		before := period
		period.Month, period.Locked, period.UpdatedBy, period.UpdatedAt = month, locked, actor, time.Now().Unix()
		if err := tx.Save(&period).Error; err != nil {
			return err
		}
		return financeAudit(tx, 0, actor, "period", reason, before, period)
	})
}
