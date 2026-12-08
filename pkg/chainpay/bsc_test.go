package chainpay

import (
	"context"
	"crypto/md5"
	"crypto/sha512"
	"encoding/json"
	"fmt"
	"maps"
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
	"github.com/stretchr/testify/assert"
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
	eth, err := DepositAddressForNetwork(pub.String(), 1, NetworkEthereum)
	require.NoError(t, err)
	assert.Equal(t, address, eth)
	tron, err := DepositAddressForNetwork(pub.String(), 1, NetworkTRON)
	require.NoError(t, err)
	assert.Equal(t, "TLEaY8XoqpBmndLsjcfThgdKLN1ssNuUcF", tron)
	for _, network := range []string{NetworkBSC, NetworkEthereum, NetworkTRON} {
		_, err = DepositAddressForNetwork(pub.String(), 0, network)
		require.Error(t, err)
		_, err = DepositAddressForNetwork(pub.String(), hdkeychain.HardenedKeyStart, network)
		require.Error(t, err)
		_, err = DepositAddressForNetwork(key.String(), 1, network)
		require.Error(t, err)
	}
	_, err = DepositAddressForNetwork(pub.String(), 1, "unknown")
	require.Error(t, err)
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
					assert.Contains(t, []string{`"finalized"`, `"0x64"`}, string(request.Params[0]))
					if attack != "pending_only" {
						result = map[string]any{"number": "0x64", "hash": "0x" + strings.Repeat("b", 64), "timestamp": fmt.Sprintf("0x%x", time.Now().Unix())}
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
					result = []map[string]any{{"address": contract, "topics": []string{transferTopic, "0x" + strings.Repeat("0", 24) + address[2:], to}, "data": fmt.Sprintf("0x%064x", int64(1250000000000000000)), "transactionHash": "0x" + strings.Repeat("a", 64), "blockNumber": "0x64", "blockHash": "0x" + strings.Repeat("b", 64), "logIndex": "0x1", "removed": attack == "removed"}}
				default:
					t.Errorf("unexpected RPC method: %s", request.Method)
				}
				response, marshalErr := common.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "result": result})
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

