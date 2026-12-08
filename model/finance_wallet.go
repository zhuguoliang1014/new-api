package model

import (
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

const (
	financeUSDTMethod        = "usdt"
	financeChainUSDTProvider = "chain_usdt"
)

// Read only the receipt fields needed by finance. The payment integration owns this table.
type financeChainReceipt struct {
	TopUpID     int
	TxHash      string
	Amount      string
	Disposition string
}

func (financeChainReceipt) TableName(namer schema.Namer) string {
	return namer.TableName("ChainUSDTReceipt")
}

var financeWalletAmount = regexp.MustCompile(`^[0-9]{1,10}(\.[0-9]{1,18})?$`)

func financeCryptoCurrency(currency string) bool {
	switch currency {
	case "USDT", "USDC":
		return true
	default:
		return false
	}
}

func normalizeFinanceWalletInput(in *FinanceInput) error {
	in.WalletAmount = strings.TrimSpace(in.WalletAmount)
	if !financeWalletAmount.MatchString(in.WalletAmount) {
		return financeInvalid("Invalid financial amount")
	}
	amount, err := decimal.NewFromString(in.WalletAmount)
	if err != nil || (in.Kind != "opening_balance" && !amount.IsPositive()) {
		return financeInvalid("Invalid financial amount")
	}
	in.WalletAmount = amount.String()
	in.WalletRef = financeWalletReference(in.WalletRef)
	if in.FeeCents != nil || in.RelatedID != 0 || in.SourceRef != "" || len([]rune(in.WalletRef)) > 120 {
		return financeInvalid("Invalid financial entry type")
	}
	in.Method = strings.ToLower(in.Currency)
	switch in.Kind {
	case "income", "expense", "opening_balance":
		in.AmountCents = 0
	case "wallet_exchange":
		if in.AmountCents == 0 {
			return financeInvalid("Enter the CNY actually received")
		}
	default:
		return financeInvalid("Invalid financial entry type")
	}
	return nil
}

func financeWalletReference(ref string) string {
	ref = strings.TrimSpace(ref)
	hash := strings.TrimPrefix(strings.ToLower(ref), "0x")
	if len(hash) == 64 {
		if _, err := hex.DecodeString(hash); err == nil {
			return hash
		}
	}
	return ref
}

func checkFinanceWalletReference(tx *gorm.DB, entry FinanceEntry) error {
	var count int64
	if err := tx.Model(&FinanceEntry{}).Where("wallet_ref = ? AND currency = ? AND id <> ? AND voided = ?", entry.WalletRef, entry.Currency, entry.ID, false).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return financeInvalid("This wallet transaction reference is already recorded")
	}
	// Also check confirmed orders that have yet to reach the finance sync.
	if entry.Kind == "income" && len(entry.WalletRef) == 64 && tx.Migrator().HasTable(&financeChainReceipt{}) {
		methods := []string{strings.ToLower(entry.Currency)}
		if entry.Currency == "USDT" {
			methods = append(methods, "")
		}
		orders := tx.Model(&TopUp{}).Select("id").Where("payment_provider = ? AND payment_method IN ?", financeChainUSDTProvider, methods)
		if err := tx.Model(&financeChainReceipt{}).Where("tx_hash IN ? AND disposition = ? AND top_up_id IN (?)", []string{entry.WalletRef, "0x" + entry.WalletRef}, "credited", orders).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return financeInvalid("This wallet transaction belongs to a platform order; sync income first")
		}
	}
	return nil
}

// Replay the selected asset's native amounts in accounting order so a backdated edit
// or void cannot leave a spend or conversion with insufficient funds.
func validateFinanceWalletBalance(tx *gorm.DB, currency string) error {
	var entries []FinanceEntry
	if err := tx.Select("id", "kind", "wallet_amount").Where("currency = ? AND wallet_amount <> ? AND voided = ?", currency, "", false).
		Order("date ASC, CASE WHEN kind = 'opening_balance' THEN 0 WHEN kind = 'income' THEN 1 ELSE 2 END ASC, id ASC").Find(&entries).Error; err != nil {
		return err
	}
	balance := decimal.Zero
	for _, entry := range entries {
		amount, err := decimal.NewFromString(entry.WalletAmount)
		if err != nil || (entry.Kind != "opening_balance" && !amount.IsPositive()) {
			return fmt.Errorf("invalid %s wallet quantity on entry %d", currency, entry.ID)
		}
		balance = financeWalletBalanceAfter(balance, amount, entry.Kind)
		if balance.IsNegative() {
			if currency == "USDC" {
				return financeInvalid("Insufficient USDC on that date. Record earlier receipts first.")
			}
			return financeInvalid("Insufficient USDT on that date. Record earlier receipts first.")
		}
	}
	return nil
}

