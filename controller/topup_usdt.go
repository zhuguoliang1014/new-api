package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/chainpay"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	minUSDTPayment = 1
	maxUSDTPayment = 100
)

var usdtAmountPattern = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9]{1,2})?$`)
var chainUSDTMarket = chainpay.NewCNYQuoteClient(strings.TrimSpace(os.Getenv("CHAIN_USDT_COINGECKO_API_KEY")))

var chainUSDTConfig = sync.OnceValue(func() chainUSDTSettings {
	config := chainUSDTSettings{}
	gatewayURL := strings.TrimSpace(os.Getenv("CHAIN_USDT_BEPUSDT_URL"))
	gatewayToken := strings.TrimSpace(os.Getenv("CHAIN_USDT_BEPUSDT_TOKEN"))
	gatewaySite := strings.TrimSpace(os.Getenv("CHAIN_USDT_BEPUSDT_SITE_URL"))
	useBEpusdt := gatewayURL != "" || gatewayToken != "" || gatewaySite != ""
	if useBEpusdt {
		var err error
		config.bepusdt, err = chainpay.NewBEpusdt(gatewayURL, gatewayToken, gatewaySite)
		if err != nil {
			common.SysError(err.Error())
		}
	}
	rpcURL := strings.TrimSpace(os.Getenv("CHAIN_USDT_BSC_RPC_URL"))
	enabled := strings.EqualFold(strings.TrimSpace(os.Getenv("CHAIN_USDT_ENABLED")), "true")
	if rpcURL == "" && !enabled {
		return config
	}
	var err error
	config.chain, err = chainpay.NewBSC(rpcURL)
	if err != nil {
		common.SysError(err.Error())
		return config
	}
	if !enabled || (useBEpusdt && config.bepusdt == nil) {
		return config
	}
	config.xpub = strings.TrimSpace(os.Getenv("CHAIN_USDT_BSC_XPUB"))
	if _, err := chainpay.DepositAddress(config.xpub, 1); err != nil {
		common.SysError(err.Error())
		return config
	}
	config.createEnabled = true
	return config
})

type chainUSDTSettings struct {
	chain         *chainpay.BSC
	bepusdt       *chainpay.BEpusdt
	xpub          string
	createEnabled bool
}

func chainUSDTPaymentEnabled() bool {
	return operation_setting.IsPaymentComplianceConfirmed() && chainUSDTConfig().createEnabled
}

func chainUSDTOrderView(topUp *model.TopUp, order *model.ChainUSDTOrder) gin.H {
	if topUp == nil || order.BEpusdtTradeID == model.ChainUSDTBEpusdtPending {
		return nil
	}
	expiresAt := topUp.CreateTime + model.SubscriptionPendingOrderTTLSeconds
	status := topUp.Status
	if status == common.TopUpStatusPending && expiresAt <= common.GetTimestamp() {
		status = common.TopUpStatusExpired
	}
	return gin.H{
		"trade_no": topUp.TradeNo, "address": order.Address, "amount": decimal.New(order.PayCents, -2).StringFixed(2),
		"credit_usd": decimal.New(topUp.Amount, -2).StringFixed(2), "status": status, "expires_at": expiresAt,
		"tx_hash": order.PaidTx, "review_required": order.ReviewRequired, "review_tx": order.ReviewTx,
	}
}

// chainUSDTQuote converts a provider USDT/CNY price using the site's current online recharge price.
func chainUSDTQuote(ctx context.Context, userID int) (gin.H, decimal.Decimal, error) {
	quote, err := chainUSDTMarket.Quote(ctx)
	if err != nil {
		return nil, decimal.Zero, err
	}
	group, err := model.GetUserGroup(userID, true)
	if err != nil {
		return nil, decimal.Zero, err
	}
	ratio := common.GetTopupGroupRatio(group)
	if ratio == 0 {
		ratio = 1
	}
	price := operation_setting.Price
	if math.IsNaN(price) || math.IsInf(price, 0) || price <= 0 || math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio <= 0 {
		return nil, decimal.Zero, errors.New("invalid USDT recharge pricing")
	}
	unitPrice := decimal.NewFromFloat(price).Mul(decimal.NewFromFloat(ratio))
	creditRate, err := chainpay.CreditRateFromCNY(quote.Rate, unitPrice)
	if err != nil {
		return nil, decimal.Zero, err
	}
	return gin.H{"rate": creditRate.String(), "usdt_cny": quote.Rate.String(), "cny_per_credit": unitPrice.String(), "quote_source": "CoinGecko", "quote_updated_at": quote.UpdatedAt}, creditRate, nil
}

func GetChainUSDTQuote(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 7*time.Second)
	defer cancel()
	quote, _, err := chainUSDTQuote(ctx, c.GetInt("id"))
	if err != nil {
		common.ApiErrorT(c, "Could not load USDT exchange rate")
		return
	}
	common.ApiSuccess(c, quote)
}

func GetChainUSDTOrder(c *gin.Context) {
	topUp, order, err := model.LatestChainUSDTOrder(c.Request.Context(), c.GetInt("id"))
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		common.ApiErrorT(c, "Could not load USDT recharge")
		return
	}
	result := gin.H{"enabled": false, "rate": "0", "min": minUSDTPayment, "max": maxUSDTPayment, "order": chainUSDTOrderView(topUp, order)}
	if chainUSDTPaymentEnabled() {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 7*time.Second)
		defer cancel()
		quote, _, err := chainUSDTQuote(ctx, c.GetInt("id"))
		if err == nil {
			for key, value := range quote {
				result[key] = value
			}
			result["enabled"] = true
		} else {
			result["rate_error"] = true
		}
	}
	common.ApiSuccess(c, result)
}

func RequestChainUSDTOrder(c *gin.Context) {
	if !chainUSDTPaymentEnabled() {
		common.ApiErrorT(c, "USDT recharge is unavailable")
		return
	}
	var req struct {
		Amount string `json:"amount"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || !usdtAmountPattern.MatchString(req.Amount) {
		common.ApiErrorT(c, "Invalid USDT amount")
		return
	}
	amount, err := decimal.NewFromString(req.Amount)
	if err != nil || amount.LessThan(decimal.NewFromInt(minUSDTPayment)) || amount.GreaterThan(decimal.NewFromInt(maxUSDTPayment)) {
		common.ApiErrorT(c, "Invalid USDT amount")
		return
	}
	config := chainUSDTConfig()
	// Existing pending orders retain their original quote, even when the market feed is unavailable.
	existing, existingOrder, existingErr := model.LatestChainUSDTOrder(c.Request.Context(), c.GetInt("id"))
	if existingErr != nil && !errors.Is(existingErr, gorm.ErrRecordNotFound) {
		common.ApiErrorT(c, "Could not load USDT recharge")
		return
	}
	if existingErr == nil && existing.Status == common.TopUpStatusPending && existing.CreateTime+model.SubscriptionPendingOrderTTLSeconds > common.GetTimestamp() && existingOrder.BEpusdtTradeID != model.ChainUSDTBEpusdtPending {
		common.ApiSuccess(c, chainUSDTOrderView(existing, existingOrder))
		return
	}
	quoteCtx, quoteCancel := context.WithTimeout(c.Request.Context(), 7*time.Second)
	_, rate, quoteErr := chainUSDTQuote(quoteCtx, c.GetInt("id"))
	quoteCancel()
	if quoteErr != nil {
		common.ApiErrorT(c, "Could not load USDT exchange rate")
		return
	}
	credit := amount.Mul(rate).Round(2)
	if common.QuotaPerUnit <= 0 || math.IsNaN(common.QuotaPerUnit) || math.IsInf(common.QuotaPerUnit, 0) {
		common.ApiErrorT(c, "USDT recharge is unavailable")
		return
	}
	quota, err := common.WalletQuotaFromDecimalStrict(credit.Mul(decimal.NewFromFloat(common.QuotaPerUnit)))
	if err != nil || quota <= 0 {
		common.ApiErrorT(c, "Invalid USDT amount")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 16*time.Second)
	defer cancel()
	head, err := config.chain.Finalized(ctx)
	if err == nil {
		// Probe the exact RPC capability before exposing a payable address.
		_, err = config.chain.Transfers(ctx, chainpay.USDTContract, head, head)
	}
	if err != nil {
		common.SysError(fmt.Sprintf("USDT order RPC unavailable: %v", err))
		common.ApiErrorT(c, "USDT recharge is unavailable")
		return
	}
	topUp, order, err := model.CreateChainUSDTOrder(ctx, c.GetInt("id"), amount.Shift(2).IntPart(), credit.Shift(2).IntPart(), quota, head+1, config.xpub, config.bepusdt != nil)
	if err != nil {
		if errors.Is(err, model.ErrWalletQuotaLimitExceeded) {
			common.ApiError(c, err)
			return
		}
		common.SysError(fmt.Sprintf("USDT order creation failed: %v", err))
		common.ApiErrorT(c, "USDT recharge is unavailable")
		return
	}
	if order.BEpusdtTradeID == model.ChainUSDTBEpusdtPending {
		if config.bepusdt == nil {
			common.ApiErrorT(c, "USDT recharge is unavailable")
			return
		}
		remaining := topUp.CreateTime + model.SubscriptionPendingOrderTTLSeconds - common.GetTimestamp()
		tradeID, err := config.bepusdt.RegisterOrder(ctx, topUp.TradeNo, order.Address, decimal.New(order.PayCents, -2), remaining)
		if err == nil {
			err = model.RegisterChainUSDTBEpusdtOrder(ctx, topUp.Id, tradeID)
		}
		if err != nil {
			common.SysError(fmt.Sprintf("USDT order %s BEpusdt registration: %v", topUp.TradeNo, err))
			common.ApiErrorT(c, "USDT recharge is unavailable")
			return
		}
		order.BEpusdtTradeID = tradeID
	}
	common.ApiSuccess(c, chainUSDTOrderView(topUp, order))
}

