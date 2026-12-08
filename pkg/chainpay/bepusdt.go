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

const bepUSDTTradeType = "usdt.bep20"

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
	if seconds < 1 || seconds > 3600 {
		return "", errors.New("USDT order has insufficient time for BEpusdt registration")
	}
	params := map[string]any{
		"order_id": orderID, "address": address, "amount": amount.InexactFloat64(),
		"rate": "1", "fiat": "USD", "trade_type": bepUSDTTradeType, "timeout": max(seconds, 180),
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
	if !bepusdtTradeIDPattern.MatchString(data.TradeID) || data.OrderID != orderID || !strings.EqualFold(data.Address, address) ||
		data.TradeType != bepUSDTTradeType || data.Fiat != "USD" || !data.Amount.Equal(amount) || !data.Actual.Equal(amount) ||
		data.OrderStatus != 1 || data.ExpiresIn < 1 {
		return "", errors.New("BEpusdt returned a different payment instruction")
	}
	return data.TradeID, nil
}

type BEpusdtNotification struct {
	OrderID string `json:"order_id"`
	TradeID string `json:"trade_id"`
	Address string `json:"token"`
	TxHash  string `json:"block_transaction_id"`
	Status  int    `json:"status"`
}

func (b *BEpusdt) VerifyNotification(body []byte) (BEpusdtNotification, error) {
	var fields map[string]any
	var event BEpusdtNotification
	if err := common.Unmarshal(body, &fields); err != nil {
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
	event.TradeID, _ = fields["trade_id"].(string)
	event.Address, _ = fields["token"].(string)
	event.TxHash, _ = fields["block_transaction_id"].(string)
	status, _ := fields["status"].(float64)
	if event.OrderID == "" || len(event.OrderID) > 64 || !bepusdtTradeIDPattern.MatchString(event.TradeID) || !fixedHex(event.Address, 20) ||
		(status != 1 && status != 2 && status != 3) || (status == 2 && !fixedHex(event.TxHash, 32)) {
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
