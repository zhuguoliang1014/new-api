package chainpay

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/btcsuite/btcd/btcutil/base58"
	"github.com/shopspring/decimal"
)

const (
	// TRONUSDTContract is published at https://tether.to/en/supported-protocols/.
	TRONUSDTContract = "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t"
	tronUSDTHex      = "a614f803b6fd780986a42c78ec9c7f77e6ded13c"
	// Mainnet block zero, also verified against the official TronGrid API. The
	// suffix 2b6653dc is mainnet's chain ID; testnets have different genesis IDs.
	tronGenesisID = "00000000000000001ebf88508a03865c71d452e25f4d51194196a1d22b6653dc"
)

// TRON uses the native FullNode Solidity HTTP API, not an event indexer. Every
// endpoint is under walletsolidity so both blocks and receipts are solidified:
// https://developers.tron.network/docs/confirmation-semantics
// https://developers.tron.network/reference/gettransactioninfobyblocknum-1
type TRON struct {
	endpoint           string
	apiKey             string
	http               *http.Client
	mu                 sync.Mutex
	genesisVerified    bool
	finalizedAt        time.Time
	finalizedNumber    int64
	finalizedTimestamp int64
	finalizing         chan struct{}
	retryAt            time.Time
	retryStatus        int
}

// TRONRateLimitError means the node requires a later retry. Callers must not
// advance their scan cursor. Longer cooldowns return immediately rather than
// consuming an order's scan deadline, and are shared by this client's calls.
type TRONRateLimitError struct {
	StatusCode int
	RetryAfter time.Duration
}

func (e *TRONRateLimitError) Error() string {
	return fmt.Sprintf("TRON RPC HTTP %d; retry after %s", e.StatusCode, e.RetryAfter)
}

// NewTRON accepts a node base HTTPS URL (for example https://api.trongrid.io).
// apiKey is optional and sent only as the TRON-PRO-API-KEY header.
func NewTRON(endpoint, apiKey string) (*TRON, error) {
	client, err := newRPCClient(endpoint)
	if err != nil {
		return nil, err
	}
	u, _ := url.Parse(endpoint)
	if u.RawQuery != "" || u.ForceQuery || strings.ContainsAny(apiKey, "\r\n") {
		return nil, errors.New("invalid TRON RPC URL or API key")
	}
	// Permit the explicit solidity base as well as the node root, but never
	// silently use /wallet (the unfinalized view).
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/walletsolidity")
	u.RawPath = ""
	return &TRON{endpoint: strings.TrimRight(u.String(), "/"), apiKey: apiKey, http: client}, nil
}

func (t *TRON) call(ctx context.Context, method string, params any, result any) error {
	body, err := common.Marshal(params)
	if err != nil {
		return err
	}
	resp, err := t.request(ctx, method, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("TRON %s HTTP %d", method, resp.StatusCode)
	}
	// A block can hold 2 MB of binary data; JSON receipts can be substantially
	// larger. Bound each response independently of the number of scanned blocks.
	const maxResponse = 16 << 20
	body, err = io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(body) > maxResponse {
		return fmt.Errorf("invalid TRON %s response", method)
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return fmt.Errorf("invalid TRON %s response", method)
	}
	if trimmed[0] == '{' {
		var fields map[string]common.RawMessage
		if common.Unmarshal(body, &fields) != nil || len(fields) == 0 {
			return fmt.Errorf("invalid TRON %s response", method)
		}
		for _, key := range []string{"Error", "error", "code", "message"} {
			if _, present := fields[key]; present {
				return fmt.Errorf("TRON %s RPC error", method)
			}
		}
	}
	if common.Unmarshal(body, result) != nil {
		return fmt.Errorf("invalid TRON %s result", method)
	}
	return nil
}