func BEpusdtUSDTNotify(c *gin.Context) {
	gateway := chainUSDTConfig().bepusdt
	if gateway == nil {
		c.Status(http.StatusNotFound)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10))
	if err != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	event, err := gateway.VerifyNotification(body)
	if err != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	if event.Status == 2 {
		err = model.QueueChainUSDTBEpusdtScan(c.Request.Context(), event)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				c.Status(http.StatusNotFound)
			} else {
				c.Status(http.StatusServiceUnavailable)
			}
			return
		}
	}
	c.String(http.StatusOK, "ok")
}

type chainUSDTReconcileHandler struct{}

func (chainUSDTReconcileHandler) Type() string            { return "chain_usdt_reconcile" }
func (chainUSDTReconcileHandler) Enabled() bool           { return chainUSDTConfig().chain != nil }
func (chainUSDTReconcileHandler) Interval() time.Duration { return 15 * time.Second }
func (chainUSDTReconcileHandler) NewPayload() any         { return nil }
func (chainUSDTReconcileHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	checked, err := reconcileChainUSDT(ctx, chainUSDTConfig().chain)
	status := model.SystemTaskStatusSucceeded
	if err != nil {
		status = model.SystemTaskStatusFailed
	}
	finishSystemTaskHandler(task, runnerID, status, gin.H{"checked": checked}, err)
}

func reconcileChainUSDT(ctx context.Context, chain *chainpay.BSC) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	orders, err := model.DueChainUSDTOrders(ctx, common.GetTimestamp(), 24)
	if err != nil || len(orders) == 0 {
		return 0, err
	}
	head, err := chain.Finalized(ctx)
	if err != nil {
		return 0, err
	}
	var failures error
	checked := 0
	for _, order := range orders {
		if err := ctx.Err(); err != nil {
			return checked, errors.Join(failures, err)
		}
		through := min(head, order.NextBlock+499)
		var transfers []chainpay.Transfer
		var scanErr error
		if through >= order.NextBlock {
			transfers, scanErr = chain.Transfers(ctx, order.Address, order.NextBlock, through)
		}
		if scanErr == nil {
			scanErr = model.ApplyChainUSDTScan(ctx, order, through, head, transfers)
		}
		if scanErr != nil {
			deferErr := model.DeferChainUSDTCheck(ctx, order, common.GetTimestamp()+30)
			failures = errors.Join(failures, fmt.Errorf("USDT order %d scan: %w", order.TopUpID, scanErr), deferErr)
		}
		checked++
	}
	return checked, failures
}
