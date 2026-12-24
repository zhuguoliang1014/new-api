package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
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

var chainUSDTMarket = chainpay.NewCNYQuoteClient(strings.TrimSpace(os.Getenv("CHAIN_USDT_COINGECKO_API_KEY")))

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
	for _, id := range append(chainpay.USDTNetworks(), "trc20") {
		network := chainUSDTNetwork{}
		var endpoint string
		network.assets = map[string]chainpay.Scanner{}
		switch id {
		case "bep20":
			network.name, network.label = "BSC", "BEP20"
			network.address = strings.TrimSpace(os.Getenv("CHAIN_USDT_EVM_ADDRESS"))
			endpoint = strings.TrimSpace(os.Getenv("CHAIN_USDT_BSC_RPC_URL"))
		case "erc20":
			network.name, network.label = "Ethereum", "ERC20"
			network.address = strings.TrimSpace(os.Getenv("CHAIN_USDT_EVM_ADDRESS"))
			endpoint = strings.TrimSpace(os.Getenv("CHAIN_USDT_ETH_RPC_URL"))
		case "polygon":
			network.name, network.label = "Polygon", "PoS"
			network.address = strings.TrimSpace(os.Getenv("CHAIN_USDT_EVM_ADDRESS"))
			endpoint = strings.TrimSpace(os.Getenv("CHAIN_USDT_POLYGON_RPC_URL"))
		case "arbitrum":
			network.name, network.label = "Arbitrum One", "Arbitrum"
			network.address = strings.TrimSpace(os.Getenv("CHAIN_USDT_EVM_ADDRESS"))
			endpoint = strings.TrimSpace(os.Getenv("CHAIN_USDT_ARBITRUM_RPC_URL"))
		case "trc20":
			network.name, network.label = "TRON", "TRC20"
			network.address = strings.TrimSpace(os.Getenv("CHAIN_USDT_TRON_ADDRESS"))
			endpoint = strings.TrimSpace(os.Getenv("CHAIN_USDT_TRON_RPC_URL"))
		}
		if endpoint != "" {
			for _, asset := range []string{"USDT", "USDC"} {
				if id == "arbitrum" && asset != chainpay.AssetUSDT {
					continue
				}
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
		if id != "trc20" && network.chain != nil && enabled && config.bepusdt.SupportsRecharge() && chainpay.ValidDepositAddress(id, network.address) {
			network.createEnabled = true
		}

		config.networks[id] = network
	}
	return config
}

type chainUSDTNetwork struct {
	name, label, address string
	chain                chainpay.Scanner
	assets               map[string]chainpay.Scanner
	createEnabled        bool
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

func chainCreditUSD(quota int) string {
	if quota == 0 || common.QuotaPerUnit <= 0 {
		return "0"
	}
	return decimal.NewFromInt(int64(quota)).Div(decimal.NewFromFloat(common.QuotaPerUnit)).String()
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
	scope := "order"
	adjustment := "0"
	if base, err := decimal.NewFromString(order.BasePayAmount); err == nil {
		adjustment = order.PaymentAmount().Sub(base).String()
	}
	if order.MerchantStreamID > 0 || order.FiatCents > 0 {
		scope = "merchant"
	}
	view := gin.H{
		"plan_id": order.PlanID, "base_amount": order.BasePayAmount, "adjustment_amount": adjustment, "trade_no": topUp.TradeNo, "address": order.Address, "amount": order.PaymentAmount().String(), "asset": order.PaymentAsset(),
		"network": order.PaymentNetwork(), "address_scope": scope, "credit_usd": chainCreditUSD(order.Quota), "bonus_usd": decimal.New(order.BonusCents, -2).StringFixed(2), "status": status, "expires_at": expiresAt,
		"tx_hash": order.PaidTx, "review_required": order.ReviewRequired, "review_tx": order.ReviewTx,
	}
	if order.FiatCents > 0 {
		if status == common.TopUpStatusPending && !order.ReviewRequired {
			view["pay_url"] = chainUSDTConfig().bepusdt.CheckoutURL(order.BEpusdtTradeID)
		}
		view["amount_cny"] = decimal.New(order.FiatCents, -2).StringFixed(2)
		view["credit_usd"] = decimal.New(topUp.Amount, -2).String()
	}
	return view
}

func chainUSDTQuote(ctx context.Context) (gin.H, decimal.Decimal, error) {
	quote, err := chainUSDTMarket.Quote(ctx)
	if err != nil {
		return nil, decimal.Zero, err
	}
	rate := quote.Rate.String()
	return gin.H{"asset": chainpay.AssetUSDT, "rate": rate, "asset_cny": rate, "usdt_cny": rate, "cny_per_credit": "1", "quote_source": "CoinGecko", "quote_updated_at": quote.UpdatedAt, "precision": 6, "min": 1, "max": 999999.99, "gateway_rate": rate, "recharge_bonus_percent": usdtRechargeBonusPercent}, quote.Rate, nil
}

// The market endpoint has no amount, so disclose the tiers instead of
// advertising a flat percentage while USDT is participating.
func chainUSDTMarketOverview(ctx context.Context) (gin.H, error) {
	info, _, err := chainUSDTQuote(ctx)
	if err != nil {
		return nil, err
	}
	if c := operation_setting.ActiveRechargeCampaign(common.GetTimestamp()); c.USDT {
		info["recharge_bonus_percent"] = 0
		info["recharge_campaign"] = c
	}
	return info, nil
}

func GetChainUSDTQuote(c *gin.Context) {
	networks := enabledUSDTNetworks(chainUSDTConfig())
	network := c.Query("network")
	if c.DefaultQuery("asset", chainpay.AssetUSDT) != chainpay.AssetUSDT || len(networks) == 0 || (network != "" && !slices.Contains(networks, network)) {
		common.ApiErrorT(c, "USDT recharge is unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 7*time.Second)
	defer cancel()
	quote, err := chainUSDTMarketOverview(ctx)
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
	if !valid || !slices.Contains(chainpay.USDTNetworks(), networkID) || asset != chainpay.AssetUSDT {
		common.ApiErrorT(c, "USDT recharge is unavailable")
		return
	}
	topUp, order, err := model.LatestChainAssetOrder(c.Request.Context(), c.GetInt("id"), networkID, asset)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		common.ApiErrorT(c, "Could not load USDT recharge")
		return
	}
	result := gin.H{"enabled": false, "rate": "0", "min": 1, "max": 999999.99, "order": chainUSDTOrderView(topUp, order)}
	networks := make([]gin.H, 0, 4)
	for _, id := range chainpay.USDTNetworks() {
		n := config.networks[id]
		networks = append(networks, gin.H{"id": id, "name": n.name, "label": n.label, "enabled": operation_setting.IsPaymentComplianceConfirmed() && n.createEnabled})
	}
	result["networks"] = networks
	result["assets"], result["asset"], result["precision"] = []gin.H{{"id": asset, "symbol": asset, "enabled": operation_setting.IsPaymentComplianceConfirmed() && selected.createEnabled, "precision": 6, "min": 1, "max": 999999.99}}, asset, 6
	if operation_setting.IsPaymentComplianceConfirmed() && selected.createEnabled && selected.scanner(asset) != nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 7*time.Second)
		defer cancel()
		quote, err := chainUSDTMarketOverview(ctx)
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

func RequestChainUSDTOrder(c *gin.Context) { RequestChainCheckout(c) }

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
		err = model.QueueChainUSDTBEpusdtScan(c.Request.Context(), gateway.ConfirmUSDTNotification, event)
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
	if err != nil {
		return 0, err
	}
	streams, err := model.DueChainMerchantStreams(ctx, common.GetTimestamp(), 24)
	if err != nil {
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
		if order.FiatCents > 0 {
			scanErr = reconcileUSDTRecharge(ctx, order, scanner, false)
		} else {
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
	for _, stream := range streams {
		if err := ctx.Err(); err != nil {
			return checked, errors.Join(failures, err)
		}
		network, ok := networks[stream.Network]
		scanner := network.scanner(stream.Asset)
		var scanErr error
		head, knownHead := heads[stream.Network]
		if !ok || scanner == nil {
			scanErr = fmt.Errorf("crypto %s %s scanner is not configured", stream.Network, stream.Asset)
		} else if !knownHead {
			head, scanErr = scanner.Finalized(ctx)
			if scanErr == nil {
				heads[stream.Network] = head
			}
		}
		through := min(head, stream.NextBlock+chainpay.MaxEVMScanBlocks-1)
		if stream.Network == "trc20" {
			through = min(head, stream.NextBlock+chainpay.MaxTRONScanBlocks-1)
		}
		var transfers []chainpay.Transfer
		if scanErr == nil && through >= stream.NextBlock {
			transfers, scanErr = scanner.Transfers(ctx, stream.Address, stream.NextBlock, through)
		}
		if scanErr == nil {
			scanErr = model.ApplyChainMerchantScan(ctx, stream, through, head, transfers)
		}
		if scanErr != nil {
			deferCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			deferErr := model.DeferChainMerchantCheck(deferCtx, stream, common.GetTimestamp()+30)
			cancel()
			failures = errors.Join(failures, fmt.Errorf("crypto deposit stream %d: %w", stream.ID, scanErr), deferErr)
		}
		checked++
	}
	return checked, failures
}