// request retries only rate-limited/unavailable read requests, at most twice.
// Retry-After is a minimum delay (seconds or HTTP date). A delay over two
// seconds is exposed to the caller and cached, never shortened to retry early.
func (t *TRON) request(ctx context.Context, method string, body []byte) (*http.Response, error) {
	const maxInlineWait = 2 * time.Second
	for attempt := range 3 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		t.mu.Lock()
		delay, status := time.Until(t.retryAt), t.retryStatus
		t.mu.Unlock()
		if delay > 0 {
			if delay > maxInlineWait {
				return nil, &TRONRateLimitError{StatusCode: status, RetryAfter: delay}
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint+"/walletsolidity/"+method, bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("invalid TRON %s request", method)
		}
		req.Header.Set("Content-Type", "application/json")
		if t.apiKey != "" {
			req.Header.Set("TRON-PRO-API-KEY", t.apiKey)
		}
		resp, err := t.http.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("TRON %s request failed", method)
		}
		if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode != http.StatusServiceUnavailable {
			return resp, nil
		}
		delay = (500 * time.Millisecond) << attempt
		retryAfter := strings.TrimSpace(resp.Header.Get("Retry-After"))
		if seconds, err := strconv.ParseUint(retryAfter, 10, 63); err == nil {
			const maxSeconds = uint64((1<<63 - 1) / time.Second)
			delay = max(delay, time.Duration(min(seconds, maxSeconds))*time.Second)
		} else if retryTime, err := http.ParseTime(retryAfter); err == nil {
			delay = max(delay, time.Until(retryTime))
		}
		resp.Body.Close()
		t.mu.Lock()
		if next := time.Now().Add(delay); next.After(t.retryAt) {
			t.retryAt, t.retryStatus = next, resp.StatusCode
		}
		t.mu.Unlock()
		if attempt == 2 || delay > maxInlineWait {
			return nil, &TRONRateLimitError{StatusCode: resp.StatusCode, RetryAfter: delay}
		}
	}
	return nil, errors.New("TRON RPC retry limit reached")
}

type tronBlock struct {
	ID     string `json:"blockID"`
	Header struct {
		Raw struct {
			Number    *int64 `json:"number"`
			Timestamp int64  `json:"timestamp"`
		} `json:"raw_data"`
	} `json:"block_header"`
	Transactions []struct {
		ID string `json:"txID"`
	} `json:"transactions"`
}

func (b tronBlock) valid() bool {
	return b.Header.Raw.Number != nil && *b.Header.Raw.Number > 0 &&
		fixedHex("0x"+b.ID, 32) && strings.HasPrefix(b.ID, fmt.Sprintf("%016x", *b.Header.Raw.Number)) && b.Header.Raw.Timestamp > 0
}

func (t *TRON) Finalized(ctx context.Context) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		t.mu.Lock()
		now := time.Now()
		age := now.UnixMilli() - t.finalizedTimestamp
		if !t.finalizedAt.IsZero() && now.Sub(t.finalizedAt) < 2*time.Second && age <= 120_000 && age >= -15_000 {
			head := t.finalizedNumber
			t.mu.Unlock()
			return head, nil
		}
		if pending := t.finalizing; pending != nil {
			t.mu.Unlock()
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-pending:
				continue
			}
		}
		t.finalizing = make(chan struct{})
		verifyGenesis := !t.genesisVerified
		t.mu.Unlock()
		block, err := t.fetchFinalized(ctx, verifyGenesis)
		t.mu.Lock()
		if err == nil {
			t.finalizedNumber, t.finalizedTimestamp, t.finalizedAt = *block.Header.Raw.Number, block.Header.Raw.Timestamp, time.Now()
		}
		close(t.finalizing)
		t.finalizing = nil
		t.mu.Unlock()
		if err != nil {
			return 0, err
		}
		return *block.Header.Raw.Number, nil
	}
}

func (t *TRON) fetchFinalized(ctx context.Context, verifyGenesis bool) (tronBlock, error) {
	if verifyGenesis {
		var genesis tronBlock
		if err := t.call(ctx, "getblockbynum", map[string]any{"num": 0}, &genesis); err != nil {
			return tronBlock{}, err
		}
		if genesis.ID != tronGenesisID {
			return tronBlock{}, errors.New("USDT RPC is not TRON mainnet")
		}
		// The client endpoint is immutable. Verify its mainnet identity once;
		// still refresh and check the solidified block timestamp every batch.
		t.mu.Lock()
		t.genesisVerified = true
		t.mu.Unlock()
	}
	var block tronBlock
	if err := t.call(ctx, "getnowblock", map[string]any{}, &block); err != nil {
		return tronBlock{}, err
	}
	age := time.Now().UnixMilli() - block.Header.Raw.Timestamp
	if !block.valid() || age > 120_000 || age < -15_000 {
		return tronBlock{}, errors.New("invalid or stale solidified TRON block")
	}
	return block, nil
}

