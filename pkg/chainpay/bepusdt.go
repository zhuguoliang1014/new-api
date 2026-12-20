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

// BEpusdt allocates a USDT payment instruction for a CNY recharge. A status
// response alone is insufficient to credit a wallet.
type BEpusdt struct {
	endpoint    string
	infoURL     string
	cancelURL   string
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
	var infoURL string
	// The legacy proxy exposes only order creation. New orders also need
	// the native status endpoint on the same trusted gateway origin.
	if gateway.Path == "" || gateway.Path == "/" {
		infoURL = gateway.JoinPath("api/v1/pay/info").String()
	}
	return &BEpusdt{
		infoURL:     infoURL,
		cancelURL:   gateway.JoinPath("api/v1/order/cancel-transaction").String(),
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

// The gateway sends decimal values as both JSON numbers and strings. Reject
// exponents and oversized representations before any monetary arithmetic.
type gatewayAmount struct{ decimal.Decimal }

var gatewayAmountPattern = regexp.MustCompile(`^[0-9]{1,6}(\.[0-9]{1,6})?$`)

func (n *gatewayAmount) UnmarshalJSON(raw []byte) error {
	value := string(raw)
	if len(raw) > 0 && raw[0] == '"' {
		if err := common.Unmarshal(raw, &value); err != nil {
			return err
		}
	}
	if !gatewayAmountPattern.MatchString(value) {
		return errors.New("invalid BEpusdt amount")
	}
	parsed, err := decimal.NewFromString(value)
	if err == nil {
		n.Decimal = parsed
	}
	return err
}

type bepusdtOrder struct {
	TradeID     string        `json:"trade_id"`
	OrderID     string        `json:"order_id"`
	Address     string        `json:"token"`
	TradeType   string        `json:"trade_type"`
	Fiat        string        `json:"fiat"`
	Amount      gatewayAmount `json:"amount"`
	Money       gatewayAmount `json:"money"`
	Actual      gatewayAmount `json:"actual_amount"`
	ExpiresIn   int64         `json:"expiration_time"`
	OrderStatus int           `json:"status"`
	TradeURL    string        `json:"trade_url"`
}

func (b *BEpusdt) post(ctx context.Context, endpoint string, params map[string]any) (*bepusdtOrder, error) {
	body, err := common.Marshal(params)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("invalid BEpusdt request")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.http.Do(req)
	if err != nil {
		return nil, errors.New("BEpusdt request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("BEpusdt HTTP %d", resp.StatusCode)
	}
	var result struct {
		StatusCode int          `json:"status_code"`
		Data       bepusdtOrder `json:"data"`
	}
	const maxResponse = 16 << 10
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(responseBody) > maxResponse || common.Unmarshal(responseBody, &result) != nil || result.StatusCode != 200 {
		return nil, errors.New("BEpusdt rejected the order or returned an invalid response")
	}
	return &result.Data, nil
}

type BEpusdtNotification struct {
	TradeType string  `json:"trade_type"`
	OrderID   string  `json:"order_id"`
	TradeID   string  `json:"trade_id"`
	Address   string  `json:"token"`
	TxHash    string  `json:"block_transaction_id"`
	Amount    float64 `json:"amount"`
	Actual    string  `json:"actual_amount"`
	Status    int     `json:"status"`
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
	event.Amount, _ = fields["amount"].(float64)
	event.Actual, _ = fields["actual_amount"].(string)
	// Without trade_type this chooses only the address/hash encoding to check;
	// it does not assign a payment network or distinguish the EVM chains.
	if network == "" {
		if validNetworkAddress(event.Address, NetworkTRON) {
			network = NetworkTRON
		} else {
			network = NetworkBSC
		}
	}
	if network != NetworkTRON && len(event.TxHash) == 64 {
		event.TxHash = "0x" + event.TxHash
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
	// independent chain evidence for the original deposit address and amount.
	return fmt.Sprintf("%x", md5.Sum([]byte(joined.String()+token)))
}
