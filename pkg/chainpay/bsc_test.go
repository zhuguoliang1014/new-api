package chainpay

import (
	"context"
	"crypto/md5"
	"crypto/sha512"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/btcsuite/btcd/btcutil/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/pbkdf2"
)

func TestDepositAddressMatchesKnownEVMWallet(t *testing.T) {
	// Public Hardhat fixture, never use it for funds.
	seed := pbkdf2.Key([]byte("test test test test test test test test test test test junk"), []byte("mnemonic"), 2048, 64, sha512.New)
	key, err := hdkeychain.NewMaster(seed, &chaincfg.MainNetParams)
	require.NoError(t, err)
	const hard = hdkeychain.HardenedKeyStart
	for _, index := range []uint32{hard + 44, hard + 60, hard, 0} {
		key, err = key.Derive(index)
		require.NoError(t, err)
	}
	pub, err := key.Neuter()
	require.NoError(t, err)
	address, err := DepositAddress(pub.String(), 1)
	require.NoError(t, err)
	require.Equal(t, "0x70997970c51812dc3a010c7d01b50e0d17dc79c8", address)
	_, err = DepositAddress(key.String(), 1)
	require.Error(t, err)
}

func TestFinalizedBSCRPCVerifiesTransferIdentity(t *testing.T) {
	const address = "0x70997970c51812dc3a010c7d01b50e0d17dc79c8"
	for _, attack := range []string{"", "wrong_chain", "wrong_contract", "wrong_recipient", "removed", "pending_only"} {
		t.Run(attack, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Method string
					Params []json.RawMessage
				}
				if err := common.DecodeJsonBody(r.Body, &request); err != nil {
					t.Error(err)
					return
				}
				var result any
				switch request.Method {
				case "eth_chainId":
					result = "0x38"
					if attack == "wrong_chain" {
						result = "0x1"
					}
				case "eth_getBlockByNumber":
					if string(request.Params[0]) != `"finalized"` {
						t.Error("must use finalized BSC tag")
					}
					if attack != "pending_only" {
						result = map[string]any{"number": "0x64", "timestamp": fmt.Sprintf("0x%x", time.Now().Unix())}
					}
				case "eth_getLogs":
					var query struct {
						Address, FromBlock, ToBlock string
						Topics                      []string
					}
					if err := common.Unmarshal(request.Params[0], &query); err != nil {
						t.Error(err)
						return
					}
					to := "0x" + strings.Repeat("0", 24) + address[2:]
					if query.Address != USDTContract || query.FromBlock != "0x63" || query.ToBlock != "0x64" || len(query.Topics) != 3 || query.Topics[2] != to {
						t.Errorf("invalid filter: %+v", query)
					}
					contract := USDTContract
					if attack == "wrong_contract" {
						contract = address
					}
					if attack == "wrong_recipient" {
						to = "0x" + strings.Repeat("0", 64)
					}
					result = []map[string]any{{"address": contract, "topics": []string{transferTopic, "0x" + strings.Repeat("1", 64), to}, "data": fmt.Sprintf("0x%064x", int64(1250000000000000000)), "transactionHash": "0x" + strings.Repeat("a", 64), "blockNumber": "0x64", "logIndex": "0x1", "removed": attack == "removed"}}
				default:
					t.Errorf("unexpected RPC method: %s", request.Method)
				}
				response, marshalErr := common.Marshal(map[string]any{"id": 1, "result": result})
				if marshalErr != nil {
					t.Error(marshalErr)
					return
				}
				if _, err := w.Write(response); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			client, err := NewBSC(server.URL)
			require.NoError(t, err)
			client.http = server.Client()
			head, err := client.Finalized(context.Background())
			if attack == "wrong_chain" || attack == "pending_only" {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			transfers, err := client.Transfers(context.Background(), address, 99, head)
			if attack != "" {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Len(t, transfers, 1)
			require.Equal(t, "1.25", transfers[0].Amount.String())
		})
	}
}

