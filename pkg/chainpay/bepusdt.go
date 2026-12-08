package chainpay

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
)

const (
	bepUSDTTradeType = "usdt.bep20"
	TradeTypeBEP20   = bepUSDTTradeType
	TradeTypeERC20   = "usdt.erc20"
	TradeTypeTRC20   = "usdt.trc20"
)

var bepusdtTradeIDPattern = regexp.MustCompile(`^[a-zA-Z0-9]{18}$`)

const BEpusdtNotifyPath = "/chain-usdt/bepusdt/notify"

// BEpusdt monitors addresses supplied by New API. The blockchain scanner
// remains the authority for settlement.
type BEpusdt struct {
	endpoint    string
	token       string
	notifyURL   string
	redirectURL string
	http        *http.Client
}

func NewBEpusdt(endpoint, token, siteURL string) (*BEpusdt, error) {
	parseURL := func(raw string) (*url.URL, bool) {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery || strings.ContainsAny(raw, "&#") {
			return nil, false
		}
		ip := net.ParseIP(u.Hostname())
		return u, u.Scheme == "https" || (u.Scheme == "http" && ip.IsLoopback())
	}
	gateway, ok := parseURL(endpoint)
	if !ok || len(token) < 32 {
		return nil, errors.New("invalid BEpusdt gateway URL or API token")
	}
	site, ok := parseURL(siteURL)
	if !ok || (site.Path != "" && site.Path != "/") {
		return nil, errors.New("invalid BEpusdt notification origin")
	}
	return &BEpusdt{
		endpoint:    gateway.JoinPath("api/v1/order/create-transaction").String(),
		token:       token,
		notifyURL:   site.JoinPath("api" + BEpusdtNotifyPath).String(),
		redirectURL: site.JoinPath("my-wallet").String(),
		http: &http.Client{
			Timeout:       4 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (b *BEpusdt) RegisterOrder(ctx context.Context, orderID, address string, amount decimal.Decimal, seconds int64) (string, error) {
	return b.RegisterOrderForNetwork(ctx, orderID, address, amount, seconds, NetworkBSC)
}

// RegisterOrderForNetwork requires an exact quote in [0.001, 1000] with at most
// three decimal places. Configure the gateway's USDT amount precision to 3;
// a rounded or otherwise changed payment instruction is rejected.
func (b *BEpusdt) RegisterOrderForNetwork(ctx context.Context, orderID, address string, amount decimal.Decimal, seconds int64, network string) (string, error) {
	return b.RegisterAssetOrder(ctx, orderID, address, amount, seconds, network, AssetUSDT, decimal.NewFromInt(1))
}

// RegisterAssetOrder registers an exact stablecoin amount in [0.001,1000]
// with at most three decimal places. fiatRate must be 1; zero defaults to 1.
// The gateway must return the original fiat and coin amounts without rounding.
func (b *BEpusdt) RegisterAssetOrder(ctx context.Context, orderID, address string, amount decimal.Decimal, seconds int64, network, asset string, fiatRate decimal.Decimal) (string, error) {
	spec, err := assetDefinition(network, asset)
	if err != nil {
		return "", err
	}
	network, tradeType := spec.network, spec.tradeType
	if fiatRate.IsZero() {
		fiatRate = decimal.NewFromInt(1)
	}
	if !validNetworkAddress(address, network) || amount.Exponent() < -3 || amount.Exponent() > 3 ||
		amount.LessThan(decimal.New(1, -3)) || amount.GreaterThan(decimal.NewFromInt(1000)) ||
		fiatRate.Exponent() < -12 || fiatRate.Exponent() > 3 || !fiatRate.Equal(decimal.NewFromInt(1)) ||
		orderID == "" || len(orderID) > 64 || strings.ContainsAny(orderID, "&=") {
		return "", errors.New("invalid stablecoin payment instruction")
	}
	wireAmount := amount.InexactFloat64()
	if !decimal.NewFromFloat(wireAmount).Equal(amount) {
		return "", errors.New("stablecoin payment amount loses gateway precision")
	}
	if seconds < 1 || seconds > 3600 {
		return "", errors.New("USDT order has insufficient time for BEpusdt registration")
	}
	params := map[string]any{
		"order_id": orderID, "address": address, "amount": wireAmount,
		"rate": fiatRate.String(), "fiat": "USD", "trade_type": tradeType, "timeout": max(seconds, 180),
		"notify_url": b.notifyURL, "redirect_url": b.redirectURL,
	}
	params["signature"] = bepUSDTSignature(params, b.token)
	body, err := common.Marshal(params)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", errors.New("invalid BEpusdt registration request")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.http.Do(req)
	if err != nil {
		return "", errors.New("BEpusdt registration request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("BEpusdt registration HTTP %d", resp.StatusCode)
	}
	var result struct {
		StatusCode int `json:"status_code"`
		Data       struct {
			TradeID     string          `json:"trade_id"`
			OrderID     string          `json:"order_id"`
			Address     string          `json:"token"`
			TradeType   string          `json:"trade_type"`
			Fiat        string          `json:"fiat"`
			Amount      decimal.Decimal `json:"amount"`
			Actual      decimal.Decimal `json:"actual_amount"`
			ExpiresIn   int64           `json:"expiration_time"`
			OrderStatus int             `json:"status"`
		} `json:"data"`
	}
	const maxResponse = 16 << 10
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(responseBody) > maxResponse || common.Unmarshal(responseBody, &result) != nil || result.StatusCode != 200 {
		return "", errors.New("BEpusdt rejected the order or returned an invalid response")
	}
	data := result.Data
	addressMatches := strings.EqualFold(data.Address, address)
	if network == NetworkTRON {
		addressMatches = data.Address == address
	}
	if !bepusdtTradeIDPattern.MatchString(data.TradeID) || data.OrderID != orderID || !addressMatches ||
		data.Amount.Exponent() < -18 || data.Amount.Exponent() > 18 || data.Actual.Exponent() < -18 || data.Actual.Exponent() > 18 ||
		data.TradeType != tradeType || data.Fiat != "USD" || !data.Amount.Equal(amount) || !data.Actual.Equal(amount) ||
		data.OrderStatus != 1 || data.ExpiresIn < 1 {
		return "", errors.New("BEpusdt returned a different payment instruction")
	}
	return data.TradeID, nil
}

type BEpusdtNotification struct {
	TradeType string `json:"trade_type"`
	OrderID   string `json:"order_id"`
	TradeID   string `json:"trade_id"`
	Address   string `json:"token"`
	TxHash    string `json:"block_transaction_id"`
	Status    int    `json:"status"`
}

func (b *BEpusdt) VerifyNotification(body []byte) (BEpusdtNotification, error) {
	return b.verifyNotification(body, "")
}

// VerifyNotificationForNetwork checks the signed fields against the stored
// order's network. The pinned notifier omits trade_type; preserve it as empty
// and bind through the signed OrderID + TradeID and stored address/network.
// Notifications schedule a scan and are never settlement evidence.
func (b *BEpusdt) VerifyNotificationForNetwork(body []byte, network string) (BEpusdtNotification, error) {
	network, err := normalizeNetwork(network)
	if err != nil {
		return BEpusdtNotification{}, err
	}
	return b.verifyNotification(body, network)
}

func (b *BEpusdt) verifyNotification(body []byte, expectedNetwork string) (BEpusdtNotification, error) {
	var fields map[string]any
	var event BEpusdtNotification
	if len(body) > 16<<10 || common.Unmarshal(body, &fields) != nil || fields == nil {
		return event, errors.New("invalid BEpusdt notification")
	}
	for key, value := range fields {
		// The provider's legacy signature has no escaping for separators.
		if strings.ContainsAny(key, "&=") {
			return event, errors.New("invalid BEpusdt notification key")
		}
		switch v := value.(type) {
		case string:
			if strings.ContainsAny(v, "&=") {
				return event, errors.New("invalid BEpusdt notification value")
			}
		case nil, bool, float64:
		default:
			return event, errors.New("invalid BEpusdt notification value type")
		}
	}
	signature, _ := fields["signature"].(string)
	if subtle.ConstantTimeCompare([]byte(signature), []byte(bepUSDTSignature(fields, b.token))) != 1 {
		return event, errors.New("invalid BEpusdt notification signature")
	}
	// Read the same map that was signed; never interpret payment fields twice.
	event.OrderID, _ = fields["order_id"].(string)
	event.TradeType, _ = fields["trade_type"].(string)
	network := expectedNetwork
	if _, present := fields["trade_type"]; present {
		asset, networkID, ok := strings.Cut(event.TradeType, ".")
		spec, err := assetDefinition(networkID, strings.ToUpper(asset))
		if !ok || err != nil || spec.tradeType != event.TradeType {
			return BEpusdtNotification{}, errors.New("invalid BEpusdt notification network")
		}
		network = spec.network
	}
	if expectedNetwork != "" && network != "" && network != expectedNetwork {
		return BEpusdtNotification{}, errors.New("BEpusdt notification has a different network")
	}
	event.TradeID, _ = fields["trade_id"].(string)
	event.Address, _ = fields["token"].(string)
	event.TxHash, _ = fields["block_transaction_id"].(string)
	// Without trade_type this chooses only the address/hash encoding to check;
	// it does not assign a payment network or distinguish the two EVM chains.
	if network == "" {
		if validNetworkAddress(event.Address, NetworkTRON) {
			network = NetworkTRON
		} else {
			network = NetworkBSC
		}
	}
	status, _ := fields["status"].(float64)
	if event.OrderID == "" || len(event.OrderID) > 64 || !bepusdtTradeIDPattern.MatchString(event.TradeID) || !validNetworkAddress(event.Address, network) ||
		(status != 1 && status != 2 && status != 3) || (event.TxHash != "" && !validNetworkHash(event.TxHash, network)) || (status == 2 && event.TxHash == "") {
		return BEpusdtNotification{}, errors.New("invalid BEpusdt notification fields")
	}
	event.Status = int(status)
	return event, nil
}

func bepUSDTSignature(fields map[string]any, token string) string {
	keys := make([]string, 0, len(fields))
	for key, value := range fields {
		if key != "signature" && value != nil && value != "" {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	var joined strings.Builder
	for i, key := range keys {
		if i > 0 {
			joined.WriteByte('&')
		}
		fmt.Fprintf(&joined, "%s=%v", key, fields[key])
	}
	// MD5 is mandated by the BEpusdt wire protocol. Payment still requires
	// independent chain evidence for the original, unique deposit address.
	return fmt.Sprintf("%x", md5.Sum([]byte(joined.String()+token)))
}