func TestEthereumScannerFinalityAndNetworkIsolation(t *testing.T) {
	const address = "0x70997970c51812dc3a010c7d01b50e0d17dc79c8"
	for _, attack := range []string{"", "bsc_chain", "bsc_contract", "stale", "future", "duplicate", "out_of_range", "malformed_amount", "wrong_id", "missing_version", "null_logs", "rpc_error", "noncanonical_quantity", "pending", "header_hash", "header_height", "header_time", "header_future", "two_events"} {
		t.Run(attack, func(t *testing.T) {
			blockTime := time.Now().Unix() - 19*60
			var blockRequests atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Method string
					Params []json.RawMessage
				}
				if !assert.NoError(t, common.DecodeJsonBody(r.Body, &request)) {
					w.WriteHeader(400)
					return
				}
				var result any
				switch request.Method {
				case "eth_chainId":
					result = "0x1"
					if attack == "bsc_chain" {
						result = "0x38"
					}
				case "eth_getBlockByNumber":
					assert.Contains(t, []string{`"finalized"`, `"0x64"`}, string(request.Params[0]))
					// Healthy Ethereum finalized blocks normally lag by minutes.
					timestamp := blockTime
					if attack == "stale" {
						timestamp = time.Now().Unix() - 31*60
					}
					if attack == "future" {
						timestamp = time.Now().Unix() + 60
					}
					header := map[string]any{"number": "0x64", "hash": "0x" + strings.Repeat("b", 64), "timestamp": fmt.Sprintf("0x%x", timestamp)}
					if string(request.Params[0]) == `"0x64"` {
						blockRequests.Add(1)
						switch attack {
						case "header_hash":
							header["hash"] = "0x" + strings.Repeat("c", 64)
						case "header_height":
							header["number"] = "0x63"
						case "header_time":
							delete(header, "timestamp")
						case "header_future":
							header["timestamp"] = fmt.Sprintf("0x%x", time.Now().Unix()+60)
						}
					}
					result = header
					if attack == "pending" {
						result = nil
					}
				case "eth_getLogs":
					var filter struct {
						Address string
						Topics  []any
					}
					assert.NoError(t, common.Unmarshal(request.Params[0], &filter))
					assert.Equal(t, EthereumUSDTContract, filter.Address)
					assert.Equal(t, []any{transferTopic, nil, "0x" + strings.Repeat("0", 24) + address[2:]}, filter.Topics)
					item := map[string]any{
						"address": EthereumUSDTContract,
						"topics":  []string{transferTopic, "0x" + strings.Repeat("0", 24) + address[2:], "0x" + strings.Repeat("0", 24) + address[2:]},
						"data":    fmt.Sprintf("0x%064x", 1000), "transactionHash": "0x" + strings.Repeat("a", 64), "blockNumber": "0x64", "blockHash": "0x" + strings.Repeat("b", 64), "logIndex": "0x0",
					}
					switch attack {
					case "bsc_contract":
						item["address"] = USDTContract
					case "out_of_range":
						item["blockNumber"] = "0x65"
					case "malformed_amount":
						item["data"] = "0xzz"
					case "noncanonical_quantity":
						item["logIndex"] = "0x00"
					}
					result = []any{item}
					if attack == "two_events" {
						second := maps.Clone(item)
						second["logIndex"] = "0x1"
						result = []any{item, second}
					}
					if attack == "duplicate" {
						result = []any{item, item}
					}
					if attack == "null_logs" {
						result = nil
					}
				}
				response := map[string]any{"jsonrpc": "2.0", "id": 1, "result": result}
				if attack == "wrong_id" {
					response["id"] = 2
				}
				if attack == "missing_version" {
					delete(response, "jsonrpc")
				}
				if attack == "rpc_error" {
					response["error"] = map[string]any{"code": -32000}
				}
				body, err := common.Marshal(response)
				assert.NoError(t, err)
				_, _ = w.Write(body)
			}))
			defer server.Close()
			client, err := NewEthereum(server.URL)
			require.NoError(t, err)
			client.http = server.Client()
			// Transfers must itself validate chain ID and finalized height.
			transfers, err := client.Transfers(context.Background(), address, 99, 100)
			if attack != "" && attack != "two_events" {
				require.Error(t, err)
				assert.Nil(t, transfers)
				return
			}
			require.NoError(t, err)
			want := 1
			if attack == "two_events" {
				want = 2
			}
			require.Len(t, transfers, want)
			assert.Equal(t, "0.001", transfers[0].Amount.String())
			assert.Equal(t, blockTime, transfers[0].Timestamp)
			assert.Equal(t, int32(1), blockRequests.Load(), "one block lookup per unique height")
			_, err = client.Transfers(context.Background(), address, 100, 101)
			require.Error(t, err)
			_, err = client.Transfers(context.Background(), address, 1, MaxEVMScanBlocks+1)
			require.Error(t, err)
		})
	}
}

