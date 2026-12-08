package model

import (
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func testFinanceWallet(t *testing.T) {
	const november = "2026-11"
	const december = "2026-12"
	cnyOpening := FinanceInput{Kind: "opening_balance", Month: november, Date: "2026-11-20", AmountCents: 50000, RequestID: "cny-opening"}
	_, err := SaveFinanceEntry(0, 1, cnyOpening)
	require.NoError(t, err)
	cnyOpening.RequestID = "second-cny-opening"
	_, err = SaveFinanceEntry(0, 1, cnyOpening)
	require.ErrorContains(t, err, "opening balance is already recorded")
	_, err = SaveFinanceEntry(0, 1, FinanceInput{Kind: "opening_balance", Month: november, Date: "2026-11-20", WalletAmount: "30", RequestID: "usdt-opening"})
	require.NoError(t, err)

	input := FinanceInput{Kind: "income", Month: november, Date: "2026-11-20",
		WalletAmount: "100.000000000000000001", WalletRef: "0x" + strings.Repeat("cd", 32), RequestID: "wallet-receipt"}
	income, err := SaveFinanceEntry(0, 1, input)
	require.NoError(t, err)
	again, err := SaveFinanceEntry(0, 1, input)
	require.NoError(t, err)
	assert.Equal(t, income.ID, again.ID)
	input.RequestID = "duplicate-wallet-receipt"
	_, err = SaveFinanceEntry(0, 1, input)
	require.ErrorContains(t, err, "reference is already recorded")

	spend := FinanceInput{Kind: "expense", Month: november, Date: "2026-11-21", WalletAmount: "40",
		Category: "upstream_credit", RequestID: "wallet-spend"}
	_, err = SaveFinanceEntry(0, 1, spend)
	require.NoError(t, err)
	spend.RequestID, spend.WalletAmount = "insufficient-wallet-spend", "91"
	_, err = SaveFinanceEntry(0, 1, spend)
	require.ErrorContains(t, err, "Insufficient USDT")

	report, err := GetFinanceReport(december, december)
	require.NoError(t, err)
	assert.Equal(t, "90.000000000000000001", report.Summary.Wallet.Balance.String())
	assert.EqualValues(t, 50000, report.Summary.CNYBalanceCents)

	exchange := FinanceInput{Kind: "wallet_exchange", Month: december, Date: "2026-12-01", AmountCents: 40800,
		WalletAmount: "60.000000000000000001", RequestID: "wallet-exchange"}
	_, err = SaveFinanceEntry(0, 1, exchange)
	require.NoError(t, err)
	report, err = GetFinanceReport(december, december)
	require.NoError(t, err)
	assert.Equal(t, "30", report.Summary.Wallet.Balance.String())
	assert.Equal(t, "60.000000000000000001", report.Summary.Wallet.Exchanged.String())
	assert.EqualValues(t, 0, report.Summary.NetIncomeCents)
	assert.EqualValues(t, 0, report.Summary.BalanceCents)
	assert.EqualValues(t, 90800, report.Summary.CNYBalanceCents)
	assert.EqualValues(t, 40800, report.Summary.Wallet.ExchangeCNYYield)
	assert.Empty(t, report.Summary.CryptoCash)
	assert.Empty(t, report.Months[0].CryptoCash)
	require.ErrorContains(t, VoidFinanceEntry(income.ID, 1, income.Version, "void receipt"), "Insufficient USDT")
	walletRows, total, err := ListFinanceEntries(FinanceFilter{From: november, To: december, Kind: "wallet"})
	require.NoError(t, err)
	assert.Len(t, walletRows, 5)
	assert.EqualValues(t, 5, total)
	_, total, err = ListFinanceEntries(FinanceFilter{From: december, To: december, Kind: "wallet"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)

	require.NoError(t, DB.AutoMigrate(&financeChainReceipt{}))
	paid, err := time.ParseInLocation("2006-01-02", "2026-12-03", financeZone)
	require.NoError(t, err)
	topup := TopUp{TradeNo: "chain-finance-wallet", UserId: 1, Money: 23.5, PaymentMethod: financeUSDTMethod,
		PaymentProvider: financeChainUSDTProvider, Status: common.TopUpStatusSuccess, CompleteTime: paid.Unix()}
	require.NoError(t, DB.Create(&topup).Error)
	hash := "0x" + strings.Repeat("ab", 32)
	require.NoError(t, DB.Create(&financeChainReceipt{TopUpID: topup.Id, TxHash: hash, Amount: "23.5", Disposition: "credited"}).Error)
	_, err = SaveFinanceEntry(0, 1, FinanceInput{Kind: "income", Month: december, Date: "2026-12-03",
		WalletAmount: "23.5", WalletRef: hash, RequestID: "chain-duplicate"})
	require.ErrorContains(t, err, "belongs to a platform order")
	added, err := SyncFinanceIncome(1)
	require.NoError(t, err)
	assert.Equal(t, 1, added)
	added, err = SyncFinanceIncome(1)
	require.NoError(t, err)
	assert.Zero(t, added)
	var payment FinanceEntry
	require.NoError(t, DB.Where("source_ref = ?", topup.TradeNo).First(&payment).Error)
	assert.Equal(t, "USDT", payment.Currency)
	assert.Equal(t, "23.5", payment.WalletAmount)
	require.ErrorContains(t, ReconcileFinanceEntry(payment.ID, 1, payment.Version, 16000, 0, payment.Date, "value"), "original currency")
	report, err = GetFinanceReport(december, december)
	require.NoError(t, err)
	assert.Equal(t, "53.5", report.Summary.Wallet.Balance.String())
	assert.EqualValues(t, 90800, report.Summary.CNYBalanceCents)
	assert.Zero(t, report.Summary.Unresolved)

	// Both receipt and snapshot paths retain native quantities without mixing
	// stablecoins or rounding their native quantities to cents.
	assets := []struct {
		method, currency, amount, fallback string
		money                              float64
	}{
		{"usdt", "USDT", "0.001", "0.001", 0.001},
		{"usdc", "USDC", "1.234", "1.234", 1.234},
	}
	for _, asset := range assets {
		for _, source := range []string{"receipt", "fallback"} {
			trade := "chain-finance-" + asset.method + "-" + source
			tiny := TopUp{TradeNo: trade, UserId: 1, Money: asset.money, PaymentMethod: asset.method,
				PaymentProvider: financeChainUSDTProvider, Status: common.TopUpStatusSuccess, CompleteTime: paid.Unix()}
			require.NoError(t, DB.Create(&tiny).Error)
			if source == "receipt" {
				require.NoError(t, DB.Create(&financeChainReceipt{TopUpID: tiny.Id, TxHash: trade, Amount: asset.amount, Disposition: "credited"}).Error)
			}
		}
	}
	added, err = SyncFinanceIncome(1)
	require.NoError(t, err)
	assert.Equal(t, 4, added)
	added, err = SyncFinanceIncome(1)
	require.NoError(t, err)
	assert.Zero(t, added)
	for _, asset := range assets {
		for _, source := range []string{"receipt", "fallback"} {
			var entry FinanceEntry
			require.NoError(t, DB.Where("source_ref = ?", "chain-finance-"+asset.method+"-"+source).First(&entry).Error)
			assert.Equal(t, asset.currency, entry.Currency)
			amount := asset.amount
			if source == "fallback" {
				amount = asset.fallback
			}
			assert.Equal(t, amount, entry.WalletAmount)
			assert.Zero(t, entry.AmountCents)
			assert.Nil(t, entry.FeeCents)
			require.ErrorContains(t, ReconcileFinanceEntry(entry.ID, 1, entry.Version, 100, 0, entry.Date, "value"), "original currency")
		}
	}
	report, err = GetFinanceReport(december, december)
	require.NoError(t, err)
	assert.Equal(t, "53.502", report.Summary.Wallet.Balance.String())
	assert.Equal(t, "23.502", report.Summary.Wallet.Received.String())
	assert.EqualValues(t, 90800, report.Summary.CNYBalanceCents)
	assert.Equal(t, "53.502", report.Summary.CryptoBalances["USDT"].String())
	assert.Equal(t, "2.468", report.Summary.CryptoBalances["USDC"].String())
	assert.Zero(t, report.Summary.Unresolved)
	assert.Zero(t, report.Summary.GrossIncomeCents)
	assert.Zero(t, report.Summary.NetIncomeCents)
	assert.Zero(t, report.Summary.FeeCents)
	_, total, err = ListFinanceEntries(FinanceFilter{From: december, To: december, Kind: "wallet"})
	require.NoError(t, err)
	assert.EqualValues(t, 6, total) // Exchange, original USDT receipt, and four precise receipts.
	carry, err := GetFinanceReport(november, "2027-01")
	require.NoError(t, err)
	require.Len(t, carry.Months, 3)
	assert.Equal(t, "2.468", carry.Months[0].CryptoBalances["USDC"].String())
	assert.Equal(t, "2.468", carry.Months[1].CryptoBalances["USDC"].String())
	assert.True(t, carry.Months[2].CryptoBalances["USDC"].IsZero())
	assert.Empty(t, carry.Months[0].CryptoCash)
	assert.Equal(t, "60.000000000000000001", carry.Months[2].CryptoCash["USDT"].Surplus.String())
	assert.Equal(t, "83.502000000000000001", carry.Summary.CryptoCash["USDT"].Surplus.String())
	body, err := common.Marshal(report)
	require.NoError(t, err)
	var response struct {
		Summary struct {
			CryptoBalances map[string]string            `json:"crypto_balances"`
			CryptoCash     map[string]map[string]string `json:"crypto_cash"`
		} `json:"summary"`
	}
	require.NoError(t, common.Unmarshal(body, &response))
	assert.Equal(t, map[string]string{"USDT": "53.502", "USDC": "2.468"}, response.Summary.CryptoBalances)
	assert.Equal(t, map[string]map[string]string{
		"USDT": {"net_income": "23.502", "expense": "0", "surplus": "23.502"},
		"USDC": {"net_income": "2.468", "expense": "0", "surplus": "2.468"},
	}, response.Summary.CryptoCash)
	// Explicit USDC input must preserve its asset on manual income, spending,
	// opening balances and CNY conversion. USDT funds cannot cover USDC spending.
	var manualInput FinanceInput
	require.NoError(t, common.Unmarshal([]byte(`{"kind":"income","currency":"USDC","month":"2026-12","date":"2026-12-04","wallet_amount":"1.000000000000000001","wallet_ref":"manual-usdc","request_id":"manual-usdc","method":"usdt"}`), &manualInput))
	manual, err := SaveFinanceEntry(0, 1, manualInput)
	require.NoError(t, err)
	assert.Equal(t, "USDC", manual.Currency)
	assert.Equal(t, "usdc", manual.Method)
	assert.Equal(t, "1.000000000000000001", manual.WalletAmount)
	spendUSDC := FinanceInput{Kind: "expense", Currency: "USDC", Month: december, Date: "2026-12-05", WalletAmount: "4", Category: "upstream_credit", RequestID: "overspend-usdc"}
	_, err = SaveFinanceEntry(0, 1, spendUSDC)
	require.ErrorContains(t, err, "Insufficient USDC")
	spendUSDC.WalletAmount, spendUSDC.RequestID = "2", "spend-usdc"
	_, err = SaveFinanceEntry(0, 1, spendUSDC)
	require.NoError(t, err)
	_, err = SaveFinanceEntry(0, 1, FinanceInput{Kind: "wallet_exchange", Currency: "USDC", Month: december, Date: "2026-12-06", WalletAmount: "1.000000000000000001", AmountCents: 650, RequestID: "exchange-usdc"})
	require.NoError(t, err)
	require.ErrorContains(t, VoidFinanceEntry(manual.ID, 1, manual.Version, "would overdraw USDC"), "Insufficient USDC")
	manualInput.Currency, manualInput.Version, manualInput.Reason = "USDT", manual.Version, "change asset"
	_, err = SaveFinanceEntry(manual.ID, 1, manualInput)
	require.ErrorContains(t, err, "entry type cannot be changed")
	openingUSDC := FinanceInput{Kind: "opening_balance", Currency: "USDC", Month: november, Date: "2026-11-20", WalletAmount: "10", RequestID: "opening-usdc"}
	_, err = SaveFinanceEntry(0, 1, openingUSDC)
	require.NoError(t, err)
	openingUSDC.RequestID = "duplicate-opening-usdc"
	_, err = SaveFinanceEntry(0, 1, openingUSDC)
	require.ErrorContains(t, err, "opening balance is already recorded")
	report, err = GetFinanceReport(december, december)
	require.NoError(t, err)
	assert.Equal(t, "10.468", report.Summary.CryptoBalances["USDC"].String())
	assert.Equal(t, "53.502", report.Summary.Wallet.Balance.String())
	assert.Equal(t, "60.000000000000000001", report.Summary.Wallet.Exchanged.String())
	assert.EqualValues(t, 91450, report.Summary.CNYBalanceCents)
	assert.Equal(t, "3.468000000000000001", report.Summary.CryptoCash["USDC"].NetIncome.String())
	assert.Equal(t, "2", report.Summary.CryptoCash["USDC"].Expense.String())
	assert.Equal(t, "1.468000000000000001", report.Summary.CryptoCash["USDC"].Surplus.String())
	_, err = SaveFinanceEntry(0, 1, FinanceInput{
		Kind: "expense", Currency: "USDC", Month: "2027-01", Date: "2027-01-01",
		WalletAmount: "1", Category: "upstream_credit", RequestID: "spend-usdc-january",
	})
	require.NoError(t, err)
	january, err := GetFinanceReport("2027-01", "2027-01")
	require.NoError(t, err)
	assert.Equal(t, "-1", january.Summary.CryptoCash["USDC"].Surplus.String())
	assert.Equal(t, "9.468", january.Summary.CryptoBalances["USDC"].String())
	assert.Zero(t, january.Summary.BalanceCents)
	assert.Zero(t, report.Summary.GrossIncomeCents)
	assert.Zero(t, report.Summary.NetIncomeCents)
	for _, invalidCurrency := range []string{"USD", "DOGE", "CNY"} {
		manualInput.Currency, manualInput.RequestID = invalidCurrency, "invalid-currency-"+invalidCurrency
		_, err = SaveFinanceEntry(0, 1, manualInput)
		require.ErrorContains(t, err, "Invalid financial currency")
	}
	require.Error(t, DB.Transaction(func(tx *gorm.DB) error {
		_, err := financeSnapshotPayment(tx, nil, "fractional-cny-invalid", 1, 0.001, PaymentMethodAlipay, PaymentProviderEpay, "topup", paid.Unix(), 1)
		return err
	}))
	// Native crypto receipts do not require a fictional CNY fee or conversion
	// before their accounting month can be closed.
	for _, currency := range []string{"USDT", "USDC"} {
		require.NoError(t, DB.Create(&FinanceEntry{EntryKey: "crypto-close-" + currency, Kind: "income", Month: "2026-08", Date: "2026-08-01",
			Currency: currency, WalletAmount: "0.001", Source: "payment"}).Error)
	}
	require.NoError(t, SetFinancePeriod("2026-08", true, 1, "confirmed native receipts"))
}
