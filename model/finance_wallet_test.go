package model

import (
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
}