func TestTRONScansSolidBlocksAndSuccessfulReceipts(t *testing.T) {
	const address = "TLEaY8XoqpBmndLsjcfThgdKLN1ssNuUcF"
	const recipient = "00000000000000000000000070997970c51812dc3a010c7d01b50e0d17dc79c8"
	const txID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	for _, attack := range []string{"", "wrong_network", "stale", "future", "missing_block", "wrong_block", "missing_receipts", "duplicate_receipts", "wrong_receipt_block", "wrong_tx", "null_receipts", "rpc_error", "malformed_event", "failed", "missing_status", "top_failed", "wrong_timestamp", "wrong_contract", "wrong_recipient", "zero", "empty_block"} {
		t.Run(attack, func(t *testing.T) {
			var calls atomic.Int32
			blockTime := time.Now().UnixMilli() - 60_000
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				assert.Equal(t, "public-test-api-key", r.Header.Get("TRON-PRO-API-KEY"))
				assert.Equal(t, http.MethodPost, r.Method)
				var params struct{ Num int64 }
				assert.NoError(t, common.DecodeJsonBody(r.Body, &params))
				var result any
				switch r.URL.Path {
				case "/walletsolidity/getblockbynum", "/walletsolidity/getnowblock":
					if r.URL.Path == "/walletsolidity/getblockbynum" && params.Num == 0 {
						id := tronGenesisID
						if attack == "wrong_network" {
							id = strings.Repeat("b", 64)
						}
						result = map[string]any{"blockID": id}
						break
					}
					height, timestamp := int64(100), blockTime
					if attack == "stale" {
						timestamp -= 120_000
					}
					if attack == "future" {
						timestamp += 120_000
					}
					if attack == "wrong_block" && params.Num > 0 {
						height = 101
					}
					block := map[string]any{"blockID": fmt.Sprintf("%016x", height) + strings.Repeat("b", 48), "block_header": map[string]any{"raw_data": map[string]any{"number": height, "timestamp": timestamp}}}
					if attack != "empty_block" {
						block["transactions"] = []any{map[string]any{"txID": txID}}
					}
					result = block
					if attack == "missing_block" && params.Num > 0 {
						result = map[string]any{}
					}
				case "/walletsolidity/gettransactioninfobyblocknum":
					assert.Equal(t, int64(100), params.Num)
					// Unrelated contract and recipient events are normal within a block.
					log := map[string]any{"address": tronUSDTHex, "topics": []string{transferTopic[2:], recipient, recipient}, "data": fmt.Sprintf("%064x", 1000)}
					receipt := map[string]any{"id": txID, "blockNumber": 100, "blockTimeStamp": blockTime, "receipt": map[string]any{"result": "SUCCESS"}, "log": []any{map[string]any{"address": strings.Repeat("b", 40)}, log}}
					switch attack {
					case "failed":
						receipt["receipt"] = map[string]any{"result": "REVERT"}
					case "missing_status":
						receipt["receipt"] = map[string]any{}
					case "top_failed":
						receipt["result"] = "FAILED"
					case "wrong_receipt_block":
						receipt["blockNumber"] = 101
					case "wrong_timestamp":
						receipt["blockTimeStamp"] = blockTime + 1
					case "wrong_tx":
						receipt["id"] = strings.Repeat("c", 64)
					case "wrong_contract":
						log["address"] = USDTContract[2:]
					case "wrong_recipient":
						log["topics"] = []string{transferTopic[2:], recipient, strings.Repeat("0", 64)}
					case "malformed_event":
						log["data"] = "xyz"
					case "zero":
						log["data"] = strings.Repeat("0", 64)
					}
					result = []any{receipt}
					if attack == "missing_receipts" || attack == "empty_block" {
						result = []any{}
					}
					if attack == "duplicate_receipts" {
						result = []any{receipt, receipt}
					}
					if attack == "null_receipts" {
						result = nil
					}
				default:
					t.Errorf("unexpected endpoint %s", r.URL.Path)
					w.WriteHeader(404)
					return
				}
				if attack == "rpc_error" {
					result = map[string]any{"Error": "fixture rejection"}
				}
				body, err := common.Marshal(result)
				assert.NoError(t, err)
				_, _ = w.Write(body)
			}))
			defer server.Close()
			client, err := NewTRON(server.URL+"/walletsolidity/", "public-test-api-key")
			require.NoError(t, err)
			client.http = server.Client()
			if attack == "" {
				head, err := client.Finalized(context.Background())
				require.NoError(t, err)
				assert.Equal(t, int64(100), head)
				assert.Equal(t, int32(2), calls.Load())
			}
			transfers, err := client.Transfers(context.Background(), address, 100, 100)
			switch attack {
			case "":
				require.NoError(t, err)
				assert.Equal(t, int32(4), calls.Load(), "reuse the batch head and fetch only block plus receipts")
				require.Len(t, transfers, 1)
				assert.Equal(t, txID, transfers[0].Hash)
				assert.Equal(t, int64(1), transfers[0].Index)
				assert.Equal(t, int64(100), transfers[0].Block)
				assert.Equal(t, blockTime/1000, transfers[0].Timestamp)
				assert.True(t, transfers[0].Amount.Equal(decimal.New(1, -3)))
			case "failed", "missing_status", "top_failed", "wrong_contract", "wrong_recipient", "zero", "empty_block":
				require.NoError(t, err)
				assert.Empty(t, transfers)
			default:
				require.Error(t, err)
				assert.Nil(t, transfers)
			}
			before := calls.Load()
			_, err = client.Transfers(context.Background(), address, 1, MaxTRONScanBlocks+1)
			require.Error(t, err)
			_, err = client.Transfers(context.Background(), address[:33]+"O", 100, 100)
			require.Error(t, err)
			assert.Equal(t, before, calls.Load(), "invalid scans must not issue RPC requests")
			_, err = client.Transfers(context.Background(), address, 101, 101)
			require.Error(t, err)
		})
	}
}

