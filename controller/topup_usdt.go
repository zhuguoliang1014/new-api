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
	minUSDTPayment = 0.001
	maxUSDTPayment = 1000
)

var usdtAmountPattern = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,8})?$`)
var chainUSDTMarket = chainpay.NewCNYQuoteClient(strings.TrimSpace(os.Getenv("CHAIN_USDT_COINGECKO_API_KEY")))

var chainAssetMarkets = func() map[string]*chainpay.CNYQuoteClient {
	clients := map[string]*chainpay.CNYQuoteClient{}
	for _, asset := range []string{"USDC"} {
		client, err := chainpay.NewAssetCNYQuoteClient(asset, strings.TrimSpace(os.Getenv("CHAIN_USDT_COINGECKO_API_KEY")))
		if err == nil {
			clients[asset] = client
		}
	}
	return clients
}()
var chainUSDTConfig = sync.OnceValue(loadChainUSDTSettings)

func loadChainUSDTSettings() chainUSDTSettings {
	config := chainUSDTSettings{networks: map[string]chainUSDTNetwork{}}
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
	enabled := strings.EqualFold(strings.TrimSpace(os.Getenv("CHAIN_USDT_ENABLED")), "true")
	evmBranch := strings.TrimSpace(os.Getenv("CHAIN_USDT_BSC_XPUB"))
	for _, id := range []string{"bep20", "erc20", "polygon", "trc20"} {
		network := chainUSDTNetwork{}
		var endpoint string
		network.assets = map[string]chainpay.Scanner{}
		switch id {
		case "bep20":
			network.name, network.label, network.xpub = "BSC", "BEP20", evmBranch
			endpoint = strings.TrimSpace(os.Getenv("CHAIN_USDT_BSC_RPC_URL"))
		case "erc20":
			network.name, network.label = "Ethereum", "ERC20"
			network.xpub = strings.TrimSpace(os.Getenv("CHAIN_USDT_ETH_XPUB"))
			if network.xpub == "" {
				network.xpub = evmBranch
			}
			endpoint = strings.TrimSpace(os.Getenv("CHAIN_USDT_ETH_RPC_URL"))
		case "polygon":
			network.name, network.label = "Polygon", "PoS"
			network.xpub = strings.TrimSpace(os.Getenv("CHAIN_USDT_POLYGON_XPUB"))
			if network.xpub == "" {
				network.xpub = evmBranch
			}
			endpoint = strings.TrimSpace(os.Getenv("CHAIN_USDT_POLYGON_RPC_URL"))
		case "trc20":
			network.name, network.label = "TRON", "TRC20"
			network.xpub = strings.TrimSpace(os.Getenv("CHAIN_USDT_TRON_XPUB"))
			endpoint = strings.TrimSpace(os.Getenv("CHAIN_USDT_TRON_RPC_URL"))
		}
		if endpoint != "" {
			for _, asset := range []string{"USDT", "USDC"} {
				var scanner chainpay.Scanner
				var err error
				if id == "trc20" {
					if asset != "USDT" {
						continue
					}
					var tron *chainpay.TRON
					tron, err = chainpay.NewTRON(endpoint, strings.TrimSpace(os.Getenv("CHAIN_USDT_TRON_API_KEY")))
					if err == nil {
						scanner = tron
					}
				} else {
					scanner, err = chainpay.NewAssetScanner(endpoint, id, asset)
				}
				if err != nil {
					common.SysError(fmt.Sprintf("Crypto %s %s configuration: %v", id, asset, err))
					continue
				}
				network.assets[asset] = scanner
			}
		}
		network.chain = network.assets["USDT"]
		if network.chain != nil && enabled && (!useBEpusdt || config.bepusdt != nil) && network.xpub != "" {
			if _, err := chainpay.DepositAddressForNetwork(network.xpub, 1, id); err == nil {
				network.createEnabled = true
			} else {
				common.SysError(fmt.Sprintf("Crypto %s wallet configuration: %v", id, err))
			}
		}
		config.networks[id] = network
	}
	return config
}

type chainUSDTNetwork struct {
	name, label, xpub string
	chain             chainpay.Scanner
	assets            map[string]chainpay.Scanner
	createEnabled     bool
}

type chainUSDTSettings struct {
	bepusdt  *chainpay.BEpusdt
	networks map[string]chainUSDTNetwork
}

func (n chainUSDTNetwork) scanner(asset string) chainpay.Scanner {
	if n.assets != nil {
		return n.assets[asset]
	}
	if asset == "USDT" {
		return n.chain
	}
	return nil
}

func chainUSDTPaymentEnabled() bool {
	if !operation_setting.IsPaymentComplianceConfirmed() {
		return false
	}
	for _, network := range chainUSDTConfig().networks {
		if network.createEnabled {
			return true
		}
	}
	return false
}

func chainUSDTOrderView(topUp *model.TopUp, order *model.ChainUSDTOrder) gin.H {
	if topUp == nil || order == nil || order.BEpusdtTradeID == model.ChainUSDTBEpusdtPending {
		return nil
	}
	expiresAt := topUp.CreateTime + model.SubscriptionPendingOrderTTLSeconds
	status := topUp.Status
	if status == common.TopUpStatusPending && expiresAt <= common.GetTimestamp() {
		status = common.TopUpStatusExpired
	}
	return gin.H{
		"trade_no": topUp.TradeNo, "address": order.Address, "amount": order.PaymentAmount().String(), "asset": order.PaymentAsset(),
		"network": order.PaymentNetwork(), "credit_usd": decimal.NewFromInt(int64(order.Quota)).Div(decimal.NewFromFloat(common.QuotaPerUnit)).String(), "status": status, "expires_at": expiresAt,
		"tx_hash": order.PaidTx, "review_required": order.ReviewRequired, "review_tx": order.ReviewTx,
	}
}

// chainUSDTQuote converts a provider USDT/CNY price using the site's current online recharge price.
func chainUSDTQuote(ctx context.Context, userID int) (gin.H, decimal.Decimal, error) {
	return chainAssetQuote(ctx, userID, "USDT")
}

func chainAssetQuote(ctx context.Context, userID int, asset string) (gin.H, decimal.Decimal, error) {
	client := chainUSDTMarket
	if asset != "USDT" {
		client = chainAssetMarkets[asset]
	}
	if client == nil {
		return nil, decimal.Zero, errors.New("unsupported crypto asset")
	}
	quote, err := client.Quote(ctx)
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
	creditRate := quote.Rate.DivRound(unitPrice, 12)
	result := gin.H{"asset": asset, "rate": creditRate.String(), "asset_cny": quote.Rate.String(), "cny_per_credit": unitPrice.String(), "quote_source": "CoinGecko", "quote_updated_at": quote.UpdatedAt, "precision": 3, "min": minUSDTPayment, "max": float64(maxUSDTPayment), "gateway_rate": "1"}
	if asset == "USDT" {
		result["usdt_cny"] = quote.Rate.String()
	}

	return result, creditRate, nil
}

func GetChainUSDTQuote(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 7*time.Second)
	defer cancel()
	quote, _, err := chainAssetQuote(ctx, c.GetInt("id"), c.DefaultQuery("asset", "USDT"))
	if err != nil {
		common.ApiErrorT(c, "Could not load USDT exchange rate")
		return
	}
	common.ApiSuccess(c, quote)
}

func GetChainUSDTOrder(c *gin.Context) {
	networkID := c.DefaultQuery("network", "bep20")
	asset := c.DefaultQuery("asset", "USDT")
	config := chainUSDTConfig()
	selected, valid := config.networks[networkID]
	if !valid || (asset != "USDT" && asset != "USDC") {
		common.ApiErrorT(c, "USDT recharge is unavailable")
		return
	}
	topUp, order, err := model.LatestChainAssetOrder(c.Request.Context(), c.GetInt("id"), networkID, asset)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		common.ApiErrorT(c, "Could not load USDT recharge")
		return
	}
	result := gin.H{"enabled": false, "rate": "0", "min": minUSDTPayment, "max": maxUSDTPayment, "order": chainUSDTOrderView(topUp, order)}
	networks := make([]gin.H, 0, 4)
	for _, id := range []string{"bep20", "erc20", "polygon", "trc20"} {
		n := config.networks[id]
		networks = append(networks, gin.H{"id": id, "name": n.name, "label": n.label, "enabled": operation_setting.IsPaymentComplianceConfirmed() && n.createEnabled})
	}
	result["networks"] = networks
	assets := make([]gin.H, 0, 3)
	for _, symbol := range []string{"USDT", "USDC"} {
		if selected.scanner(symbol) == nil {
			continue
		}
		precision := 3
		assets = append(assets, gin.H{"id": symbol, "symbol": symbol, "enabled": operation_setting.IsPaymentComplianceConfirmed() && selected.createEnabled, "precision": precision, "min": minUSDTPayment, "max": maxUSDTPayment})
	}
	result["assets"], result["asset"], result["precision"] = assets, asset, 3
	if operation_setting.IsPaymentComplianceConfirmed() && selected.createEnabled && selected.scanner(asset) != nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 7*time.Second)
		defer cancel()
		quote, _, err := chainAssetQuote(ctx, c.GetInt("id"), asset)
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
		Amount  string `json:"amount"`
		Network string `json:"network"`
		Asset   string `json:"asset"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || !usdtAmountPattern.MatchString(req.Amount) {
		common.ApiErrorT(c, "Invalid USDT amount")
		return
	}
	amount, err := decimal.NewFromString(req.Amount)
	if err != nil || !amount.IsPositive() || amount.GreaterThan(decimal.NewFromInt(maxUSDTPayment)) {
		common.ApiErrorT(c, "Invalid USDT amount")
		return
	}
	config := chainUSDTConfig()
	if req.Network == "" {
		req.Network = "bep20"
	}
	if req.Asset == "" {
		req.Asset = "USDT"
	}
	network, valid := config.networks[req.Network]
	scanner := network.scanner(req.Asset)
	if !valid || !network.createEnabled || scanner == nil {
		common.ApiErrorT(c, "USDT recharge is unavailable")
		return
	}
	precision := int32(3)
	if amount.Exponent() < -precision || amount.LessThan(decimal.NewFromFloat(minUSDTPayment)) {
		common.ApiErrorT(c, "Invalid USDT amount")
		return
	}
	// Existing pending orders retain their original quote, even when the market feed is unavailable.
	existing, existingOrder, existingErr := model.LatestChainAssetOrder(c.Request.Context(), c.GetInt("id"), req.Network, req.Asset)
	if existingErr != nil && !errors.Is(existingErr, gorm.ErrRecordNotFound) {
		common.ApiErrorT(c, "Could not load USDT recharge")
		return
	}
	if existingErr == nil && existing.Status == common.TopUpStatusPending && existing.CreateTime+model.SubscriptionPendingOrderTTLSeconds > common.GetTimestamp() && existingOrder.BEpusdtTradeID != model.ChainUSDTBEpusdtPending {
		common.ApiSuccess(c, chainUSDTOrderView(existing, existingOrder))
		return
	}
	quoteCtx, quoteCancel := context.WithTimeout(c.Request.Context(), 7*time.Second)
	quote, rate, quoteErr := chainAssetQuote(quoteCtx, c.GetInt("id"), req.Asset)
	quoteCancel()
	if quoteErr != nil {
		common.ApiErrorT(c, "Could not load USDT exchange rate")
		return
	}
	if amount.LessThan(decimal.NewFromFloat(quote["min"].(float64))) || amount.GreaterThan(decimal.NewFromFloat(quote["max"].(float64))) {
		common.ApiErrorT(c, "Invalid USDT amount")
		return
	}
	credit := amount.Mul(rate)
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
	probeAddress, err := chainpay.DepositAddressForNetwork(network.xpub, 1, req.Network)
	if err != nil {
		common.ApiErrorT(c, "USDT recharge is unavailable")
		return
	}
	head, err := scanner.Finalized(ctx)
	if err == nil {
		// Probe the exact RPC capability before exposing a payable address.
		_, err = scanner.Transfers(ctx, probeAddress, head, head)
	}
	if err != nil {
		common.SysError(fmt.Sprintf("USDT order RPC unavailable: %v", err))
		common.ApiErrorT(c, "USDT recharge is unavailable")
		return
	}
	topUp, order, err := model.CreateChainAssetOrder(ctx, c.GetInt("id"), amount, credit.Round(2).Shift(2).IntPart(), quota, head+1, network.xpub, config.bepusdt != nil, req.Network, req.Asset)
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
		tradeID, err := config.bepusdt.RegisterAssetOrder(ctx, topUp.TradeNo, order.Address, order.PaymentAmount(), remaining, order.PaymentNetwork(), order.PaymentAsset(), decimal.RequireFromString(quote["gateway_rate"].(string)))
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

