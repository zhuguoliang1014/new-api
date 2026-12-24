package controller

import (
	"context"
	"errors"
	"math"
	"regexp"
	"slices"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/chainpay"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const usdtRechargeBonusPercent = 1.5

var usdtCNYPattern = regexp.MustCompile(`^[0-9]{1,6}(\.[0-9]{1,2})?$`)

type chainCheckoutRequest struct {
	RechargeExpectation
	Network          string   `json:"network"`
	Asset            string   `json:"asset"`
	AmountCNY        string   `json:"amount_cny"`
	CreditAmount     string   `json:"credit_amount"` // Previous wallet UI, same 1:1 principal.
	Amount           string   `json:"amount"`        // Reject legacy raw-coin input rather than reinterpreting its units.
	PlanID           int      `json:"plan_id"`
	ExpectedPriceCNY *float64 `json:"expected_price_cny"`
}

type chainCheckoutQuote struct {
	checkout   chainpay.USDTCheckout
	base, rate decimal.Decimal
	credit     model.ChainRechargeCredit
	market     gin.H
}

func quoteChainCheckout(ctx context.Context, req chainCheckoutRequest) (*chainCheckoutQuote, error) {
	if req.Asset != "" && req.Asset != chainpay.AssetUSDT || req.PlanID != 0 || req.ExpectedPriceCNY != nil || req.Amount != "" || req.AmountCNY != "" && req.CreditAmount != "" {
		return nil, common.NewMessage("USDT recharge is unavailable")
	}
	if req.AmountCNY == "" {
		req.AmountCNY = req.CreditAmount
	}
	if !usdtCNYPattern.MatchString(req.AmountCNY) {
		return nil, common.NewMessage("Invalid USDT amount")
	}
	principal, err := decimal.NewFromString(req.AmountCNY)
	if err != nil || principal.LessThan(decimal.NewFromInt(1)) {
		return nil, common.NewMessage("Invalid USDT amount")
	}
	config := chainUSDTConfig()
	networks := enabledUSDTNetworks(config)
	if req.Network == "" && len(networks) > 0 {
		req.Network = networks[0]
	}
	if !slices.Contains(networks, req.Network) || common.QuotaPerUnit <= 0 || math.IsNaN(common.QuotaPerUnit) || math.IsInf(common.QuotaPerUnit, 0) {
		return nil, common.NewMessage("USDT recharge is unavailable")
	}
	market, rate, err := chainUSDTQuote(ctx)
	if err != nil {
		return nil, common.NewMessage("Could not load USDT exchange rate")
	}
	// The USDT promotion is independent of Alipay presets, prices and groups.
	// Round the bonus to wallet cents once, before converting the total to quota.
	percent := usdtRechargeBonusPercent
	campaign := operation_setting.ActiveRechargeCampaign(common.GetTimestamp())
	if campaign.USDT {
		percent = campaign.Percent(principal)
	}
	market["recharge_bonus_percent"] = percent
	bonus := principal.Mul(decimal.NewFromFloat(percent)).Shift(-2).Round(2)
	if err := req.RechargeExpectation.check(principal, bonus); err != nil {
		return nil, err
	}
	total := principal.Add(bonus)
	quota, err := common.WalletQuotaFromDecimalStrict(total.Mul(decimal.NewFromFloat(common.QuotaPerUnit)))
	if err != nil || quota <= 0 {
		return nil, common.NewMessage("Invalid USDT amount")
	}
	return &chainCheckoutQuote{
		checkout: chainpay.USDTCheckout{Network: req.Network, Address: config.networks[req.Network].address, CNY: principal},
		base:     principal.DivRound(rate, 6), rate: rate, market: market,
		credit: model.ChainRechargeCredit{TotalCents: total.Shift(2).IntPart(), BonusCents: bonus.Shift(2).IntPart(), Quota: quota},
	}, nil
}

func enabledUSDTNetworks(config chainUSDTSettings) []string {
	ids := []string{}
	if !operation_setting.IsPaymentComplianceConfirmed() || !config.bepusdt.SupportsRecharge() {
		return ids
	}
	for _, id := range chainpay.USDTNetworks() {
		n := config.networks[id]
		if n.createEnabled && n.chain != nil && chainpay.ValidDepositAddress(id, n.address) {
			ids = append(ids, id)
		}
	}
	return ids
}

func GetChainCheckoutQuote(c *gin.Context) {
	var req chainCheckoutRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	q, err := quoteChainCheckout(ctx, req)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{
		"base_amount": q.base.String(), "asset": chainpay.AssetUSDT, "network": q.checkout.Network, "amount_cny": q.checkout.CNY.StringFixed(2),
		"credit_usd": decimal.New(q.credit.TotalCents, -2).String(), "bonus_usd": decimal.New(q.credit.BonusCents, -2).StringFixed(2), "market": q.market,
	})
}