func TestBEpusdtNetworkQuotesAndSignedNotifications(t *testing.T) {
	const token = "network-fixture-token-32-characters-long"
	const evm = "0x70997970c51812dc3a010c7d01b50e0d17dc79c8"
	const tron = "TLEaY8XoqpBmndLsjcfThgdKLN1ssNuUcF"
	for _, tc := range []struct{ network, tradeType, address, hash string }{
		{NetworkBSC, TradeTypeBEP20, evm, "0x" + strings.Repeat("a", 64)},
		{NetworkEthereum, TradeTypeERC20, evm, "0x" + strings.Repeat("a", 64)},
		{NetworkTRON, TradeTypeTRC20, tron, strings.Repeat("a", 64)},
	} {
		t.Run(tc.network, func(t *testing.T) {
			var rounding atomic.Bool
			var wrongNetwork atomic.Bool
			var wrongCase atomic.Bool
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var fields map[string]any
				assert.NoError(t, common.DecodeJsonBody(r.Body, &fields))
				assert.Equal(t, tc.tradeType, fields["trade_type"])
				assert.Equal(t, tc.address, fields["address"])
				assert.Equal(t, bepUSDTSignature(fields, token), fields["signature"])
				amount := fields["amount"]
				if rounding.Load() {
					amount = 0.01
				}
				tradeType := tc.tradeType
				if wrongNetwork.Load() {
					tradeType = "usdt.other"
				}
				address := tc.address
				if wrongCase.Load() {
					address = strings.ToLower(address)
				}
				body, err := common.Marshal(map[string]any{"status_code": 200, "data": map[string]any{
					"order_id": fields["order_id"], "trade_id": "GatewayTrade000001", "token": address,
					"trade_type": tradeType, "fiat": "USD", "amount": amount, "actual_amount": amount, "status": 1, "expiration_time": 1700,
				}})
				assert.NoError(t, err)
				_, _ = w.Write(body)
			}))
			defer server.Close()
			gateway, err := NewBEpusdt(server.URL, token, "https://site.example")
			require.NoError(t, err)
			for _, amount := range []string{"0.001", "1.125", "1000"} {
				id, err := gateway.RegisterOrderForNetwork(context.Background(), "Order0001", tc.address, decimal.RequireFromString(amount), 1800, tc.network)
				require.NoError(t, err)
				assert.Equal(t, "GatewayTrade000001", id)
			}
			before := calls.Load()
			for _, amount := range []string{"0", "0.0009", "0.0011", "1000.001", "-1", "1e999999999"} {
				_, err = gateway.RegisterOrderForNetwork(context.Background(), "Order0001", tc.address, decimal.RequireFromString(amount), 1800, tc.network)
				require.Error(t, err)
			}
			assert.Equal(t, before, calls.Load())
			rounding.Store(true)
			_, err = gateway.RegisterOrderForNetwork(context.Background(), "Order0001", tc.address, decimal.New(1, -3), 1800, tc.network)
			require.Error(t, err, "rounded minimum quote must be rejected")
			rounding.Store(false)
			wrongNetwork.Store(true)
			_, err = gateway.RegisterOrderForNetwork(context.Background(), "Order0001", tc.address, decimal.New(1, -3), 1800, tc.network)
			require.Error(t, err)
			wrongNetwork.Store(false)
			if tc.network == NetworkTRON {
				wrongCase.Store(true)
				_, err = gateway.RegisterOrderForNetwork(context.Background(), "Order0001", tc.address, decimal.New(1, -3), 1800, tc.network)
				require.Error(t, err, "TRON instructions are case-sensitive")
			}

			fields := map[string]any{"trade_type": tc.tradeType, "order_id": "Order0001", "trade_id": "GatewayTrade000001", "token": tc.address, "status": 2, "block_transaction_id": tc.hash}
			fields["signature"] = bepUSDTSignature(fields, token)
			body, err := common.Marshal(fields)
			require.NoError(t, err)
			event, err := gateway.VerifyNotificationForNetwork(body, tc.network)
			require.NoError(t, err)
			assert.Equal(t, tc.tradeType, event.TradeType)
			assert.Equal(t, tc.hash, event.TxHash)
			autoEvent, err := gateway.VerifyNotification(body)
			require.NoError(t, err)
			assert.Equal(t, event, autoEvent, "signed network selects notification validation")
			for _, other := range []string{NetworkBSC, NetworkEthereum, NetworkTRON} {
				if other == tc.network {
					continue
				}
				_, err = gateway.VerifyNotificationForNetwork(body, other)
				require.Error(t, err, "signed network must match the original order")
			}
			for _, malformed := range []string{"bad_address", "bad_hash", "empty_hash", "null_type", "empty_type", "non_string_type"} {
				fields["token"], fields["block_transaction_id"], fields["trade_type"] = tc.address, tc.hash, tc.tradeType
				switch malformed {
				case "bad_address":
					fields["token"] = strings.ToLower(tron)
				case "bad_hash":
					if tc.network == NetworkTRON {
						fields["block_transaction_id"] = "0x" + tc.hash
					} else {
						fields["block_transaction_id"] = tc.hash[2:]
					}
				case "empty_hash":
					fields["block_transaction_id"] = ""
				case "null_type":
					fields["trade_type"] = nil
				case "empty_type":
					fields["trade_type"] = ""
				case "non_string_type":
					fields["trade_type"] = true
				}
				fields["signature"] = bepUSDTSignature(fields, token)
				body, err = common.Marshal(fields)
				require.NoError(t, err)
				_, err = gateway.VerifyNotificationForNetwork(body, tc.network)
				require.Error(t, err, malformed)
			}
			fields["token"], fields["block_transaction_id"] = tc.address, tc.hash
			delete(fields, "trade_type")
			fields["signature"] = bepUSDTSignature(fields, token)
			body, err = common.Marshal(fields)
			require.NoError(t, err)
			_, err = gateway.VerifyNotificationForNetwork(body, tc.network)
			require.NoError(t, err)
			legacy, err := gateway.VerifyNotification(body)
			require.NoError(t, err)
			assert.Empty(t, legacy.TradeType, "omitted network must bind through the stored order")
		})
	}
}

