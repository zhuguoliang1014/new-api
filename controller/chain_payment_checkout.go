package controller

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/chainpay"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type chainCheckoutRequest struct {
	Network          string   `json:"network"`
	Asset            string   `json:"asset"`
	CreditAmount     string   `json:"credit_amount"`
	Amount           string   `json:"amount"` // original raw stablecoin request, for compatibility
	PlanID           int      `json:"plan_id"`
	ExpectedPriceCNY *float64 `json:"expected_price_cny"`
}

type chainCheckoutQuote struct {
	request chainCheckoutRequest
	base    decimal.Decimal
	quota   int
	credit  decimal.Decimal
	plan    *model.SubscriptionPlan
	market  gin.H
}

func quoteChainCheckout(ctx context.Context, userID int, req chainCheckoutRequest) (*chainCheckoutQuote, error) {
	if req.Network == "" {
		req.Network = "bep20"
	}
	if req.Asset == "" {
		req.Asset = "USDT"
	}
	n, ok := chainUSDTConfig().networks[req.Network]
	if !ok || n.scanner(req.Asset) == nil || !n.createEnabled || !operation_setting.IsPaymentComplianceConfirmed() {
		return nil, common.NewMessage("USDT recharge is unavailable")
	}
	market, rate, err := chainAssetQuote(ctx, userID, req.Asset)
	if err != nil {
		return nil, common.NewMessage("Could not load USDT exchange rate")
	}
	q := &chainCheckoutQuote{request: req, market: market}
	if req.PlanID > 0 {
		plan, err := model.GetSubscriptionPurchasePlanById(req.PlanID)
		if err != nil {
			return nil, err
		}
		if err := plan.CheckExpectedPrice(req.ExpectedPriceCNY, true); err != nil {
			return nil, err
		}
		if !plan.Enabled || saleWindowErrorMessage(plan) != "" {
			return nil, common.NewMessage("Subscription plan is not enabled")
		}
		if math.IsNaN(plan.PriceCNY) || math.IsInf(plan.PriceCNY, 0) || plan.PriceCNY <= 0 {
			return nil, common.NewMessage("Plan amount is too low")
		}
		cny, err := decimal.NewFromString(market["asset_cny"].(string))
		if err != nil {
			return nil, err
		}
		q.base = decimal.NewFromFloat(plan.PriceCNY).Div(cny).RoundCeil(3)
		q.plan = plan
	} else if req.CreditAmount != "" {
		if !usdtAmountPattern.MatchString(req.CreditAmount) {
			return nil, common.NewMessage("Invalid USDT amount")
		}
		credit, err := decimal.NewFromString(req.CreditAmount)
		if err != nil || !credit.IsPositive() || credit.GreaterThan(decimal.NewFromInt(1000000)) || !credit.Equal(credit.Truncate(2)) {
			return nil, common.NewMessage("Invalid USDT amount")
		}
		q.credit = credit
		discount := operation_setting.GetPaymentSetting().AmountDiscount[int(credit.IntPart())]
		if !credit.Equal(credit.Truncate(0)) || discount <= 0 {
			discount = 1
		}
		if math.IsNaN(discount) || math.IsInf(discount, 0) || discount > 1 {
			return nil, common.NewMessage("Invalid USDT amount")
		}
		q.base = credit.Div(rate).Mul(decimal.NewFromFloat(discount)).RoundCeil(3)
	} else {
		if !usdtAmountPattern.MatchString(req.Amount) {
			return nil, common.NewMessage("Invalid USDT amount")
		}
		amount, err := decimal.NewFromString(req.Amount)
		if err != nil || !amount.Equal(amount.Truncate(3)) {
			return nil, common.NewMessage("Invalid USDT amount")
		}
		q.base = amount
		q.credit = amount.Mul(rate)
	}
	if q.base.LessThan(decimal.New(1, -3)) || q.base.GreaterThan(decimal.NewFromInt(1000)) {
		return nil, common.NewMessage("Invalid USDT amount")
	}
	if q.plan == nil {
		if common.QuotaPerUnit <= 0 || math.IsNaN(common.QuotaPerUnit) || math.IsInf(common.QuotaPerUnit, 0) {
			return nil, common.NewMessage("USDT recharge is unavailable")
		}
		q.quota, err = common.WalletQuotaFromDecimalStrict(q.credit.Mul(decimal.NewFromFloat(common.QuotaPerUnit)))
		if err != nil || q.quota <= 0 {
			return nil, common.NewMessage("Invalid USDT amount")
		}
	}
	return q, nil
}
func GetChainCheckoutQuote(c *gin.Context) {
	var req chainCheckoutRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	q, err := quoteChainCheckout(ctx, c.GetInt("id"), req)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"base_amount": q.base.StringFixed(3), "asset": q.request.Asset, "network": q.request.Network, "credit_usd": q.credit.String(), "market": q.market})
}
func RequestChainCheckout(c *gin.Context) {
	var req chainCheckoutRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	// Reject malformed values even if the caller already has a pending order.
	if req.PlanID < 0 || (req.CreditAmount != "" && !usdtAmountPattern.MatchString(req.CreditAmount)) || (req.PlanID == 0 && req.CreditAmount == "" && !usdtAmountPattern.MatchString(req.Amount)) {
		common.ApiErrorT(c, "Invalid USDT amount")
		return
	}
	if req.PlanID == 0 && req.Amount != "" {
		value, err := decimal.NewFromString(req.Amount)
		if err != nil || !value.IsPositive() || value.LessThan(decimal.New(1, -3)) || value.GreaterThan(decimal.NewFromInt(1000)) || !value.Equal(value.Truncate(3)) {
			common.ApiErrorT(c, "Invalid USDT amount")
			return
		}
	}
	// Retrieve an existing pending checkout before re-quoting: payment retries
	// retain the original entitlement, amount and collision adjustment.
	if req.Network == "" {
		req.Network = "bep20"
	}
	if req.Asset == "" {
		req.Asset = "USDT"
	}
	config := chainUSDTConfig()
	n, ok := config.networks[req.Network]
	if !ok || !n.createEnabled || n.scanner(req.Asset) == nil || config.bepusdt == nil || !operation_setting.IsPaymentComplianceConfirmed() {
		common.ApiErrorT(c, "USDT recharge is unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 22*time.Second)
	defer cancel()
	existing, existingOrder, existingErr := model.PendingChainMerchantOrder(ctx, c.GetInt("id"), req.PlanID, n.address, req.Network, req.Asset)
	if existingErr == nil {
		if err := registerMerchantCheckout(ctx, config.bepusdt, existing, existingOrder); err != nil {
			common.ApiErrorT(c, "USDT recharge is unavailable")
			return
		}
		common.ApiSuccess(c, chainUSDTOrderView(existing, existingOrder))
		return
	}
	if !errors.Is(existingErr, gorm.ErrRecordNotFound) {
		common.ApiErrorT(c, "Could not load USDT recharge")
		return
	}
	q, err := quoteChainCheckout(ctx, c.GetInt("id"), req)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	scanner := n.scanner(req.Asset)
	head, err := scanner.Finalized(ctx)
	if err == nil {
		_, err = scanner.Transfers(ctx, n.address, head, head)
	}
	if err != nil {
		common.ApiErrorT(c, "USDT recharge is unavailable")
		return
	}
	topUp, order, err := model.CreateChainMerchantOrder(ctx, c.GetInt("id"), q.base, q.credit.Round(2).Shift(2).IntPart(), q.quota, head+1, n.address, req.Network, req.Asset, q.plan)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if err := registerMerchantCheckout(ctx, config.bepusdt, topUp, order); err != nil {
		common.ApiErrorT(c, "USDT recharge is unavailable")
		return
	}

	common.ApiSuccess(c, chainUSDTOrderView(topUp, order))
}
func GetChainCheckoutOrder(c *gin.Context) {
	topUp, order, err := model.GetChainMerchantOrder(c.Request.Context(), c.GetInt("id"), c.Param("trade"))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.Status(404)
		return
	}
	if err != nil {
		common.ApiErrorT(c, "Could not load USDT recharge")
		return
	}
	common.ApiSuccess(c, chainUSDTOrderView(topUp, order))
}

func registerMerchantCheckout(ctx context.Context, gateway *chainpay.BEpusdt, topUp *model.TopUp, order *model.ChainUSDTOrder) error {
	if order.BEpusdtTradeID != model.ChainUSDTBEpusdtPending {
		return nil
	}
	remaining := topUp.CreateTime + model.SubscriptionPendingOrderTTLSeconds - common.GetTimestamp()
	trade, err := gateway.RegisterAssetOrder(ctx, topUp.TradeNo, order.Address, order.PaymentAmount(), remaining, order.PaymentNetwork(), order.PaymentAsset(), decimal.NewFromInt(1))
	if err != nil {
		return err
	}
	if err := model.RegisterChainUSDTBEpusdtOrder(ctx, topUp.Id, trade); err != nil {
		return err
	}
	order.BEpusdtTradeID = trade
	return nil
}
