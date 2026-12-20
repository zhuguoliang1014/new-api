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
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Only external chain reads and HTTP transport are replaced. Checkout validation,
// pricing, handlers and order persistence all run against their real implementations.
type usdtHandlerScanner struct {
	head       int64
	headCalls  int
	probeCalls int
	timestamp  int64
	verified   int
}

func (s *usdtHandlerScanner) Finalized(context.Context) (int64, error) {
	s.headCalls++
	return s.head, nil
}

func (s *usdtHandlerScanner) Transfers(context.Context, string, int64, int64) ([]chainpay.Transfer, error) {
	s.probeCalls++
	return nil, nil
}

func (s *usdtHandlerScanner) VerifiedUSDTTransfer(_ context.Context, _ string, hash string, amount decimal.Decimal) (chainpay.Transfer, error) {
	s.verified++
	return chainpay.Transfer{Hash: hash, Block: s.head, Amount: amount, Timestamp: s.timestamp}, nil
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
	db             *gorm.DB
	user           model.User
	settings       chainUSDTSettings
	scanners       map[string]*usdtHandlerScanner
	quoteCNY       map[string]string
	quoteRequests  atomic.Int32
	gatewayCreates atomic.Int32
	gatewayCancels atomic.Int32
	gatewayStatus  atomic.Int32
	badStatus      atomic.Bool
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
	previousGinMode := gin.Mode()
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousType, previousLogType)
		common.IsMasterNode = previousMaster
		common.RedisEnabled, common.QuotaPerUnit = previousRedis, previousQuota
		operation_setting.Price = previousPrice
		assert.NoError(t, common.UpdateTopupGroupRatioByJSONString(previousRatios))
		chainUSDTConfig, chainUSDTMarket, http.DefaultTransport = previousConfig, previousMarket, previousTransport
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
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.TopUp{}, &model.ChainUSDTOrder{}, &model.ChainMerchantStream{}, &model.ChainPaymentSlot{}, &model.ChainUSDTReceipt{}, &model.WalletCreditEmail{}, &model.Log{}))
	f := &usdtHandlerFixture{
		db: db, user: model.User{Username: "usdt-handler", Group: "usdt-test", Status: common.UserStatusEnabled, Quota: 73},
		settings: chainUSDTSettings{networks: map[string]chainUSDTNetwork{}},
		scanners: map[string]*usdtHandlerScanner{},
		quoteCNY: map[string]string{"tether": "7.8"},
	}
	require.NoError(t, db.Create(&f.user).Error)
	const address = "0x70997970c51812dc3a010c7d01b50e0d17dc79c8"
	for i, network := range chainpay.USDTNetworks() {
		scanner := &usdtHandlerScanner{head: int64(100 + i*100)}
		f.scanners[network] = scanner
		f.settings.networks[network] = chainUSDTNetwork{address: address, name: network, label: strings.ToUpper(network), chain: scanner, createEnabled: true}
	}
	f.gatewayStatus.Store(1)
	gatewayOrders := map[string]map[string]any{}
	gatewayServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		if !assert.NoError(t, common.DecodeJson(r.Body, &req)) {
			w.WriteHeader(400)
			return
		}
		var data map[string]any
		switch r.URL.Path {
		case "/api/v1/order/create-transaction":
			assert.NotContains(t, req, "address")
			assert.Equal(t, "CNY", req["fiat"])
			assert.Equal(t, "7.8", req["rate"])
			assert.NotEmpty(t, req["signature"])
			id := fmt.Sprintf("FixtureTrade%06d", f.gatewayCreates.Add(1))
			actual := decimal.NewFromFloat(req["amount"].(float64)).DivRound(decimal.New(78, -1), 6).Add(decimal.New(1, -2))
			data = map[string]any{"trade_id": id, "order_id": req["order_id"], "token": address, "trade_type": req["trade_type"], "fiat": "CNY", "amount": req["amount"], "actual_amount": actual.String(), "expiration_time": req["timeout"], "status": 1}
			gatewayOrders[id] = data
		case "/api/v1/order/cancel-transaction":
			assert.NotEmpty(t, req["signature"])
			f.gatewayCancels.Add(1)
			data = map[string]any{"trade_id": req["trade_id"]}
		case "/api/v1/pay/info":
			assert.Len(t, req, 1)
			data = gatewayOrders[req["trade_id"].(string)]
			data["money"] = data["amount"]
			data["status"] = f.gatewayStatus.Load()
			if f.badStatus.Load() {
				data["money"] = "0.01"
			}
			data["trade_url"] = "https://explorer.example/tx/" + strings.Repeat("a", 64)
		default:
			w.WriteHeader(404)
			return
		}
		body, err := common.Marshal(map[string]any{"status_code": 200, "data": data})
		assert.NoError(t, err)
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
	return f
}

