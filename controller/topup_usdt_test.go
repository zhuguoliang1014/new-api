package controller

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/chainpay"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/btcsuite/btcd/btcutil/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Only external chain reads and HTTP transport are replaced. Address derivation,
// pricing, handlers and order persistence all run against their real implementations.
type usdtHandlerScanner struct {
	head       int64
	headCalls  int
	probeCalls int
}

func (s *usdtHandlerScanner) Finalized(context.Context) (int64, error) {
	s.headCalls++
	return s.head, nil
}

func (s *usdtHandlerScanner) Transfers(context.Context, string, int64, int64) ([]chainpay.Transfer, error) {
	s.probeCalls++
	return nil, nil
}

type usdtQuoteTransport struct {
	target    *url.URL
	transport http.RoundTripper
}

func (rt usdtQuoteTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Host != "api.coingecko.com" || request.URL.Path != "/api/v3/simple/price" {
		return rt.transport.RoundTrip(request)
	}
	forwarded := request.Clone(request.Context())
	forwarded.URL.Scheme, forwarded.URL.Host = rt.target.Scheme, rt.target.Host
	forwarded.Host = rt.target.Host
	return rt.transport.RoundTrip(forwarded)
}

type usdtHandlerFixture struct {
	db            *gorm.DB
	user          model.User
	settings      chainUSDTSettings
	scanners      map[string]*usdtHandlerScanner
	quoteCNY      map[string]string
	quoteRequests atomic.Int32
}