func financeWalletBalanceAfter(balance, amount decimal.Decimal, kind string) decimal.Decimal {
	switch kind {
	case "opening_balance":
		return amount
	case "income":
		return balance.Add(amount)
	case "expense", "wallet_exchange":
		return balance.Sub(amount)
	default:
		return balance
	}
}

// Use the confirmed original quantity, independent of the order's quota.
func syncFinanceWalletReceipt(tx *gorm.DB, topup TopUp, receipt financeChainReceipt, actor int) (int, error) {
	currency := inferPaymentCurrency(topup.PaymentMethod, topup.PaymentProvider)
	amount, amountErr := decimal.NewFromString(receipt.Amount)
	if !financeCryptoCurrency(currency) || !financeWalletAmount.MatchString(receipt.Amount) || amountErr != nil || !amount.IsPositive() {
		return 0, financeInvalid("A successful payment has invalid financial data")
	}
	receipt.Amount = amount.String()
	var entry FinanceEntry
	err := tx.Where("source = ? AND source_ref = ?", "payment", topup.TradeNo).First(&entry).Error
	if err == nil && entry.WalletAmount != "" {
		if entry.Currency != currency {
			return 0, financeInvalid("A successful payment has invalid financial data")
		}
		return 0, nil
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, err
	}
	date := time.Unix(topup.CompleteTime, 0).In(financeZone).Format("2006-01-02")
	ref := financeWalletReference(receipt.TxHash)
	if entry.ID != 0 {
		if err := financeOpen(tx, entry.Month); err != nil {
			return 0, err
		}
		before := entry
		entry.Currency, entry.FeeCents, entry.RateBPS = currency, nil, 0
		entry.WalletAmount, entry.WalletRef, entry.AmountCents = receipt.Amount, ref, 0
		entry.Version++
		entry.UpdatedBy, entry.UpdatedAt = actor, time.Now().Unix()
		if err := tx.Save(&entry).Error; err != nil {
			return 0, err
		}
		return 0, financeAudit(tx, entry.ID, actor, "sync", "", before, entry)
	}
	var manual FinanceEntry
	err = tx.Where("source = ? AND kind = ? AND currency = ? AND voided = ? AND wallet_ref = ?", "manual", "income", currency, false, ref).First(&manual).Error
	if err == nil {
		if manual.Currency != currency || manual.WalletAmount != receipt.Amount {
			return 0, financeInvalid("A wallet receipt and platform order share a reference with different amounts")
		}
		before := manual
		manual.Source, manual.SourceRef, manual.Provider, manual.Business, manual.UserID = "payment", topup.TradeNo, topup.PaymentProvider, "topup", topup.UserId
		manual.Version++
		manual.UpdatedBy, manual.UpdatedAt = actor, time.Now().Unix()
		if err := tx.Save(&manual).Error; err != nil {
			return 0, err
		}
		return 0, financeAudit(tx, manual.ID, actor, "sync", "", before, manual)
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, err
	}
	if err := financeOpen(tx, date[:7]); err != nil {
		return 0, financeInvalid("A closed month contains an unrecorded payment; reopen it and synchronize again")
	}
	entry = FinanceEntry{EntryKey: financePaymentKey(topup.TradeNo), Kind: "income", Month: date[:7], Date: date,
		Currency: currency, WalletAmount: receipt.Amount, WalletRef: ref, Method: topup.PaymentMethod, Provider: topup.PaymentProvider,
		Business: "topup", Source: "payment", SourceRef: topup.TradeNo, UserID: topup.UserId, Version: 1,
		CreatedBy: actor, UpdatedBy: actor, CreatedAt: time.Now().Unix(), UpdatedAt: time.Now().Unix()}
	if err := tx.Create(&entry).Error; err != nil {
		return 0, err
	}
	return 1, nil
}

// Balance is cumulative through the selected ending month.
type FinanceWalletSummary struct {
	Balance          decimal.Decimal `json:"balance"`
	Received         decimal.Decimal `json:"received"`
	Spent            decimal.Decimal `json:"spent"`
	Exchanged        decimal.Decimal `json:"exchanged"`
	ExchangeCNYYield int64           `json:"exchange_cny_cents"`
}

func (s *FinanceWalletSummary) accumulate(entry FinanceEntry) {
	amount, err := decimal.NewFromString(entry.WalletAmount)
	if err != nil {
		return
	}
	switch entry.Kind {
	case "income":
		s.Received = s.Received.Add(amount)
	case "expense":
		s.Spent = s.Spent.Add(amount)
	case "wallet_exchange":
		s.Exchanged = s.Exchanged.Add(amount)
		s.ExchangeCNYYield += entry.AmountCents
	}
}