type usdtHandlerOrder struct {
	PayURL     string `json:"pay_url"`
	TradeNo    string `json:"trade_no"`
	Address    string `json:"address"`
	Amount     string `json:"amount"`
	Network    string `json:"network"`
	Asset      string `json:"asset"`
	CreditUSD  string `json:"credit_usd"`
	BonusUSD   string `json:"bonus_usd"`
	BaseAmount string `json:"base_amount"`
	Status     string `json:"status"`
	ExpiresAt  int64  `json:"expires_at"`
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
	router.POST("/quote", GetChainCheckoutQuote)
	router.POST("/checkout", RequestChainCheckout)
	router.GET("/checkout/:trade", GetChainCheckoutOrder)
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
	for _, chain := range []string{"BSC", "ETH", "POLYGON", "ARBITRUM", "TRON"} {
		t.Setenv("CHAIN_USDT_"+chain+"_XPUB", "")
	}
	for _, tc := range []struct {
		scheme  string
		enabled bool
	}{{"http", false}, {"https", true}} {
		t.Run(tc.scheme, func(t *testing.T) {
			for _, chain := range []string{"BSC", "ETH", "POLYGON", "ARBITRUM", "TRON"} {
				t.Setenv("CHAIN_USDT_"+chain+"_RPC_URL", tc.scheme+"://rpc.example.invalid")
			}
			settings := loadChainUSDTSettings()
			require.Len(t, settings.networks, 5)
			for _, id := range []string{"bep20", "erc20", "polygon", "arbitrum", "trc20"} {
				network, ok := settings.networks[id]
				require.True(t, ok, id)
				// Compare the interface itself: assert.Nil also accepts typed nils.
				assert.Equal(t, tc.enabled, network.chain != nil, id)
				assert.Equal(t, tc.enabled && id != "trc20", network.createEnabled, id)
				for _, asset := range []string{"USDT", "USDC"} {
					supported := !((id == "trc20" || id == "arbitrum") && asset != "USDT")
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
	assert.Equal(t, "7.8", quote.Data.Rate)
	assert.Equal(t, "7.8", quote.Data.USDTCNY)
	assert.Equal(t, "1", quote.Data.CNYPerCredit)
	assert.Equal(t, "CoinGecko", quote.Data.Source)
	assert.Positive(t, quote.Data.QuoteUpdatedAt)
	for _, network := range []string{"bep20", "erc20", "polygon", "arbitrum"} {
		f.user = model.User{Username: "buyer-" + network, AffCode: network, Status: common.UserStatusEnabled, Quota: 73}
		require.NoError(t, f.db.Create(&f.user).Error)
		var created, retry usdtHandlerResponse[usdtHandlerOrder]
		body := fmt.Sprintf(`{"amount_cny":"25.00","network":%q}`, network)
		f.request(t, http.MethodPost, "/usdt", body, &created)
		require.True(t, created.Success, created.Message)
		order := created.Data
		assert.Equal(t, network, order.Network)
		assert.Equal(t, "USDT", order.Asset)
		assert.Equal(t, "3.215128", order.Amount)
		assert.Equal(t, "25.38", order.CreditUSD)
		assert.Equal(t, "0.38", order.BonusUSD)
		assert.Equal(t, common.TopUpStatusPending, order.Status)
		assert.Equal(t, f.settings.networks[network].address, order.Address)
		topUp, stored, err := model.GetChainMerchantOrder(context.Background(), f.user.Id, order.TradeNo)
		require.NoError(t, err)
		assert.Equal(t, topUp.CreateTime+model.SubscriptionPendingOrderTTLSeconds, order.ExpiresAt)
		assert.EqualValues(t, 2500, stored.FiatCents)
		assert.EqualValues(t, 38, stored.BonusCents)
		assert.Equal(t, 12690000, stored.Quota)
		assert.Equal(t, order.Amount, stored.PayAmount)
		cashier, err := url.Parse(order.PayURL)
		require.NoError(t, err)
		require.Equal(t, "127.0.0.1", cashier.Hostname())
		require.Equal(t, "/pay/checkout/"+stored.BEpusdtTradeID, cashier.Path)
		require.Empty(t, cashier.RawQuery)
		var overview usdtHandlerResponse[usdtHandlerOverview]
		f.request(t, http.MethodGet, "/usdt?network="+network, "", &overview)
		require.True(t, overview.Success)
		require.True(t, overview.Data.Enabled)
		require.Len(t, overview.Data.Assets, 1)
		assert.Equal(t, "USDT", overview.Data.Assets[0].ID)
		require.Len(t, overview.Data.Networks, 4)
		assert.Equal(t, order, *overview.Data.Order)
		f.request(t, http.MethodPost, "/checkout", body, &retry)
		assert.Equal(t, created, retry)
	}
	assert.EqualValues(t, 4, f.gatewayCreates.Load())
	assert.EqualValues(t, 1, f.quoteRequests.Load())
}

func TestChainUSDTHandlersRejectInvalidAmountsAndUnavailableNetworks(t *testing.T) {
	f := newUSDTHandlerFixture(t)
	disabled := f.settings.networks["erc20"]
	disabled.createEnabled = false
	f.settings.networks["erc20"] = disabled
	for _, tc := range []struct{ name, body, message string }{
		{"four decimal places", `{"amount_cny":"1.0011","network":"bep20"}`, "Invalid USDT amount"},
		{"over maximum", `{"amount_cny":"1000000","network":"bep20"}`, "Invalid USDT amount"},
		{"below minimum", `{"amount_cny":"0.99","network":"bep20"}`, "Invalid USDT amount"},
		{"disabled network", `{"amount_cny":"1","network":"erc20"}`, "USDT recharge is unavailable"},
		{"unknown network", `{"amount_cny":"1","network":"solana"}`, "USDT recharge is unavailable"},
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
	assert.Equal(t, map[string]bool{"bep20": true, "erc20": false, "polygon": true, "arbitrum": true}, enabled)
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
	f.request(t, http.MethodPost, "/usdt", `{"amount_cny":"1","network":"bep20"}`, &created)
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

func TestChainRechargeRejectsUnsupportedMethods(t *testing.T) {
	f := newUSDTHandlerFixture(t)
	for _, path := range []string{"/quote?asset=USDC", "/usdt?asset=USDC", "/usdt?network=trc20", "/quote?network=trc20"} {
		var result usdtHandlerResponse[usdtHandlerOverview]
		f.request(t, http.MethodGet, path, "", &result)
		assert.False(t, result.Success, path)
	}
	for _, body := range []string{`{"asset":"USDC","credit_amount":"100"}`, `{"network":"trc20","amount_cny":"1"}`, `{"plan_id":1,"expected_price_cny":1}`, `{"plan_id":1,"amount_cny":"100"}`, `{"amount":"1"}`, `{"amount_cny":"1","credit_amount":"100"}`, `{"asset":"DOGE","amount_cny":"1"}`, `{"amount_cny":"10.001"}`} {
		for _, path := range []string{"/usdt", "/quote", "/checkout"} {
			var result usdtHandlerResponse[usdtHandlerOrder]
			f.request(t, http.MethodPost, path, body, &result)
			assert.False(t, result.Success, body)
		}
	}
	assert.Zero(t, f.gatewayCreates.Load())
	assert.Zero(t, f.quoteRequests.Load())
}

func TestChainCheckoutUSDTRechargeBonus(t *testing.T) {
	f := newUSDTHandlerFixture(t)
	settings := operation_setting.GetPaymentSetting()
	previous := settings.AmountDiscount
	t.Cleanup(func() { settings.AmountDiscount = previous })
	settings.AmountDiscount = map[int]float64{100: 0.95}
	// The fixture has non-default group and preset discounts. Neither applies to USDT.
	for _, tc := range []struct{ body, payment, credit, bonus string }{
		{`{"credit_amount":"100"}`, "12.820513", "101.5", "1.50"},
		{`{"credit_amount":"1","asset":"USDT"}`, "0.128205", "1.02", "0.02"},
		{`{"amount_cny":"25"}`, "3.205128", "25.38", "0.38"},
		{`{"amount_cny":"10.01"}`, "1.283333", "10.16", "0.15"},
	} {
		var quote usdtHandlerResponse[usdtHandlerOrder]
		f.request(t, http.MethodPost, "/quote", tc.body, &quote)
		require.True(t, quote.Success, quote.Message)
		assert.Equal(t, tc.payment, quote.Data.BaseAmount, tc.body)
		assert.Equal(t, tc.credit, quote.Data.CreditUSD, tc.body)
		assert.Equal(t, tc.bonus, quote.Data.BonusUSD, tc.body)
	}
	var count int64
	require.NoError(t, f.db.Model(&model.TopUp{}).Count(&count).Error)
	assert.Zero(t, count)
	var created usdtHandlerResponse[usdtHandlerOrder]
	f.request(t, http.MethodPost, "/checkout", `{"credit_amount":"100","bonus_usd":"999","bonus_percent":99}`, &created)
	require.True(t, created.Success, created.Message)
	assert.Equal(t, "12.830513", created.Data.Amount)
	assert.Equal(t, "101.5", created.Data.CreditUSD)
	assert.Equal(t, "1.50", created.Data.BonusUSD)
	var topUp model.TopUp
	require.NoError(t, f.db.Where("trade_no = ?", created.Data.TradeNo).Take(&topUp).Error)
	assert.EqualValues(t, 10150, topUp.Amount)
	assert.Equal(t, 12.830513, topUp.Money)
	var buyer model.User
	require.NoError(t, f.db.Take(&buyer, f.user.Id).Error)
	assert.Equal(t, f.user.Quota, buyer.Quota)
	operation_setting.Price = 7
	var retry, poll usdtHandlerResponse[usdtHandlerOrder]
	f.request(t, http.MethodPost, "/checkout", `{"credit_amount":"100"}`, &retry)
	f.request(t, http.MethodGet, "/checkout/"+created.Data.TradeNo, "", &poll)
	require.Equal(t, created, retry)
	require.Equal(t, created, poll)
}

func TestChainCheckoutChecksWalletLimitIncludingBonus(t *testing.T) {
	f := newUSDTHandlerFixture(t)
	require.NoError(t, f.db.Model(&f.user).Update("quota", common.MaxWalletQuota-50000000).Error)
	var response usdtHandlerResponse[usdtHandlerOrder]
	f.request(t, http.MethodPost, "/checkout", `{"credit_amount":"100"}`, &response)
	assert.False(t, response.Success)
	assert.Equal(t, model.ErrWalletQuotaLimitExceeded.Error(), response.Message)
	var count int64
	require.NoError(t, f.db.Model(&model.TopUp{}).Count(&count).Error)
	assert.Zero(t, count)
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

func TestUSDTRechargeReconciliationRequiresMatchingGatewayAndReceipt(t *testing.T) {
	f := newUSDTHandlerFixture(t)
	var created usdtHandlerResponse[usdtHandlerOrder]
	f.request(t, http.MethodPost, "/checkout", `{"network":"arbitrum","amount_cny":"100"}`, &created)
	require.True(t, created.Success, created.Message)
	ctx := context.Background()
	topUp, order, err := model.GetChainMerchantOrder(ctx, f.user.Id, created.Data.TradeNo)
	require.NoError(t, err)
	scanner := f.scanners["arbitrum"]
	scanner.timestamp = topUp.CreateTime
	tick := func(wantErr bool, wantCredit int) {
		require.NoError(t, f.db.Model(order).Update("next_check", common.GetTimestamp()).Error)
		checked, err := reconcileChainUSDT(ctx, f.settings.networks)
		if wantErr {
			require.Error(t, err)
		} else {
			require.NoError(t, err)
		}
		require.Equal(t, 1, checked)
		var buyer model.User
		require.NoError(t, f.db.Take(&buyer, f.user.Id).Error)
		assert.Equal(t, f.user.Quota+wantCredit, buyer.Quota)
	}
	tick(false, 0)
	f.gatewayStatus.Store(5)
	tick(false, 0)
	f.gatewayStatus.Store(2)
	f.badStatus.Store(true)
	tick(true, 0)
	assert.Zero(t, scanner.verified)
	f.badStatus.Store(false)
	event := chainpay.BEpusdtNotification{
		OrderID: topUp.TradeNo, TradeID: order.BEpusdtTradeID, Address: order.Address,
		Status: 2, Amount: 100, Actual: order.PayAmount, TxHash: "0x" + strings.Repeat("b", 64),
	}
	confirm := f.settings.bepusdt.ConfirmUSDTNotification
	require.Error(t, model.QueueChainUSDTBEpusdtScan(ctx, confirm, event))
	event.TxHash = "0x" + strings.Repeat("a", 64)
	require.NoError(t, model.QueueChainUSDTBEpusdtScan(ctx, confirm, event))
	tick(false, 50750000)
	assert.Equal(t, 1, scanner.verified)
	checked, err := reconcileChainUSDT(ctx, f.settings.networks)
	require.NoError(t, err)
	assert.Zero(t, checked)
	require.NoError(t, f.db.Take(order, order.TopUpID).Error)
	assert.Equal(t, "0x"+strings.Repeat("a", 64), order.PaidTx)
	var receipt model.ChainUSDTReceipt
	require.NoError(t, f.db.Take(&receipt).Error)
	assert.Equal(t, "credited", receipt.Disposition)
	assert.Equal(t, created.Data.Amount, receipt.Amount)
}

func TestUSDTCheckoutCancellationRequiresConfirmedUnpaidOrder(t *testing.T) {
	f := newUSDTHandlerFixture(t)
	var created usdtHandlerResponse[usdtHandlerOrder]
	f.request(t, http.MethodPost, "/checkout", `{"amount_cny":"25"}`, &created)
	require.True(t, created.Success, created.Message)
	ctx := context.Background()
	topUp, _, err := model.GetChainMerchantOrder(ctx, f.user.Id, created.Data.TradeNo)
	require.NoError(t, err)
	_, err = verifyOrderPayment(ctx, topUp, "repay")
	require.ErrorIs(t, err, model.ErrPaymentMethodMismatch)
	f.gatewayStatus.Store(5)
	_, err = resolveUSDTOrder(ctx, topUp, true)
	require.Error(t, err)
	f.gatewayStatus.Store(1)
	f.badStatus.Store(true)
	_, err = resolveUSDTOrder(ctx, topUp, true)
	require.Error(t, err)
	assert.Zero(t, f.gatewayCancels.Load())
	assert.Equal(t, common.TopUpStatusPending, model.GetTopUpById(topUp.Id).Status)
	f.badStatus.Store(false)
	status, err := resolveUSDTOrder(ctx, topUp, true)
	require.NoError(t, err)
	assert.Equal(t, common.TopUpStatusCanceled, status)
	assert.EqualValues(t, 1, f.gatewayCancels.Load())
	assert.Equal(t, common.TopUpStatusCanceled, model.GetTopUpById(topUp.Id).Status)
	var after model.User
	require.NoError(t, f.db.Take(&after, f.user.Id).Error)
	require.Equal(t, f.user.Quota, after.Quota)
}

func TestUSDTCheckoutCancellationSettlesAlreadyPaidOrder(t *testing.T) {
	f := newUSDTHandlerFixture(t)
	var created usdtHandlerResponse[usdtHandlerOrder]
	f.request(t, http.MethodPost, "/checkout", `{"amount_cny":"1"}`, &created)
	require.True(t, created.Success, created.Message)
	ctx := context.Background()
	topUp, _, err := model.GetChainMerchantOrder(ctx, f.user.Id, created.Data.TradeNo)
	require.NoError(t, err)
	f.gatewayStatus.Store(2)
	f.scanners["bep20"].timestamp = topUp.CreateTime
	status, err := resolveUSDTOrder(ctx, topUp, true)
	require.NoError(t, err)
	require.Equal(t, common.TopUpStatusSuccess, status)
	require.Zero(t, f.gatewayCancels.Load())
	var after model.User
	require.NoError(t, f.db.Take(&after, f.user.Id).Error)
	require.Equal(t, f.user.Quota+510000, after.Quota)
}