type tronReceipt struct {
	ID        string `json:"id"`
	Block     *int64 `json:"blockNumber"`
	Timestamp *int64 `json:"blockTimeStamp"`
	Result    string `json:"result"`
	Receipt   struct {
		Result string `json:"result"`
	} `json:"receipt"`
	Logs []struct {
		Address string   `json:"address"`
		Topics  []string `json:"topics"`
		Data    string   `json:"data"`
	} `json:"log"`
}

func (t *TRON) Transfers(ctx context.Context, address string, from, to int64) ([]Transfer, error) {
	if !validNetworkAddress(address, NetworkTRON) || from <= 0 || to < from || to-from >= MaxTRONScanBlocks {
		return nil, errors.New("invalid TRON transfer scan")
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	head, err := t.Finalized(ctx)
	if err != nil {
		return nil, err
	}
	if to > head {
		return nil, errors.New("TRON transfer scan exceeds solidified height")
	}
	payload, _, _ := base58.CheckDecode(address)
	recipient := strings.Repeat("0", 24) + hex.EncodeToString(payload)
	transfers := make([]Transfer, 0)
	seenTransactions := make(map[string]bool)
	for height := from; height <= to; height++ {
		var block tronBlock
		if err := t.call(ctx, "getblockbynum", map[string]any{"num": height}, &block); err != nil {
			return nil, err
		}
		if !block.valid() || *block.Header.Raw.Number != height || block.Header.Raw.Timestamp > time.Now().UnixMilli()+15_000 {
			return nil, errors.New("invalid solidified TRON scan block")
		}
		transactions := make(map[string]bool, len(block.Transactions))
		for _, tx := range block.Transactions {
			id := strings.ToLower(tx.ID)
			if !validNetworkHash(id, NetworkTRON) || seenTransactions[id] {
				return nil, errors.New("invalid or duplicate TRON block transaction")
			}
			transactions[id], seenTransactions[id] = true, true
		}
		var receipts []tronReceipt
		if err := t.call(ctx, "gettransactioninfobyblocknum", map[string]any{"num": height}, &receipts); err != nil {
			return nil, err
		}
		// An incomplete receipt response must never advance a payment cursor.
		if len(receipts) != len(transactions) {
			return nil, errors.New("incomplete TRON block receipts")
		}
		for _, tx := range receipts {
			id := strings.ToLower(tx.ID)
			if !transactions[id] || tx.Block == nil || *tx.Block != height || tx.Timestamp == nil || *tx.Timestamp != block.Header.Raw.Timestamp {
				return nil, errors.New("unexpected TRON transaction receipt")
			}
			delete(transactions, id)
			// TVM success is mandatory. A failed receipt, even with forged logs,
			// is never payment evidence. Native transfers may omit receipt.result.
			if tx.Result == "FAILED" || tx.Receipt.Result != "SUCCESS" {
				continue
			}
			if tx.Result != "" && tx.Result != "SUCESS" && tx.Result != "SUCCESS" {
				return nil, errors.New("invalid TRON receipt status")
			}
			for index, log := range tx.Logs {
				if !fixedHex("0x"+log.Address, 20) {
					return nil, errors.New("invalid TRON event contract")
				}
				if !strings.EqualFold(log.Address, tronUSDTHex) || len(log.Topics) == 0 || !strings.EqualFold(log.Topics[0], transferTopic[2:]) {
					continue
				}
				if len(log.Topics) != 3 || !fixedHex("0x"+log.Topics[1], 32) || !fixedHex("0x"+log.Topics[2], 32) ||
					!strings.HasPrefix(log.Topics[1], strings.Repeat("0", 24)) || !strings.HasPrefix(log.Topics[2], strings.Repeat("0", 24)) ||
					!fixedHex("0x"+log.Data, 32) {
					return nil, errors.New("invalid TRON USDT transfer event")
				}
				if !strings.EqualFold(log.Topics[2], recipient) {
					continue
				}
				units, _ := new(big.Int).SetString(log.Data, 16)
				if units.Sign() > 0 {
					transfers = append(transfers, Transfer{Hash: id, Index: int64(index), Block: height, Amount: decimal.NewFromBigInt(units, -6), Timestamp: *tx.Timestamp / 1000})
				}
			}
		}
		if height == to {
			break
		}
	}
	return transfers, nil
}