func TestTRONRateLimitRetryAndCooldown(t *testing.T) {
	for _, tc := range []struct {
		name, retryAfter          string
		status                    int
		alwaysLimited, cancelWait bool
		wantCalls                 int32
	}{
		{name: "bounded_retry_success", status: 429, wantCalls: 2},
		{name: "bounded_retry_exhausted", status: 429, alwaysLimited: true, wantCalls: 3},
		{name: "retry_after_seconds", retryAfter: "30", status: 429, wantCalls: 1},
		{name: "retry_after_http_date", retryAfter: time.Now().Add(30 * time.Second).UTC().Format(http.TimeFormat), status: 503, wantCalls: 1},
		{name: "retry_wait_cancelled", retryAfter: "1", status: 429, cancelWait: true, wantCalls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempt := calls.Add(1)
				if attempt == 1 || tc.alwaysLimited {
					if tc.retryAfter != "" {
						w.Header().Set("Retry-After", tc.retryAfter)
					}
					w.WriteHeader(tc.status)
					return
				}
				_, _ = w.Write([]byte(`{"blockID":"fixture"}`))
			}))
			defer server.Close()
			client, err := NewTRON(server.URL, "")
			require.NoError(t, err)
			client.http = server.Client()
			ctx := context.Background()
			if tc.cancelWait {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 100*time.Millisecond)
				defer cancel()
			}
			var result map[string]any
			err = client.call(ctx, "getnowblock", map[string]any{}, &result)
			if tc.name == "bounded_retry_success" {
				require.NoError(t, err)
				assert.Equal(t, "fixture", result["blockID"])
			} else if tc.cancelWait {
				require.ErrorIs(t, err, context.DeadlineExceeded)
			} else {
				var limited *TRONRateLimitError
				require.ErrorAs(t, err, &limited)
				assert.Equal(t, tc.status, limited.StatusCode)
				if tc.retryAfter != "" {
					assert.Greater(t, limited.RetryAfter, 20*time.Second)
					err = client.call(context.Background(), "getblockbynum", map[string]any{"num": 100}, &result)
					require.ErrorAs(t, err, &limited)
				}
			}
			assert.Equal(t, tc.wantCalls, calls.Load(), "bounded retries and shared cooldown must not hammer the node")
		})
	}
}