func newUSDTHandlerFixture(t *testing.T) *usdtHandlerFixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	previousMaster := common.IsMasterNode
	previousRedis, previousQuota := common.RedisEnabled, common.QuotaPerUnit
	previousPrice, previousRatios := operation_setting.Price, common.TopupGroupRatio2JSONString()
	previousConfig, previousMarket, previousTransport := chainUSDTConfig, chainUSDTMarket, http.DefaultTransport
	previousHealth := chainPaymentHealth
	chainPaymentHealth = &chainNetworkHealthCache{}
	previousAssetMarkets := chainAssetMarkets
	previousGinMode := gin.Mode()
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousType, previousLogType)
		common.IsMasterNode = previousMaster
		common.RedisEnabled, common.QuotaPerUnit = previousRedis, previousQuota
		operation_setting.Price = previousPrice
		assert.NoError(t, common.UpdateTopupGroupRatioByJSONString(previousRatios))
		chainUSDTConfig, chainUSDTMarket, http.DefaultTransport = previousConfig, previousMarket, previousTransport
		chainAssetMarkets = previousAssetMarkets
		chainPaymentHealth = previousHealth
		gin.SetMode(previousGinMode)
		assert.NoError(t, sqlDB.Close())
	})
	model.DB = db
	common.SetMainDatabaseType(common.DatabaseType("sqlite"))
	// Initialize the model package's dialect-specific column names through its
	// public initializer, sharing this SQLite fixture without startup migrations.
	t.Setenv("LOG_SQL_DSN", "")
	common.IsMasterNode = false
	require.NoError(t, model.InitLogDB())
	common.IsMasterNode = previousMaster
	common.RedisEnabled, common.QuotaPerUnit = false, 500000
	operation_setting.Price = 5
	require.NoError(t, common.UpdateTopupGroupRatioByJSONString(`{"usdt-test":1.2}`))
	confirmPaymentComplianceForTest(t)
	gin.SetMode(gin.TestMode)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.TopUp{}, &model.ChainUSDTOrder{}, &model.ChainMerchantStream{}, &model.ChainPaymentSlot{}))
	f := &usdtHandlerFixture{
		db: db, user: model.User{Username: "usdt-handler", Group: "usdt-test", Status: common.UserStatusEnabled, Quota: 73},
		settings: chainUSDTSettings{networks: map[string]chainUSDTNetwork{}},
		scanners: map[string]*usdtHandlerScanner{},
		quoteCNY: map[string]string{"tether": "7.8", "usd-coin": "7.8"},
	}
	require.NoError(t, db.Create(&f.user).Error)
	// Public, synthetic test seed. No production wallet material is used.
	for i, network := range []string{"bep20", "erc20", "polygon", "trc20"} {
		key, err := hdkeychain.NewMaster([]byte("controller USDT synthetic fixture"), &chaincfg.MainNetParams)
		require.NoError(t, err)
		for _, child := range []uint32{hdkeychain.HardenedKeyStart + 44, hdkeychain.HardenedKeyStart + 60, hdkeychain.HardenedKeyStart + uint32(i), 0} {
			key, err = key.Derive(child)
			require.NoError(t, err)
		}
		public, err := key.Neuter()
		require.NoError(t, err)
		assets := map[string]chainpay.Scanner{}
		for _, asset := range []string{"USDT", "USDC"} {
			if network == "trc20" && asset != "USDT" {
				continue
			}
			scanner := &usdtHandlerScanner{head: int64(100 + i*100)}
			f.scanners[network+"/"+asset], assets[asset] = scanner, scanner
		}
		f.scanners[network] = f.scanners[network+"/USDT"]
		label := strings.ToUpper(network)
		if network == "polygon" {
			label = "PoS"
		}
		f.settings.networks[network] = chainUSDTNetwork{
			address: func() string {
				if network == "trc20" {
					return "TUEZSdKsoDHQMeZwihtdoBiN46zxhGWYdH"
				}
				return "0x70997970c51812dc3a010c7d01b50e0d17dc79c8"
			}(),
			name:  map[string]string{"bep20": "BNB Smart Chain", "erc20": "Ethereum", "polygon": "Polygon", "trc20": "TRON"}[network],
			label: label, xpub: public.String(), chain: assets["USDT"], assets: assets, createEnabled: true,
		}
	}
	gatewayIDs := map[string]string{}
	gatewayServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		require.NoError(t, common.DecodeJson(r.Body, &req))
		orderID := req["order_id"].(string)
		id := gatewayIDs[orderID]
		if id == "" {
			id = fmt.Sprintf("FixtureTrade%06d", len(gatewayIDs)+1)
			gatewayIDs[orderID] = id
		}
		w.Header().Set("Content-Type", "application/json")
		body, err := common.Marshal(map[string]any{"status_code": 200, "data": map[string]any{"trade_id": id, "order_id": orderID, "token": req["address"], "trade_type": req["trade_type"], "fiat": "USD", "amount": req["amount"], "actual_amount": req["amount"], "expiration_time": 1800, "status": 1}})
		require.NoError(t, err)
		_, _ = w.Write(body)
	}))
	t.Cleanup(gatewayServer.Close)
	f.settings.bepusdt, err = chainpay.NewBEpusdt(gatewayServer.URL, "fixture-gateway-token-at-least-32-characters", "http://127.0.0.1")
	require.NoError(t, err)
	chainUSDTConfig = func() chainUSDTSettings { return f.settings }
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.quoteRequests.Add(1)
		assert.Equal(t, http.MethodGet, r.Method)
		coinID := r.URL.Query().Get("ids")
		price, ok := f.quoteCNY[coinID]
		if !assert.True(t, ok, "unexpected quote coin %q", coinID) {
			http.Error(w, "unsupported test asset", http.StatusBadRequest)
			return
		}
		assert.Equal(t, "cny", r.URL.Query().Get("vs_currencies"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{%q:{"cny":%s,"last_updated_at":%d}}`, coinID, price, common.GetTimestamp())
	}))
	t.Cleanup(provider.Close)
	target, err := url.Parse(provider.URL)
	require.NoError(t, err)
	transport := &http.Transport{Proxy: nil}
	t.Cleanup(transport.CloseIdleConnections)
	http.DefaultTransport = usdtQuoteTransport{target: target, transport: transport}
	chainUSDTMarket = chainpay.NewCNYQuoteClient("")
	chainAssetMarkets = map[string]*chainpay.CNYQuoteClient{}
	for _, asset := range []string{"USDC"} {
		client, err := chainpay.NewAssetCNYQuoteClient(asset, "")
		require.NoError(t, err)
		chainAssetMarkets[asset] = client
	}
	return f
}

type usdtHandlerOrder struct {
	TradeNo   string `json:"trade_no"`
	Address   string `json:"address"`
	Amount    string `json:"amount"`
	Network   string `json:"network"`
	Asset     string `json:"asset"`
	CreditUSD string `json:"credit_usd"`
	Status    string `json:"status"`
	ExpiresAt int64  `json:"expires_at"`
}

type usdtHandlerResponse[T any] struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Data    T      `json:"data"`
}

type usdtHandlerOverview struct {
	Enabled     bool              `json:"enabled"`
	Min         float64           `json:"min"`
	Max         float64           `json:"max"`
	Rate        string            `json:"rate"`
	Asset       string            `json:"asset"`
	Precision   int               `json:"precision"`
	GatewayRate string            `json:"gateway_rate"`
	Order       *usdtHandlerOrder `json:"order"`
	Networks    []struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Label   string `json:"label"`
		Enabled bool   `json:"enabled"`
	} `json:"networks"`
	Assets []struct {
		ID        string `json:"id"`
		Enabled   bool   `json:"enabled"`
		Precision int    `json:"precision"`
	} `json:"assets"`
}

func (f *usdtHandlerFixture) request(t *testing.T, method, path, body string, result any) {
	t.Helper()
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("id", f.user.Id) })
	router.POST("/usdt", RequestChainUSDTOrder)
	router.GET("/usdt", GetChainUSDTOrder)
	router.GET("/quote", GetChainUSDTQuote)
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), result), recorder.Body.String())
}

func TestLoadChainUSDTSettingsRPCConfiguration(t *testing.T) {
	t.Setenv("CHAIN_USDT_ENABLED", "true")
	t.Setenv("CHAIN_USDT_EVM_ADDRESS", "0x70997970c51812dc3a010c7d01b50e0d17dc79c8")
	t.Setenv("CHAIN_USDT_TRON_ADDRESS", "TUEZSdKsoDHQMeZwihtdoBiN46zxhGWYdH")
	t.Setenv("CHAIN_USDT_BEPUSDT_URL", "http://127.0.0.1:18000")
	t.Setenv("CHAIN_USDT_BEPUSDT_TOKEN", "fixture-gateway-token-at-least-32-characters")
	t.Setenv("CHAIN_USDT_BEPUSDT_SITE_URL", "http://127.0.0.1")
	t.Setenv("CHAIN_USDT_TRON_API_KEY", "")
	for _, chain := range []string{"BSC", "ETH", "POLYGON", "TRON"} {
		t.Setenv("CHAIN_USDT_"+chain+"_XPUB", "")
	}
	for _, tc := range []struct {
		scheme  string
		enabled bool
	}{{"http", false}, {"https", true}} {
		t.Run(tc.scheme, func(t *testing.T) {
			for _, chain := range []string{"BSC", "ETH", "POLYGON", "TRON"} {
				t.Setenv("CHAIN_USDT_"+chain+"_RPC_URL", tc.scheme+"://rpc.example.invalid")
			}
			settings := loadChainUSDTSettings()
			require.Len(t, settings.networks, 4)
			for _, id := range []string{"bep20", "erc20", "polygon", "trc20"} {
				network, ok := settings.networks[id]
				require.True(t, ok, id)
				// Compare the interface itself: assert.Nil also accepts typed nils.
				assert.Equal(t, tc.enabled, network.chain != nil, id)
				assert.Equal(t, tc.enabled, network.createEnabled, id)
				assert.Empty(t, network.xpub, "fixed-wallet payments do not require an xpub")
				for _, asset := range []string{"USDT", "USDC"} {
					supported := !(id == "trc20" && asset != "USDT")
					assert.Equal(t, tc.enabled && supported, network.assets[asset] != nil, id+"/"+asset)
				}
			}
		})
	}
}

func TestChainUSDTHandlersCreateIndependentNetworkOrders(t *testing.T) {
	f := newUSDTHandlerFixture(t)
	var quote usdtHandlerResponse[struct {
		Rate           string `json:"rate"`
		USDTCNY        string `json:"usdt_cny"`
		CNYPerCredit   string `json:"cny_per_credit"`
		Source         string `json:"quote_source"`
		QuoteUpdatedAt int64  `json:"quote_updated_at"`
	}]
	f.request(t, http.MethodGet, "/quote", "", &quote)
	require.True(t, quote.Success, quote.Message)
	assert.Equal(t, "1.3", quote.Data.Rate)
	assert.Equal(t, "7.8", quote.Data.USDTCNY)
	assert.Equal(t, "6", quote.Data.CNYPerCredit)
	assert.Equal(t, "CoinGecko", quote.Data.Source)
	assert.Positive(t, quote.Data.QuoteUpdatedAt)
	orders := map[string]usdtHandlerOrder{}
	buyers := map[string]model.User{}
	trades, addresses := map[string]bool{}, map[string]bool{}
	for _, tc := range []struct {
		network, amount, credit string
		millis                  int64
		quota                   int
	}{
		{"bep20", "0.001", "0.0013", 1, 650},
		{"erc20", "1.234", "1.6042", 1234, 802100},
		{"trc20", "1000", "1300", 1000000, 650000000},
	} {
		f.user = model.User{Username: "buyer-" + tc.network, AffCode: tc.network, Group: "usdt-test", Status: common.UserStatusEnabled, Quota: 73}
		require.NoError(t, f.db.Create(&f.user).Error)
		buyers[tc.network] = f.user
		var response usdtHandlerResponse[usdtHandlerOrder]
		f.request(t, http.MethodPost, "/usdt", fmt.Sprintf(`{"amount":%q,"network":%q}`, tc.amount, tc.network), &response)
		require.True(t, response.Success, response.Message)
		view := response.Data
		assert.Equal(t, tc.network, view.Network)
		assert.Equal(t, "USDT", view.Asset, "omitting asset retains the legacy USDT default")
		assert.Equal(t, tc.amount, view.Amount)
		assert.Equal(t, tc.credit, view.CreditUSD)
		assert.Equal(t, common.TopUpStatusPending, view.Status)
		require.NotEmpty(t, view.TradeNo)
		assert.False(t, trades[view.TradeNo], "each network needs its own pending order")
		if tc.network != "trc20" && len(addresses) > 0 {
			assert.True(t, addresses[view.Address])
		}
		trades[view.TradeNo], addresses[view.Address] = true, true
		orders[tc.network] = view
		var topUp model.TopUp
		require.NoError(t, f.db.Where("trade_no = ?", view.TradeNo).Take(&topUp).Error)
		var stored model.ChainUSDTOrder
		require.NoError(t, f.db.Take(&stored, topUp.Id).Error)
		assert.Equal(t, f.user.Id, topUp.UserId)
		assert.Equal(t, common.TopUpStatusPending, topUp.Status)
		assert.Equal(t, model.PaymentProviderChainUSDT, topUp.PaymentProvider)
		assert.Equal(t, tc.network, stored.Network)
		assert.Equal(t, tc.millis, stored.PayMillis)
		assert.Equal(t, tc.quota, stored.Quota)
		assert.Equal(t, topUp.CreateTime+model.SubscriptionPendingOrderTTLSeconds, view.ExpiresAt)
		assert.Equal(t, f.scanners[tc.network].head+1, stored.NextBlock)
		assert.Equal(t, f.settings.networks[tc.network].address, view.Address)
		assert.Equal(t, stored.Address, view.Address)
	}
	// Each account may have only one pending order; independent buyers can use every network.
	for _, network := range []string{"bep20", "erc20", "trc20"} {
		f.user = buyers[network]
		var response usdtHandlerResponse[usdtHandlerOverview]
		f.request(t, http.MethodGet, "/usdt?network="+network, "", &response)
		require.True(t, response.Success, response.Message)
		assert.True(t, response.Data.Enabled)
		assert.Equal(t, 0.001, response.Data.Min)
		assert.Equal(t, float64(1000), response.Data.Max)
		assert.Equal(t, "1.3", response.Data.Rate)
		require.NotNil(t, response.Data.Order)
		assert.Equal(t, orders[network], *response.Data.Order)
		require.Len(t, response.Data.Networks, 4)
		enabled := map[string]bool{}
		for _, entry := range response.Data.Networks {
			enabled[entry.ID] = entry.Enabled
			assert.NotEmpty(t, entry.Name)
			label := strings.ToUpper(entry.ID)
			if entry.ID == "polygon" {
				label = "PoS"
			}
			assert.Equal(t, label, entry.Label)
		}
		assert.Equal(t, map[string]bool{"bep20": true, "erc20": true, "polygon": true, "trc20": true}, enabled)
		var retry usdtHandlerResponse[usdtHandlerOrder]
		f.request(t, http.MethodPost, "/usdt", fmt.Sprintf(`{"amount":"2.345","network":%q}`, network), &retry)
		require.True(t, retry.Success, retry.Message)
		assert.Equal(t, orders[network], retry.Data, "pending order keeps its original amount and quote")
		assert.Equal(t, 1, f.scanners[network].headCalls)
		assert.Equal(t, 1, f.scanners[network].probeCalls)
	}
	var count int64
	require.NoError(t, f.db.Model(&model.TopUp{}).Count(&count).Error)
	assert.EqualValues(t, 3, count)
	var user model.User
	require.NoError(t, f.db.Take(&user, f.user.Id).Error)
	assert.Equal(t, 73, user.Quota, "creating a pending order must not credit the wallet")
	assert.EqualValues(t, 1, f.quoteRequests.Load(), "real quote client caches the local provider response")

	// Expiring one buyer's order permits a replacement without changing other buyers' orders.
	f.user = buyers["bep20"]
	require.NoError(t, f.db.Model(&model.TopUp{}).Where("trade_no = ?", orders["bep20"].TradeNo).
		Update("create_time", common.GetTimestamp()-model.SubscriptionPendingOrderTTLSeconds-1).Error)
	var replacement usdtHandlerResponse[usdtHandlerOrder]
	f.request(t, http.MethodPost, "/usdt", `{"amount":"2.345","network":"bep20"}`, &replacement)
	require.True(t, replacement.Success, replacement.Message)
	assert.NotEqual(t, orders["bep20"].TradeNo, replacement.Data.TradeNo)
	assert.Equal(t, orders["bep20"].Address, replacement.Data.Address)
	assert.Equal(t, "2.345", replacement.Data.Amount)
	assert.Equal(t, "3.0485", replacement.Data.CreditUSD)
	orders["bep20"] = replacement.Data
	for _, network := range []string{"bep20", "erc20", "trc20"} {
		f.user = buyers[network]
		var latest usdtHandlerResponse[usdtHandlerOverview]
		f.request(t, http.MethodGet, "/usdt?network="+network, "", &latest)
		require.True(t, latest.Success, latest.Message)
		require.NotNil(t, latest.Data.Order)
		assert.Equal(t, orders[network], *latest.Data.Order)
	}
}

func TestChainUSDTHandlersRejectInvalidAmountsAndUnavailableNetworks(t *testing.T) {
	f := newUSDTHandlerFixture(t)
	disabled := f.settings.networks["erc20"]
	disabled.createEnabled = false
	f.settings.networks["erc20"] = disabled
	for _, tc := range []struct{ name, body, message string }{
		{"four decimal places", `{"amount":"0.0011","network":"bep20"}`, "Invalid USDT amount"},
		{"over maximum", `{"amount":"1000.001","network":"bep20"}`, "Invalid USDT amount"},
		{"below minimum", `{"amount":"0.000","network":"bep20"}`, "Invalid USDT amount"},
		{"disabled network", `{"amount":"1","network":"erc20"}`, "USDT recharge is unavailable"},
		{"unknown network", `{"amount":"1","network":"solana"}`, "USDT recharge is unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var response usdtHandlerResponse[usdtHandlerOrder]
			f.request(t, http.MethodPost, "/usdt", tc.body, &response)
			assert.False(t, response.Success)
			assert.Equal(t, tc.message, response.Message)
			assert.Empty(t, response.Data.TradeNo)
		})
	}
	var overview usdtHandlerResponse[usdtHandlerOverview]
	f.request(t, http.MethodGet, "/usdt?network=erc20", "", &overview)
	require.True(t, overview.Success)
	assert.False(t, overview.Data.Enabled)
	assert.Nil(t, overview.Data.Order)
	enabled := map[string]bool{}
	for _, network := range overview.Data.Networks {
		enabled[network.ID] = network.Enabled
	}
	assert.Equal(t, map[string]bool{"bep20": true, "erc20": false, "polygon": true, "trc20": true}, enabled)
	var unknown usdtHandlerResponse[usdtHandlerOverview]
	f.request(t, http.MethodGet, "/usdt?network=solana", "", &unknown)
	assert.False(t, unknown.Success)
	assert.Equal(t, "USDT recharge is unavailable", unknown.Message)
	for _, table := range []any{&model.TopUp{}, &model.ChainUSDTOrder{}} {
		var count int64
		require.NoError(t, f.db.Model(table).Count(&count).Error)
		assert.Zero(t, count)
	}
	assert.Zero(t, f.quoteRequests.Load())
	for _, scanner := range f.scanners {
		assert.Zero(t, scanner.headCalls)
		assert.Zero(t, scanner.probeCalls)
	}
}

func TestChainUSDTHandlersRequirePaymentCompliance(t *testing.T) {
	f := newUSDTHandlerFixture(t)
	operation_setting.GetPaymentSetting().ComplianceConfirmed = false
	var created usdtHandlerResponse[usdtHandlerOrder]
	f.request(t, http.MethodPost, "/usdt", `{"amount":"0.001","network":"bep20"}`, &created)
	assert.False(t, created.Success)
	assert.Equal(t, "USDT recharge is unavailable", created.Message)
	var overview usdtHandlerResponse[usdtHandlerOverview]
	f.request(t, http.MethodGet, "/usdt", "", &overview)
	require.True(t, overview.Success)
	assert.False(t, overview.Data.Enabled)
	require.Len(t, overview.Data.Networks, 4)
	for _, network := range overview.Data.Networks {
		assert.False(t, network.Enabled, network.ID)
	}
	var count int64
	require.NoError(t, f.db.Model(&model.TopUp{}).Count(&count).Error)
	assert.Zero(t, count)
	assert.Zero(t, f.quoteRequests.Load())
}

func TestChainAssetHandlersSelectStablecoins(t *testing.T) {
	f := newUSDTHandlerFixture(t)
	operation_setting.Price = 6.5
	require.NoError(t, common.UpdateTopupGroupRatioByJSONString(`{"usdt-test":1}`))
	f.quoteCNY["tether"], f.quoteCNY["usd-coin"] = "6.5", "6.63"
	var quote usdtHandlerResponse[usdtHandlerOverview]
	f.request(t, http.MethodGet, "/quote?asset=USDC", "", &quote)
	require.True(t, quote.Success, quote.Message)
	assert.Equal(t, "USDC", quote.Data.Asset)
	assert.Equal(t, "1.02", quote.Data.Rate)
	assert.Equal(t, "1", quote.Data.GatewayRate)
	assert.Equal(t, 3, quote.Data.Precision)
	assert.Equal(t, 0.001, quote.Data.Min)
	assert.Equal(t, float64(1000), quote.Data.Max)
	for _, body := range []string{
		`{"network":"bep20","asset":"USDC","amount":"0.000"}`,
		`{"network":"bep20","asset":"USDC","amount":"1000.001"}`,
		`{"network":"bep20","asset":"USDC","amount":"0.0011"}`,
	} {
		var rejected usdtHandlerResponse[usdtHandlerOrder]
		f.request(t, http.MethodPost, "/usdt", body, &rejected)
		assert.False(t, rejected.Success, body)
		assert.Equal(t, "Invalid USDT amount", rejected.Message)
	}
	for _, pair := range []struct{ network, asset string }{
		{"trc20", "USDC"}, {"bep20", "DOGE"},
	} {
		var rejected usdtHandlerResponse[usdtHandlerOrder]
		f.request(t, http.MethodPost, "/usdt", fmt.Sprintf(`{"network":%q,"asset":%q,"amount":"1"}`, pair.network, pair.asset), &rejected)
		assert.False(t, rejected.Success, pair)
		assert.Equal(t, "USDT recharge is unavailable", rejected.Message)
	}
	var count int64
	require.NoError(t, f.db.Model(&model.TopUp{}).Count(&count).Error)
	assert.Zero(t, count, "invalid requests must not leave payable orders")
	orders := map[string]usdtHandlerOrder{}
	buyers := map[string]model.User{}
	addresses := map[string]bool{}
	for _, tc := range []struct {
		network, asset, amount, credit string
		quota                          int
	}{
		{"bep20", "USDT", "0.001", "0.001", 500},
		{"bep20", "USDC", "1.234", "1.25868", 629340},
		{"erc20", "USDT", "2.345", "2.345", 1172500},
		{"erc20", "USDC", "3.456", "3.52512", 1762560},
		{"polygon", "USDT", "4.567", "4.567", 2283500},
		{"polygon", "USDC", "1000", "1020", 510000000},
	} {
		key := tc.network + "/" + tc.asset
		f.user = model.User{Username: "buyer-" + tc.network + tc.asset, AffCode: tc.network + tc.asset, Group: "usdt-test", Status: common.UserStatusEnabled, Quota: 73}
		require.NoError(t, f.db.Create(&f.user).Error)
		buyers[key] = f.user
		var created usdtHandlerResponse[usdtHandlerOrder]
		f.request(t, http.MethodPost, "/usdt", fmt.Sprintf(`{"network":%q,"asset":%q,"amount":%q}`, tc.network, tc.asset, tc.amount), &created)
		require.True(t, created.Success, key+": "+created.Message)
		assert.Equal(t, tc.asset, created.Data.Asset)
		assert.Equal(t, tc.network, created.Data.Network)
		assert.Equal(t, tc.amount, created.Data.Amount)
		assert.Equal(t, tc.credit, created.Data.CreditUSD)
		assert.Equal(t, common.TopUpStatusPending, created.Data.Status)
		if len(addresses) > 0 {
			assert.True(t, addresses[created.Data.Address], "all users pay the merchant wallet")
		}
		addresses[created.Data.Address], orders[key] = true, created.Data
		var topUp model.TopUp
		require.NoError(t, f.db.Where("trade_no = ?", created.Data.TradeNo).Take(&topUp).Error)
		var stored model.ChainUSDTOrder
		require.NoError(t, f.db.Take(&stored, topUp.Id).Error)
		assert.Equal(t, strings.ToLower(tc.asset), topUp.PaymentMethod)
		assert.Equal(t, model.PaymentProviderChainUSDT, topUp.PaymentProvider)
		assert.Equal(t, tc.asset, stored.PaymentAsset())
		assert.Equal(t, tc.amount, stored.PayAmount)
		assert.Equal(t, tc.quota, stored.Quota)
		assert.Equal(t, f.scanners[key].head+1, stored.NextBlock)
	}
	for key, expected := range orders {
		f.user = buyers[key]
		var overview usdtHandlerResponse[usdtHandlerOverview]
		f.request(t, http.MethodGet, "/usdt?network="+expected.Network+"&asset="+expected.Asset, "", &overview)
		require.True(t, overview.Success, key+": "+overview.Message)
		assert.True(t, overview.Data.Enabled)
		require.NotNil(t, overview.Data.Order)
		assert.Equal(t, expected, *overview.Data.Order, "GET must scope by both network and asset")
		assets := map[string]int{}
		for _, asset := range overview.Data.Assets {
			assert.True(t, asset.Enabled)
			assets[asset.ID] = asset.Precision
		}
		wanted := map[string]int{"USDT": 3, "USDC": 3}
		assert.Equal(t, wanted, assets)
		assert.Equal(t, 1, f.scanners[key].headCalls)
		assert.Equal(t, 1, f.scanners[key].probeCalls)
	}
	require.NoError(t, f.db.Model(&model.TopUp{}).Count(&count).Error)
	assert.EqualValues(t, 6, count, "independent buyers can pay using all six stablecoin/network pairs")
	assert.EqualValues(t, 2, f.quoteRequests.Load(), "each asset uses its own cached market price")
	var user model.User
	require.NoError(t, f.db.Take(&user, f.user.Id).Error)
	assert.Equal(t, 73, user.Quota)
}

func TestChainCheckoutOrderIsRestrictedToItsOwner(t *testing.T) {
	f := newUSDTHandlerFixture(t)
	var checkout usdtHandlerResponse[usdtHandlerOrder]
	f.request(t, http.MethodPost, "/usdt", `{"network":"bep20","asset":"USDT","credit_amount":"1"}`, &checkout)
	require.True(t, checkout.Success, checkout.Message)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("id", f.user.Id+1) })
	router.GET("/orders/:trade", GetChainCheckoutOrder)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/orders/"+checkout.Data.TradeNo, nil))
	require.Equal(t, http.StatusNotFound, response.Code)
	require.NotContains(t, response.Body.String(), checkout.Data.Address)
}

func TestChainMerchantReconcilerRunsWithSharedAddressSchema(t *testing.T) {
	f := newUSDTHandlerFixture(t)
	var created usdtHandlerResponse[usdtHandlerOrder]
	f.request(t, http.MethodPost, "/usdt", `{"network":"bep20","asset":"USDT","credit_amount":"1"}`, &created)
	require.True(t, created.Success, created.Message)
	checked, err := reconcileChainUSDT(context.Background(), f.settings.networks)
	require.NoError(t, err)
	require.Equal(t, 1, checked, "one merchant stream must be scanned once rather than per user order")
	var stream model.ChainMerchantStream
	require.NoError(t, f.db.Take(&stream).Error)
	require.Greater(t, stream.NextCheck, common.GetTimestamp())
	require.Equal(t, f.scanners["bep20"].head+1, stream.NextBlock)
	var user model.User
	require.NoError(t, f.db.Take(&user, f.user.Id).Error)
	require.Equal(t, f.user.Quota, user.Quota, "no chain transfer means no credit")
}