func RequestChainCheckout(c *gin.Context) {
	var req chainCheckoutRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 22*time.Second)
	defer cancel()
	q, err := quoteChainCheckout(ctx, req)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	config := chainUSDTConfig()
	if _, err := config.networks[q.checkout.Network].chain.Finalized(ctx); err != nil {
		common.ApiErrorT(c, "USDT recharge is unavailable")
		return
	}
	topUp, order, created, err := model.ReserveUSDTRecharge(ctx, c.GetInt("id"), q.checkout, q.base, q.credit)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !created && order.BonusCents != q.credit.BonusCents {
		common.ApiErrorT(c, "A pending order has a different bonus. Complete or cancel it before trying again.")
		return
	}
	if created {
		q.checkout.OrderID = topUp.TradeNo
		remaining := topUp.CreateTime + model.SubscriptionPendingOrderTTLSeconds - common.GetTimestamp()
		checkout, issueErr := config.bepusdt.CreateUSDTRecharge(ctx, q.checkout, q.rate, remaining)
		// Finish the reservation even if the buyer closed their browser.
		saveCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
		defer stop()
		if issueErr != nil {
			if err := model.CloseUSDTRecharge(saveCtx, *order, common.TopUpStatusFailed); err != nil {
				common.SysError("failed to close unbound USDT recharge: " + err.Error())
			}
			common.ApiErrorT(c, "USDT recharge is unavailable")
			return
		}
		if err := model.BindUSDTRecharge(saveCtx, topUp, order, checkout); err != nil {
			common.ApiErrorT(c, "USDT recharge is unavailable")
			return
		}
	}
	if order.BEpusdtTradeID == model.ChainUSDTBEpusdtPending {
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

func reconcileUSDTRecharge(ctx context.Context, order model.ChainUSDTOrder, scanner chainpay.Scanner, cancelRequested bool) error {
	var topUp model.TopUp
	if err := model.DB.WithContext(ctx).Take(&topUp, order.TopUpID).Error; err != nil {
		return err
	}
	if order.FiatCents <= 0 || topUp.PaymentProvider != model.PaymentProviderChainUSDT || order.PaymentAsset() != chainpay.AssetUSDT || order.PlanID != 0 || order.ReviewRequired {
		return model.ErrPaymentMethodMismatch
	}
	now := common.GetTimestamp()
	expires := topUp.CreateTime + model.SubscriptionPendingOrderTTLSeconds
	if topUp.Status != common.TopUpStatusPending {
		return nil
	}
	if order.BEpusdtTradeID == model.ChainUSDTBEpusdtPending {
		if now < expires {
			return model.ErrTopUpStatusInvalid
		}
		return model.CloseUSDTRecharge(ctx, order, common.TopUpStatusExpired)
	}
	checkout := order.USDTCheckout(topUp.TradeNo)
	gateway := chainUSDTConfig().bepusdt
	hash, status, err := gateway.QueryUSDTRecharge(ctx, checkout)
	if err != nil {
		if !cancelRequested && now >= expires+3600 {
			return model.CloseUSDTRecharge(ctx, order, common.TopUpStatusExpired)
		}
		return err
	}
	// Never cancel an order whose transaction is being confirmed. Give delayed
	// finality and unavailable providers an hour past the original deadline.
	if status == chainpay.USDTConfirming {
		if cancelRequested {
			return model.ErrTopUpStatusInvalid
		}
		if now >= expires+3600 {
			return model.CloseUSDTRecharge(ctx, order, common.TopUpStatusExpired)
		}
		return model.DeferChainUSDTCheck(ctx, order, now+15)
	}
	if status != chainpay.USDTPaid {
		if status == chainpay.USDTPending {
			if !cancelRequested && now < expires {
				return model.DeferChainUSDTCheck(ctx, order, now+15)
			}
			if err := gateway.CancelUSDTRecharge(ctx, checkout.TradeID); err != nil && (cancelRequested || now < expires+3600) {
				return err
			}
		}
		next := common.TopUpStatusFailed
		if cancelRequested {
			next = common.TopUpStatusCanceled
		} else if now >= expires {
			next = common.TopUpStatusExpired
		}
		return model.CloseUSDTRecharge(ctx, order, next)
	}
	verifier, ok := scanner.(interface {
		VerifiedUSDTTransfer(context.Context, string, string, decimal.Decimal) (chainpay.Transfer, error)
	})
	if !ok {
		return errors.New("USDT receipt verification is unavailable")
	}
	transfer, err := verifier.VerifiedUSDTTransfer(ctx, order.Address, hash, checkout.Amount)
	if err != nil {
		return err
	}
	return model.ApplyChainUSDTScan(ctx, order, transfer.Block, transfer.Block, []chainpay.Transfer{transfer})
}

// The same verified payment path serves both scheduled and user-initiated
// resolution. A chain checkout can never be replaced by a fiat payment link.
func resolveUSDTOrder(ctx context.Context, topUp *model.TopUp, cancelRequested bool) (string, error) {
	_, order, err := model.GetChainMerchantOrder(ctx, topUp.UserId, topUp.TradeNo)
	if err != nil {
		return "", err
	}
	if topUp.Status != common.TopUpStatusPending || order.FiatCents <= 0 {
		return "", model.ErrTopUpStatusInvalid
	}
	scanner := chainUSDTConfig().networks[order.Network].chain
	if err := reconcileUSDTRecharge(ctx, *order, scanner, cancelRequested); err != nil {
		return "", err
	}
	var updated model.TopUp
	if err := model.DB.WithContext(ctx).Select("status").Take(&updated, topUp.Id).Error; err != nil {
		return "", err
	}
	if cancelRequested && updated.Status != common.TopUpStatusSuccess && updated.Status != common.TopUpStatusCanceled {
		return "", model.ErrTopUpStatusInvalid
	}
	return updated.Status, nil
}
