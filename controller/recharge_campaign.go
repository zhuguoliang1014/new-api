package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/shopspring/decimal"
)

// Expected values can only reject a stale price, never determine a credit.
type RechargeExpectation struct {
	ExpectedAmountCNY *float64 `json:"expected_amount_cny"`
	ExpectedBonusUSD  *float64 `json:"expected_bonus_usd"`
}

func (e RechargeExpectation) check(cny, bonus decimal.Decimal) error {
	if (e.ExpectedAmountCNY != nil && *e.ExpectedAmountCNY != cny.InexactFloat64()) || (e.ExpectedBonusUSD != nil && *e.ExpectedBonusUSD != bonus.InexactFloat64()) {
		return common.NewMessage("Recharge offer changed. Refresh and try again.")
	}
	return nil
}

type fiatTopUpQuote struct {
	Amount     int64
	Money      float64
	BonusCents int64
	CreditUSD  float64
	CreatedAt  int64
}

func quoteFiatTopUp(userID int, provider string, amount int64, pay decimal.Decimal, now int64, campaign operation_setting.RechargeCampaign, expected RechargeExpectation) (fiatTopUpQuote, error) {
	principal := decimal.NewFromInt(amount)
	if provider == model.PaymentProviderHupijiao {
		principal = principal.Shift(-2)
	}
	pay = pay.Round(2)
	if !pay.IsPositive() || !principal.IsPositive() {
		return fiatTopUpQuote{}, model.ErrInvalidTopUpQuota
	}
	bonus := decimal.Zero
	if campaign.Fiat {
		bonus = principal.Mul(decimal.NewFromFloat(campaign.Percent(pay))).Shift(-2).Round(2)
	}
	if err := expected.check(pay, bonus); err != nil {
		return fiatTopUpQuote{}, err
	}
	if bonus.Shift(2).GreaterThan(decimal.NewFromInt(common.MaxWalletQuota)) {
		return fiatTopUpQuote{}, model.ErrInvalidTopUpQuota
	}
	order := model.TopUp{PaymentProvider: provider, Amount: amount, BonusCents: bonus.Shift(2).IntPart()}
	quota, err := order.FiatCreditQuota()
	if err != nil {
		return fiatTopUpQuote{}, err
	}
	if err := model.ValidateTopUpQuotaCapacity(userID, quota); err != nil {
		return fiatTopUpQuote{}, err
	}
	return fiatTopUpQuote{Amount: amount, Money: pay.InexactFloat64(), BonusCents: order.BonusCents, CreditUSD: principal.Add(bonus).InexactFloat64(), CreatedAt: now}, nil
}

func quoteEpayTopUp(userID int, amount int64, group string, expected RechargeExpectation) (fiatTopUpQuote, error) {
	now := common.GetTimestamp()
	campaign := operation_setting.ActiveRechargeCampaign(now)
	money := epayPrice(amount, group, campaign.Fiat)
	if money.LessThan(decimal.NewFromFloat(0.01)) {
		return fiatTopUpQuote{}, common.NewMessage("Payment amount is too low")
	}
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		amount = decimal.NewFromInt(amount).Div(decimal.NewFromFloat(common.QuotaPerUnit)).IntPart()
	}
	return quoteFiatTopUp(userID, model.PaymentProviderEpay, amount, money, now, campaign, expected)
}