func TestTRONFinalizedCacheAndRefresh(t *testing.T) {
	var genesisCalls, headCalls atomic.Int32
	var stale atomic.Bool
	headerTime := time.Now().UnixMilli() - 60_000
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var result any
		switch r.URL.Path {
		case "/walletsolidity/getblockbynum":
			genesisCalls.Add(1)
			result = map[string]any{"blockID": tronGenesisID}
		case "/walletsolidity/getnowblock":
			headCalls.Add(1)
			timestamp := headerTime
			if stale.Load() {
				timestamp -= 120_000
			}
			result = map[string]any{"blockID": fmt.Sprintf("%016x", 100) + strings.Repeat("b", 48), "block_header": map[string]any{"raw_data": map[string]any{"number": 100, "timestamp": timestamp}}}
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		body, err := common.Marshal(result)
		assert.NoError(t, err)
		_, _ = w.Write(body)
	}))
	defer server.Close()
	client, err := NewTRON(server.URL, "")
	require.NoError(t, err)
	client.http = server.Client()
	head, err := client.Finalized(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(100), head)
	head, err = client.Finalized(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(100), head)
	assert.Equal(t, int32(1), genesisCalls.Load())
	assert.Equal(t, int32(1), headCalls.Load())
	// Expire the cache without sleeping. A failed refresh must not cache a
	// stale head or cause the verified mainnet genesis to be fetched again.
	client.mu.Lock()
	client.finalizedAt = time.Now().Add(-3 * time.Second)
	client.mu.Unlock()
	stale.Store(true)
	_, err = client.Finalized(context.Background())
	require.Error(t, err)
	stale.Store(false)
	_, err = client.Finalized(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int32(1), genesisCalls.Load())
	assert.Equal(t, int32(3), headCalls.Load())
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = client.Finalized(cancelled)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, int32(3), headCalls.Load())
}

func TestAssetScannerTokenMatrixAndIsolation(t *testing.T) {
	const address = "0x70997970c51812dc3a010c7d01b50e0d17dc79c8"
	for _, tc := range []struct {
		network, asset, chainID, contract string
		decimals                          int
	}{
		{"bep20", "USDT", "0x38", "0x55d398326f99059ff775485246999027b3197955", 18},
		{"bep20", "USDC", "0x38", "0x8ac76a51cc950d9822d68b83fe1ad97b32cd580d", 18},
		{"erc20", "USDT", "0x1", "0xdac17f958d2ee523a2206206994597c13d831ec7", 6},
		{"erc20", "USDC", "0x1", "0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48", 6},
		{"polygon", "USDT", "0x89", "0xc2132d05d31c914a87c6611c10748aeb04b58e8f", 6},
		{"polygon", "USDC", "0x89", "0x3c499c542cef5e3811e1192ce70d8cc03d5c3359", 6},
	} {
		t.Run(tc.network+"_"+tc.asset, func(t *testing.T) {
			var wrongChain, wrongContract atomic.Bool
			blockTime := time.Now().Unix() - 10
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Method string
					Params []common.RawMessage
				}
				assert.NoError(t, common.DecodeJsonBody(r.Body, &request))
				var result any
				switch request.Method {
				case "eth_chainId":
					result = tc.chainID
					if wrongChain.Load() {
						result = "0x999"
					}
				case "eth_getBlockByNumber":
					result = map[string]any{"number": "0x64", "hash": "0x" + strings.Repeat("b", 64), "timestamp": fmt.Sprintf("0x%x", blockTime)}
				case "eth_getLogs":
					var filter struct {
						Address   string
						FromBlock string
						ToBlock   string
					}
					assert.NoError(t, common.Unmarshal(request.Params[0], &filter))
					assert.Equal(t, tc.contract, filter.Address)
					assert.Equal(t, "0x64", filter.FromBlock)
					contract := tc.contract
					if wrongContract.Load() {
						contract = "0x2791bca1f2de4661ed88a30c99a7a9449aa84174"
					}
					units := int64(1000)
					if tc.decimals == 18 {
						units = 1_000_000_000_000_000
					}
					result = []any{map[string]any{"address": contract, "topics": []string{transferTopic, "0x" + strings.Repeat("0", 24) + address[2:], "0x" + strings.Repeat("0", 24) + address[2:]}, "data": fmt.Sprintf("0x%064x", units), "transactionHash": "0x" + strings.Repeat("a", 64), "blockHash": "0x" + strings.Repeat("b", 64), "blockNumber": "0x64", "logIndex": "0x0"}}
				default:
					t.Errorf("unexpected method %s", request.Method)
				}
				body, err := common.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "result": result})
				assert.NoError(t, err)
				_, _ = w.Write(body)
			}))
			defer server.Close()
			scanner, err := NewAssetScanner(server.URL, tc.network, tc.asset)
			require.NoError(t, err)
			scanner.(*BSC).http = server.Client()
			transfers, err := scanner.Transfers(context.Background(), address, 100, 100)
			require.NoError(t, err)
			require.Len(t, transfers, 1)
			assert.Equal(t, "0.001", transfers[0].Amount.String())
			assert.Equal(t, blockTime, transfers[0].Timestamp)
			wrongContract.Store(true)
			_, err = scanner.Transfers(context.Background(), address, 100, 100)
			require.Error(t, err, "USDC.e and other contracts are not the selected asset")
			wrongContract.Store(false)
			wrongChain.Store(true)
			_, err = scanner.Transfers(context.Background(), address, 100, 100)
			require.Error(t, err)
		})
	}
	for _, pair := range [][2]string{{"bep20", "BNB"}, {"erc20", "BNB"}, {"polygon", "BNB"}, {"trc20", "USDC"}, {"bep20", "usdc"}, {"unknown", "USDT"}, {"bep20", "ETH"}} {
		_, err := NewAssetScanner("https://rpc.example", pair[0], pair[1])
		require.Error(t, err)
	}
	scanner, err := NewAssetScanner("https://rpc.example", "trc20", "USDT")
	require.NoError(t, err)
	assert.IsType(t, &TRON{}, scanner)
}

