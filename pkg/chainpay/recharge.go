package chainpay

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/shopspring/decimal"
)

// USDTNetworks lists the checkout IDs in display order. Other asset/network
// pairs remain readable only for reconciliation of previously issued orders.
func USDTNetworks() []string { return []string{"bep20", "erc20", "polygon", "arbitrum"} }

func (b *BEpusdt) SupportsRecharge() bool { return b != nil && b.infoURL != "" }

// CheckoutURL is derived solely from the configured gateway origin and the
// verified trade ID, never from a redirect URL supplied in an API response.
func (b *BEpusdt) CheckoutURL(tradeID string) string {
	if !b.SupportsRecharge() || !bepusdtTradeIDPattern.MatchString(tradeID) {
		return ""
	}
	return strings.TrimSuffix(b.infoURL, "/api/v1/pay/info") + "/pay/checkout/" + tradeID
}

type USDTCheckout struct {
	OrderID, Network, Address string
	CNY                       decimal.Decimal
	TradeID                   string
	Amount                    decimal.Decimal
}

func (o USDTCheckout) matches(data *bepusdtOrder, fiat decimal.Decimal) bool {
	spec, err := assetDefinition(o.Network, AssetUSDT)
	return err == nil && slices.Contains(USDTNetworks(), o.Network) && data.TradeType == spec.tradeType &&
		data.Fiat == "CNY" && data.OrderID == o.OrderID && strings.EqualFold(data.Address, o.Address) &&
		fiat.Exponent() >= -2 && fiat.Exponent() <= 0 && fiat.Equal(o.CNY) &&
		data.Actual.Exponent() >= -6 && data.Actual.Exponent() <= 0 && data.Actual.IsPositive() && data.Actual.LessThan(decimal.NewFromInt(1000000))
}

// CreateUSDTRecharge sends the CNY principal only. The gateway allocates the
// exact on-chain amount and may adjust it to distinguish simultaneous orders.
func (b *BEpusdt) CreateUSDTRecharge(ctx context.Context, o USDTCheckout, rate decimal.Decimal, timeout int64) (USDTCheckout, error) {
	spec, err := assetDefinition(o.Network, AssetUSDT)
	if !b.SupportsRecharge() || err != nil || !slices.Contains(USDTNetworks(), o.Network) || !validNetworkAddress(o.Address, spec.network) ||
		timeout < 180 || timeout > 3600 || rate.Exponent() < -8 || rate.Exponent() > 2 || rate.LessThan(decimal.NewFromInt(1)) || rate.GreaterThan(decimal.NewFromInt(20)) || o.OrderID == "" || len(o.OrderID) > 64 || strings.ContainsAny(o.OrderID, "&=") ||
		o.CNY.Exponent() < -2 || o.CNY.Exponent() > 5 || o.CNY.LessThan(decimal.NewFromInt(1)) || !o.CNY.LessThan(decimal.NewFromInt(1000000)) || !o.CNY.Equal(o.CNY.Truncate(2)) {
		return USDTCheckout{}, errors.New("invalid USDT checkout")
	}
	params := map[string]any{
		"order_id": o.OrderID, "amount": o.CNY.InexactFloat64(), "trade_type": spec.tradeType,
		"fiat": "CNY", "rate": rate.String(), "timeout": timeout,
		"notify_url": b.notifyURL, "redirect_url": b.redirectURL,
	}
	params["signature"] = bepUSDTSignature(params, b.token)
	data, err := b.post(ctx, b.endpoint, params)
	if err != nil {
		return USDTCheckout{}, err
	}
	base := o.CNY.DivRound(rate, 6)
	if !o.matches(data, data.Amount.Decimal) || !bepusdtTradeIDPattern.MatchString(data.TradeID) || data.OrderStatus != 1 ||
		data.ExpiresIn < 1 || data.ExpiresIn > timeout || data.Actual.LessThan(base.Sub(decimal.New(1, -3))) || data.Actual.GreaterThan(base.Add(decimal.New(101, -3))) {
		return USDTCheckout{}, errors.New("inconsistent BEpusdt checkout")
	}
	o.TradeID, o.Amount = data.TradeID, data.Actual.Decimal
	return o, nil
}

type USDTStatus int

const (
	USDTPending USDTStatus = iota + 1
	USDTPaid
	USDTClosed
	USDTConfirming
)

// QueryUSDTRecharge binds the unsigned status response to the complete checkout
// snapshot. A paid response is only a pointer to an independently verified tx.
func (b *BEpusdt) QueryUSDTRecharge(ctx context.Context, o USDTCheckout) (txHash string, status USDTStatus, err error) {
	if !b.SupportsRecharge() || !bepusdtTradeIDPattern.MatchString(o.TradeID) {
		return "", 0, errors.New("invalid BEpusdt checkout")
	}
	data, err := b.post(ctx, b.infoURL, map[string]any{"trade_id": o.TradeID})
	if err != nil {
		return "", 0, err
	}
	if data.TradeID != o.TradeID || !o.matches(data, data.Money.Decimal) || !o.Amount.Equal(data.Actual.Decimal) {
		return "", 0, errors.New("BEpusdt status does not match checkout")
	}
	switch data.OrderStatus {
	case 1:
		return "", USDTPending, nil
	case 5:
		return "", USDTConfirming, nil
	case 3, 4, 6:
		return "", USDTClosed, nil
	case 2:
		u, err := url.Parse(data.TradeURL)
		if err != nil || u.Host == "" {
			return "", 0, errors.New("missing BEpusdt transaction URL")
		}
		hash := "0x" + strings.TrimPrefix(u.Path[strings.LastIndex(u.Path, "/")+1:], "0x")
		if !fixedHex(hash, 32) {
			return "", 0, errors.New("invalid BEpusdt transaction hash")
		}
		return strings.ToLower(hash), USDTPaid, nil
	default:
		return "", 0, errors.New("unknown BEpusdt status")
	}
}

// CancelUSDTRecharge must follow a successful query for a still-pending order.
func (b *BEpusdt) CancelUSDTRecharge(ctx context.Context, tradeID string) error {
	if !b.SupportsRecharge() || !bepusdtTradeIDPattern.MatchString(tradeID) {
		return errors.New("invalid BEpusdt checkout")
	}
	params := map[string]any{"trade_id": tradeID}
	params["signature"] = bepUSDTSignature(params, b.token)
	data, err := b.post(ctx, b.cancelURL, params)
	if err != nil {
		return err
	}
	if data.TradeID != tradeID {
		return errors.New("BEpusdt cancellation does not match checkout")
	}
	return nil
}

// ConfirmUSDTNotification compares the signed notification with both the
// original checkout and the gateway's independently queried transaction.
func (b *BEpusdt) ConfirmUSDTNotification(ctx context.Context, o USDTCheckout, event BEpusdtNotification) error {
	if event.Status != 2 || event.OrderID != o.OrderID || event.TradeID != o.TradeID || !strings.EqualFold(event.Address, o.Address) ||
		!gatewayAmountPattern.MatchString(event.Actual) || !decimal.NewFromFloat(event.Amount).Equal(o.CNY) {
		return errors.New("BEpusdt notification does not match checkout")
	}
	coin, err := decimal.NewFromString(event.Actual)
	if err != nil || !coin.Equal(o.Amount) {
		return errors.New("BEpusdt notification amount does not match checkout")
	}
	hash, status, err := b.QueryUSDTRecharge(ctx, o)
	if err != nil {
		return err
	}
	if status != USDTPaid || !strings.EqualFold(hash, event.TxHash) {
		return errors.New("BEpusdt notification transaction does not match status")
	}
	return nil
}