func (chainUSDTReconcileHandler) Type() string { return "chain_usdt_reconcile" }
func (chainUSDTReconcileHandler) Enabled() bool {
	for _, n := range chainUSDTConfig().networks {
		if n.chain != nil {
			return true
		}
	}
	return false
}
func (chainUSDTReconcileHandler) Interval() time.Duration { return 15 * time.Second }
func (chainUSDTReconcileHandler) NewPayload() any         { return nil }
func (chainUSDTReconcileHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	checked, err := reconcileChainUSDT(ctx, chainUSDTConfig().networks)
	status := model.SystemTaskStatusSucceeded
	if err != nil {
		status = model.SystemTaskStatusFailed
	}
	finishSystemTaskHandler(task, runnerID, status, gin.H{"checked": checked}, err)
}

func reconcileChainUSDT(ctx context.Context, networks map[string]chainUSDTNetwork) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	orders, err := model.DueChainUSDTOrders(ctx, common.GetTimestamp(), 24)
	if err != nil || len(orders) == 0 {
		return 0, err
	}
	var failures error
	checked := 0
	heads := map[string]int64{}
	for _, order := range orders {
		if err := ctx.Err(); err != nil {
			return checked, errors.Join(failures, err)
		}
		id := order.PaymentNetwork()
		network, ok := networks[id]
		scanner := network.scanner(order.PaymentAsset())
		var scanErr error
		head, knownHead := heads[id]
		if !ok || scanner == nil {
			scanErr = fmt.Errorf("USDT %s scanner is not configured", id)
		} else if !knownHead {
			head, scanErr = scanner.Finalized(ctx)
			if scanErr == nil {
				heads[id] = head
			}
		}
		through := min(head, order.NextBlock+499)
		if id == "trc20" {
			through = min(head, order.NextBlock+chainpay.MaxTRONScanBlocks-1)
		}
		var transfers []chainpay.Transfer
		if scanErr == nil && through >= order.NextBlock {
			transfers, scanErr = scanner.Transfers(ctx, order.Address, order.NextBlock, through)
		}
		if scanErr == nil {
			scanErr = model.ApplyChainUSDTScan(ctx, order, through, head, transfers)
		}
		if scanErr != nil {
			// Persist backoff even when this scan exhausted the shared deadline,
			// otherwise the same unreachable network can monopolize every run.
			deferCtx, deferCancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			deferErr := model.DeferChainUSDTCheck(deferCtx, order, common.GetTimestamp()+30)
			deferCancel()
			failures = errors.Join(failures, fmt.Errorf("USDT %s order %d scan: %w", id, order.TopUpID, scanErr), deferErr)
		}
		checked++
	}
	return checked, failures
}