func TestAssetRegistrationPreservesCoinQuoteAndNotificationType(t *testing.T) {
	const address = "0x70997970c51812dc3a010c7d01b50e0d17dc79c8"
	const token = "local-asset-contract-token-not-a-secret"
	for _, tc := range []struct{ network, asset, tradeType string }{
		{"bep20", "USDT", "usdt.bep20"}, {"bep20", "USDC", "usdc.bep20"},
		{"erc20", "USDT", "usdt.erc20"}, {"erc20", "USDC", "usdc.erc20"},
		{"polygon", "USDT", "usdt.polygon"}, {"polygon", "USDC", "usdc.polygon"},
	} {
		t.Run(tc.network+"_"+tc.asset, func(t *testing.T) {
			var wrongFiat, wrongCoin atomic.Bool
			rate := decimal.NewFromInt(1)
			precision := int32(3)
			amounts := []string{"0.001", "1000"}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var fields map[string]any
				assert.NoError(t, common.DecodeJsonBody(r.Body, &fields))
				assert.Equal(t, tc.tradeType, fields["trade_type"])
				assert.Equal(t, rate.String(), fields["rate"])
				assert.Equal(t, bepUSDTSignature(fields, token), fields["signature"])
				fiat := decimal.NewFromFloat(fields["amount"].(float64))
				coin := fiat.DivRound(rate, precision)
				if wrongFiat.Load() {
					fiat = fiat.Round(2)
				}
				if wrongCoin.Load() {
					coin = coin.Add(decimal.New(1, -precision))
				}
				body, err := common.Marshal(map[string]any{"status_code": 200, "data": map[string]any{"trade_id": "GatewayTrade000001", "order_id": fields["order_id"], "token": address, "trade_type": tc.tradeType, "fiat": "USD", "amount": fiat.String(), "actual_amount": coin.String(), "status": 1, "expiration_time": 1700}})
				assert.NoError(t, err)
				_, _ = w.Write(body)
			}))
			defer server.Close()
			gateway, err := NewBEpusdt(server.URL, token, "https://site.example")
			require.NoError(t, err)
			for _, raw := range amounts {
				amount := decimal.RequireFromString(raw)
				_, err = gateway.RegisterAssetOrder(context.Background(), "AssetOrder0001", address, amount, 1800, tc.network, tc.asset, rate)
				require.NoError(t, err, raw)
			}
			wrongFiat.Store(true)
			_, err = gateway.RegisterAssetOrder(context.Background(), "AssetOrder0001", address, decimal.RequireFromString(amounts[0]), 1800, tc.network, tc.asset, rate)
			require.Error(t, err, "gateway may not round fiat payment to cents")
			wrongFiat.Store(false)
			wrongCoin.Store(true)
			_, err = gateway.RegisterAssetOrder(context.Background(), "AssetOrder0001", address, decimal.RequireFromString(amounts[0]), 1800, tc.network, tc.asset, rate)
			require.Error(t, err, "gateway may not change the payable coin amount")
			wrongCoin.Store(false)
			_, err = gateway.RegisterAssetOrder(context.Background(), "AssetOrder0001", address, decimal.New(1, -3), 1800, tc.network, tc.asset, decimal.Zero)
			require.NoError(t, err, "stablecoin rate defaults to one")
			for _, invalidRate := range []string{"0.99", "1.01", "-1", "1e999999999"} {
				_, err = gateway.RegisterAssetOrder(context.Background(), "AssetOrder0001", address, decimal.New(1, -3), 1800, tc.network, tc.asset, decimal.RequireFromString(invalidRate))
				require.Error(t, err, "stablecoin fiat rate must be one")
			}
			fields := map[string]any{"trade_type": tc.tradeType, "order_id": "AssetOrder0001", "trade_id": "GatewayTrade000001", "token": address, "status": 2, "block_transaction_id": "0x" + strings.Repeat("a", 64)}
			fields["signature"] = bepUSDTSignature(fields, token)
			body, err := common.Marshal(fields)
			require.NoError(t, err)
			event, err := gateway.VerifyNotification(body)
			require.NoError(t, err)
			assert.Equal(t, tc.tradeType, event.TradeType, "the model must compare the signed asset/network with the stored order")
			delete(fields, "trade_type")
			fields["signature"] = bepUSDTSignature(fields, token)
			body, err = common.Marshal(fields)
			require.NoError(t, err)
			event, err = gateway.VerifyNotification(body)
			require.NoError(t, err)
			assert.Empty(t, event.TradeType, "legacy notifier identity binds through the original stored order")
		})
	}
}