func TestBEpusdtRegistersExactQuoteAndVerifiesNotifications(t *testing.T) {
	const token = "local-bepusdt-test-token-not-a-secret"
	const address = "0x70997970c51812dc3a010c7d01b50e0d17dc79c8"
	const orderID = "USDTfixture0001"
	const tradeID = "GatewayTrade000001"
	const quote = "10.25"
	var wrongAddress atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/order/create-transaction" || r.Method != http.MethodPost {
			t.Errorf("unexpected gateway request: %s %s", r.Method, r.URL.Path)
		}
		var fields map[string]any
		if err := common.DecodeJsonBody(r.Body, &fields); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		expected := "address=" + address + "&amount=10.25&fiat=USD&notify_url=https://site.example/api/chain-usdt/bepusdt/notify&order_id=" + orderID + "&rate=1&redirect_url=https://site.example/my-wallet&timeout=1800&trade_type=usdt.bep20"
		if fields["signature"] != fmt.Sprintf("%x", md5.Sum([]byte(expected+token))) {
			t.Errorf("gateway received incorrectly signed quote: %v", fields)
		}
		returnedAddress := address
		if wrongAddress.Load() {
			returnedAddress = USDTContract
		}
		fmt.Fprintf(w, `{"status_code":200,"data":{"order_id":%q,"trade_id":%q,"token":%q,"trade_type":"usdt.bep20","fiat":"USD","amount":"10.25","actual_amount":"10.25","status":1,"expiration_time":1799}}`, orderID, tradeID, returnedAddress)
	}))
	defer server.Close()
	gateway, err := NewBEpusdt(server.URL, token, "https://site.example/")
	require.NoError(t, err)
	id, err := gateway.RegisterOrder(context.Background(), orderID, address, decimal.RequireFromString(quote), 1800)
	require.NoError(t, err)
	require.Equal(t, tradeID, id)
	wrongAddress.Store(true)
	_, err = gateway.RegisterOrder(context.Background(), orderID, address, decimal.RequireFromString(quote), 1800)
	require.Error(t, err)

	tx := "0x" + strings.Repeat("1", 64)
	canonical := "actual_amount=10.25&amount=10.25&block_transaction_id=" + tx + "&order_id=" + orderID + "&status=2&token=" + address + "&trade_id=" + tradeID
	sig := fmt.Sprintf("%x", md5.Sum([]byte(canonical+token)))
	notification := fmt.Sprintf(`{"trade_id":%q,"order_id":%q,"amount":10.25,"actual_amount":"10.25","token":%q,"block_transaction_id":%q,"status":2,"signature":%q}`, tradeID, orderID, address, tx, sig)
	event, err := gateway.VerifyNotification([]byte(notification))
	require.NoError(t, err)
	require.Equal(t, BEpusdtNotification{OrderID: orderID, TradeID: tradeID, Address: address, TxHash: tx, Status: 2}, event)
	_, err = gateway.VerifyNotification([]byte(strings.Replace(notification, address, USDTContract, 1)))
	require.Error(t, err)
	_, err = gateway.VerifyNotification([]byte(strings.Replace(notification, `"actual_amount":"10.25"`, `"actual_amount":[]`, 1)))
	require.Error(t, err)
}

func TestUSDTMarketQuoteValidationAndCache(t *testing.T) {
	now := time.Now().Unix()
	for _, tc := range []struct {
		name   string
		status int
		body   string
		valid  bool
	}{
		{"valid", 200, fmt.Sprintf(`{"tether":{"cny":6.658,"last_updated_at":%d}}`, now), true},
		{"missing_price", 200, fmt.Sprintf(`{"tether":{"last_updated_at":%d}}`, now), false},
		{"negative_price", 200, fmt.Sprintf(`{"tether":{"cny":-6.658,"last_updated_at":%d}}`, now), false},
		{"outlier_price", 200, fmt.Sprintf(`{"tether":{"cny":1000,"last_updated_at":%d}}`, now), false},
		{"unbounded_exponent", 200, fmt.Sprintf(`{"tether":{"cny":1e999999999,"last_updated_at":%d}}`, now), false},
		{"stale_price", 200, fmt.Sprintf(`{"tether":{"cny":6.658,"last_updated_at":%d}}`, now-301), false},
		{"future_price", 200, fmt.Sprintf(`{"tether":{"cny":6.658,"last_updated_at":%d}}`, now+120), false},
		{"missing_time", 200, `{"tether":{"cny":6.658}}`, false},
		{"bad_json", 200, `<html>unavailable</html>`, false},
		{"rate_limit", 429, `{}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client := NewCNYQuoteClient("")
			client.endpoint, client.http = server.URL, server.Client()
			quote, err := client.Quote(context.Background())
			if tc.valid {
				require.NoError(t, err)
				require.Equal(t, "6.658", quote.Rate.String())
				require.Equal(t, now, quote.UpdatedAt)
			} else {
				require.Error(t, err)
			}
			_, _ = client.Quote(context.Background())
			require.Equal(t, int32(1), requests.Load())
		})
	}
}

func TestUSDTCNYConversionUsesRechargePrice(t *testing.T) {
	for _, tc := range []struct{ price, want, credit string }{{"1", "6.658", "166.45"}, {"7.2", "0.924722222222", "23.12"}, {"2", "3.329", "83.23"}} {
		rate, err := CreditRateFromCNY(decimal.RequireFromString("6.658"), decimal.RequireFromString(tc.price))
		require.NoError(t, err)
		require.Equal(t, tc.want, rate.String())
		require.Equal(t, tc.credit, decimal.NewFromInt(25).Mul(rate).Round(2).StringFixed(2))
	}
	_, err := CreditRateFromCNY(decimal.RequireFromString("6.658"), decimal.Zero)
	require.Error(t, err)
	_, err = CreditRateFromCNY(decimal.RequireFromString("6.658"), decimal.NewFromInt(-1))
	require.Error(t, err)
}
