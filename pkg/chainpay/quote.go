package chainpay

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
)

const usdtCNYQuoteURL = "https://api.coingecko.com/api/v3/simple/price?ids=tether&vs_currencies=cny&include_last_updated_at=true"

var cnyQuotePricePattern = regexp.MustCompile(`^[0-9]{1,2}(\.[0-9]{1,8})?$`)

type CNYQuote struct {
	Rate      decimal.Decimal
	UpdatedAt int64
}

// CNYQuoteClient caches public market quotes without holding payment credentials.
type CNYQuoteClient struct {
	mu          sync.Mutex
	http        *http.Client
	endpoint    string
	apiKey      string
	coinID      string
	quote       CNYQuote
	fetchedAt   time.Time
	attemptedAt time.Time
	lastError   error
}

func NewCNYQuoteClient(apiKey string) *CNYQuoteClient {
	client, _ := NewAssetCNYQuoteClient(AssetUSDT, apiKey)
	return client
}

// Only USDT has a checkout quote. Historical payments use their stored snapshot.
func NewAssetCNYQuoteClient(asset, apiKey string) (*CNYQuoteClient, error) {
	if asset != AssetUSDT {
		return nil, errors.New("unsupported market quote asset")
	}
	return &CNYQuoteClient{endpoint: usdtCNYQuoteURL, apiKey: apiKey, coinID: "tether", http: &http.Client{
		Timeout:       6 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (q *CNYQuoteClient) Quote(ctx context.Context) (CNYQuote, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := time.Now()
	if !q.fetchedAt.IsZero() && now.Sub(q.fetchedAt) < time.Minute && now.Unix()-q.quote.UpdatedAt <= 300 {
		return q.quote, nil
	}
	if q.lastError == nil || now.Sub(q.attemptedAt) >= 10*time.Second {
		quote, err := q.fetch(ctx, now.Unix())
		if ctx.Err() != nil {
			return CNYQuote{}, ctx.Err()
		}
		q.attemptedAt, q.lastError = now, err
		if err == nil {
			q.quote, q.fetchedAt = quote, now
			return quote, nil
		}
	}
	// A temporary upstream failure can reuse a still-fresh market update.
	if ctx.Err() == nil && q.quote.Rate.IsPositive() && time.Now().Unix()-q.quote.UpdatedAt <= 300 {
		return q.quote, nil
	}
	return CNYQuote{}, q.lastError
}

func (q *CNYQuoteClient) fetch(ctx context.Context, now int64) (CNYQuote, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, q.endpoint, nil)
	if err != nil {
		return CNYQuote{}, errors.New("invalid USDT market quote request")
	}
	request.Header.Set("Accept", "application/json")
	if q.apiKey != "" {
		request.Header.Set("x-cg-demo-api-key", q.apiKey)
	}
	response, err := q.http.Do(request)
	if err != nil {
		return CNYQuote{}, errors.New("USDT market quote unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return CNYQuote{}, errors.New("USDT market quote unavailable")
	}
	const maxBody = 16 << 10
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBody+1))
	var data map[string]struct {
		CNY       common.RawMessage `json:"cny"`
		UpdatedAt int64             `json:"last_updated_at"`
	}
	if err != nil || len(body) > maxBody || common.Unmarshal(body, &data) != nil {
		return CNYQuote{}, errors.New("invalid USDT market quote")
	}
	entry := data[q.coinID]
	// Bound the decimal representation before parsing; an extreme exponent must
	// not trigger arbitrary-size decimal rescaling in the payment process.
	if !cnyQuotePricePattern.Match(entry.CNY) {
		return CNYQuote{}, errors.New("invalid USDT market quote")
	}
	price, err := decimal.NewFromString(string(entry.CNY))
	if err != nil {
		return CNYQuote{}, errors.New("invalid USDT market quote")
	}
	// Reject malformed, implausible, stale or future-dated prices instead of creating mispriced orders.
	minimum, maximum := decimal.NewFromInt(1), decimal.NewFromInt(20)
	if price.LessThan(minimum) || price.GreaterThan(maximum) || entry.UpdatedAt <= 0 || now-entry.UpdatedAt > 300 || entry.UpdatedAt > now+30 {
		return CNYQuote{}, errors.New("invalid or stale USDT market quote")
	}
	return CNYQuote{Rate: price, UpdatedAt: entry.UpdatedAt}, nil
}

// CreditRateFromCNY converts the CNY value of USDT into the site's USD-denominated wallet units.
// The unit price is the same CNY charge per wallet USD used by online recharges.
func CreditRateFromCNY(usdtCNY, cnyPerCredit decimal.Decimal) (decimal.Decimal, error) {
	if usdtCNY.LessThan(decimal.NewFromInt(1)) || usdtCNY.GreaterThan(decimal.NewFromInt(20)) || !cnyPerCredit.IsPositive() {
		return decimal.Zero, errors.New("invalid USDT credit conversion")
	}
	rate := usdtCNY.DivRound(cnyPerCredit, 12)
	if !rate.IsPositive() {
		return decimal.Zero, errors.New("invalid USDT credit conversion")
	}
	return rate, nil
}
