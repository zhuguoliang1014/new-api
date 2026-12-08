// Package chainpay reads finalized USDT transfers without holding signing keys.
package chainpay

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/btcsuite/btcd/btcutil/hdkeychain"
	"github.com/shopspring/decimal"
	"golang.org/x/crypto/sha3"
)

const (
	USDTContract  = "0x55d398326f99059ff775485246999027b3197955"
	transferTopic = "0xddf252ad1be2c89b69c2b068fc378daa952ba7f163c4a11628f55a4df523b3ef"
)

type BSC struct {
	endpoint string
	http     *http.Client
}

func NewBSC(endpoint string) (*BSC, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("USDT RPC requires an HTTPS URL")
	}
	return &BSC{endpoint: endpoint, http: &http.Client{
		Timeout:       8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// DepositAddress derives a child of the dedicated external EVM wallet branch.
func DepositAddress(publicBranch string, index uint32) (string, error) {
	if !strings.HasPrefix(publicBranch, "xpub") || index == 0 || index >= hdkeychain.HardenedKeyStart {
		return "", errors.New("invalid USDT wallet branch or address index")
	}
	key, err := hdkeychain.NewKeyFromString(publicBranch)
	if err != nil || key.IsPrivate() || key.Depth() != 4 || key.ChildIndex() != 0 {
		return "", errors.New("USDT wallet requires a public external branch at m/44'/60'/account'/0")
	}
	child, err := key.Derive(index)
	if err != nil {
		return "", fmt.Errorf("derive USDT address: %w", err)
	}
	publicKey, err := child.ECPubKey()
	if err != nil {
		return "", fmt.Errorf("derive USDT public key: %w", err)
	}
	hash := sha3.NewLegacyKeccak256()
	hash.Write(publicKey.SerializeUncompressed()[1:])
	return "0x" + hex.EncodeToString(hash.Sum(nil)[12:]), nil
}

func (b *BSC) call(ctx context.Context, method string, params []any, result any) error {
	requestBody, err := common.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, b.endpoint, bytes.NewReader(requestBody))
	if err != nil {
		return fmt.Errorf("invalid %s RPC request", method)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := b.http.Do(request)
	if err != nil {
		return fmt.Errorf("%s RPC request failed", method)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%s RPC HTTP %d", method, response.StatusCode)
	}
	var envelope struct {
		ID     int             `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	const maxResponse = 2 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	if err != nil || len(body) > maxResponse || common.Unmarshal(body, &envelope) != nil || envelope.ID != 1 {
		return fmt.Errorf("invalid %s RPC response", method)
	}
	if envelope.Error != nil {
		return fmt.Errorf("%s RPC error %d", method, envelope.Error.Code)
	}
	if len(envelope.Result) == 0 || string(envelope.Result) == "null" || common.Unmarshal(envelope.Result, result) != nil {
		return fmt.Errorf("invalid %s RPC result", method)
	}
	return nil
}

func (b *BSC) Finalized(ctx context.Context) (int64, error) {
	var chain string
	if err := b.call(ctx, "eth_chainId", []any{}, &chain); err != nil {
		return 0, err
	}
	if chain != "0x38" {
		return 0, errors.New("USDT RPC is not BNB Smart Chain mainnet")
	}
	var block struct {
		Number    string `json:"number"`
		Timestamp string `json:"timestamp"`
	}
	if err := b.call(ctx, "eth_getBlockByNumber", []any{"finalized", false}, &block); err != nil {
		return 0, err
	}
	number, numberErr := quantity(block.Number)
	timestamp, timestampErr := quantity(block.Timestamp)
	age := time.Now().Unix() - timestamp
	if numberErr != nil || timestampErr != nil || number <= 0 || age > 120 || age < -15 {
		return 0, errors.New("invalid or stale finalized BSC block")
	}
	return number, nil
}

// Transfer is a validated event from the configured USDT contract.
type Transfer struct {
	Hash   string
	Index  int64
	Block  int64
	Amount decimal.Decimal
}

func (b *BSC) Transfers(ctx context.Context, address string, from, to int64) ([]Transfer, error) {
	if !fixedHex(address, 20) || from <= 0 || to < from {
		return nil, errors.New("invalid BSC transfer scan")
	}
	recipient := "0x" + strings.Repeat("0", 24) + strings.ToLower(address[2:])
	var logs []struct {
		Address string   `json:"address"`
		Topics  []string `json:"topics"`
		Data    string   `json:"data"`
		TxHash  string   `json:"transactionHash"`
		Block   string   `json:"blockNumber"`
		Index   string   `json:"logIndex"`
		Removed bool     `json:"removed"`
	}
	if err := b.call(ctx, "eth_getLogs", []any{map[string]any{
		"fromBlock": fmt.Sprintf("0x%x", from), "toBlock": fmt.Sprintf("0x%x", to), "address": USDTContract,
		"topics": []any{transferTopic, nil, recipient},
	}}, &logs); err != nil {
		return nil, err
	}
	transfers := make([]Transfer, 0, len(logs))
	for _, item := range logs {
		block, blockErr := quantity(item.Block)
		index, indexErr := quantity(item.Index)
		if item.Removed || !strings.EqualFold(item.Address, USDTContract) || len(item.Topics) != 3 ||
			!strings.EqualFold(item.Topics[0], transferTopic) || !strings.EqualFold(item.Topics[2], recipient) ||
			!fixedHex(item.TxHash, 32) || !fixedHex(item.Data, 32) || blockErr != nil || indexErr != nil || block < from || block > to {
			return nil, errors.New("unexpected BSC USDT transfer log")
		}
		units, _ := new(big.Int).SetString(item.Data[2:], 16)
		if units.Sign() == 0 {
			continue
		}
		transfers = append(transfers, Transfer{Hash: strings.ToLower(item.TxHash), Index: index, Block: block, Amount: decimal.NewFromBigInt(units, -18)})
	}
	return transfers, nil
}

func quantity(value string) (int64, error) {
	if !strings.HasPrefix(value, "0x") {
		return 0, errors.New("invalid RPC quantity")
	}
	number, err := strconv.ParseUint(value[2:], 16, 63)
	return int64(number), err
}

func fixedHex(value string, size int) bool {
	if len(value) != 2+2*size || !strings.HasPrefix(value, "0x") {
		return false
	}
	_, err := hex.DecodeString(value[2:])
	return err == nil
}