func TestAssetCNYQuotesSelectCoinAndValidateBounds(t *testing.T) {
	now := time.Now().Unix()
	for _, tc := range []struct {
		asset, coinID, raw, want string
		valid                    bool
	}{
		{"USDT", "tether", "6.67", "6.67", true},
		{"USDC", "usd-coin", "6.66", "6.66", true},
		{"USDC", "usd-coin", "20.001", "", false},
		{"USDC", "usd-coin", "0.99", "", false},
	} {
		t.Run(tc.asset+"_"+tc.raw, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				assert.Equal(t, tc.coinID, r.URL.Query().Get("ids"))
				// A provider may return several coin entries. Select only the
				// requested asset instead of a different stablecoin.
				entries := map[string]any{
					"tether":   map[string]any{"cny": 6.67, "last_updated_at": now},
					"usd-coin": map[string]any{"cny": 6.66, "last_updated_at": now},
				}
				entries[tc.coinID] = map[string]any{"cny": common.RawMessage(tc.raw), "last_updated_at": now}
				body, err := common.Marshal(entries)
				assert.NoError(t, err)
				_, _ = w.Write(body)
			}))
			defer server.Close()
			client, err := NewAssetCNYQuoteClient(tc.asset, "")
			require.NoError(t, err)
			query := strings.SplitN(client.endpoint, "?", 2)[1]
			client.endpoint, client.http = server.URL+"?"+query, server.Client()
			quote, err := client.Quote(context.Background())
			if tc.valid {
				require.NoError(t, err)
				assert.Equal(t, tc.want, quote.Rate.String())
			} else {
				require.Error(t, err)
			}
			_, _ = client.Quote(context.Background())
			assert.Equal(t, int32(1), calls.Load())
		})
	}
	for _, asset := range []string{"ETH", "BNB"} {
		_, err := NewAssetCNYQuoteClient(asset, "")
		require.Error(t, err)
	}
}
