// Package chainpay reads finalized asset transfers without holding signing keys.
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
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/btcsuite/btcd/btcutil/base58"
	"github.com/btcsuite/btcd/btcutil/hdkeychain"
	"github.com/shopspring/decimal"
	"golang.org/x/crypto/sha3"
)

const (
	USDTContract = "0x55d398326f99059ff775485246999027b3197955"
	// EthereumUSDTContract is the mainnet contract published by Tether:
	// https://tether.to/en/supported-protocols/
	EthereumUSDTContract = "0xdac17f958d2ee523a2206206994597c13d831ec7"
	transferTopic        = "0xddf252ad1be2c89b69c2b068fc378daa952ba7f163c4a11628f55a4df523b3ef"
)

type BSC struct {
	endpoint string
	http     *http.Client
	spec     assetSpec
}

func NewBSC(endpoint string) (*BSC, error) {
	client, err := newRPCClient(endpoint)
	if err != nil {
		return nil, err
	}
	spec, _ := assetDefinition(NetworkBSC, AssetUSDT)
	return &BSC{endpoint: endpoint, http: client, spec: spec}, nil
}

// Ethereum shares the EVM RPC implementation with BSC, with mainnet chain ID 1,
// Tether's ERC20 contract, six decimals and a 30-minute finality freshness limit.
type Ethereum struct{ BSC }

func NewEthereum(endpoint string) (*Ethereum, error) {
	b, err := NewBSC(endpoint)
	if err != nil {
		return nil, err
	}
	b.spec, _ = assetDefinition(NetworkEthereum, AssetUSDT)
	return &Ethereum{BSC: *b}, nil
}

// DepositAddress derives a child of the dedicated external EVM wallet branch.
func DepositAddress(publicBranch string, index uint32) (string, error) {
	return DepositAddressForNetwork(publicBranch, index, NetworkBSC)
}

// DepositAddressForNetwork derives a child of exactly the supplied public
// external branch. TRON encodes that same child key as Base58Check(0x41 ||
// keccak20). An EVM branch therefore remains on its nonstandard-for-TRON path;
// no automatic switch to coin type 195 takes place. A native TRON branch may
// instead be supplied explicitly. Ancestor coin types cannot be proven from an
// xpub. Callers must configure CHAIN_USDT_TRON_XPUB without an EVM fallback.
func DepositAddressForNetwork(publicBranch string, index uint32, network string) (string, error) {
	network, err := normalizeNetwork(network)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(publicBranch, "xpub") || index == 0 || index >= hdkeychain.HardenedKeyStart {
		return "", errors.New("invalid USDT wallet branch or address index")
	}
	key, err := hdkeychain.NewKeyFromString(publicBranch)
	if err != nil || key.IsPrivate() || key.Depth() != 4 || key.ChildIndex() != 0 {
		return "", errors.New("USDT wallet requires a public external branch at m/44'/coin'/account'/0")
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
	payload := hash.Sum(nil)[12:]
	if network == NetworkTRON {
		return base58.CheckEncode(payload, 0x41), nil
	}
	return "0x" + hex.EncodeToString(payload), nil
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
		JSONRPC string          `json:"jsonrpc"`
		ID      int             `json:"id"`
		Result  json.RawMessage `json:"result"`
		Error   *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	const maxResponse = 2 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	if err != nil || len(body) > maxResponse || common.Unmarshal(body, &envelope) != nil || envelope.ID != 1 || envelope.JSONRPC != "2.0" {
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
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	chainID, maxAge := b.spec.chainID, b.spec.maxFinalizedAge
	var chain string
	if err := b.call(ctx, "eth_chainId", []any{}, &chain); err != nil {
		return 0, err
	}
	if chain != chainID {
		return 0, errors.New("USDT RPC is not the configured EVM mainnet")
	}
	var block struct {
		Hash      string `json:"hash"`
		Number    string `json:"number"`
		Timestamp string `json:"timestamp"`
	}
	if err := b.call(ctx, "eth_getBlockByNumber", []any{"finalized", false}, &block); err != nil {
		return 0, err
	}
	number, numberErr := quantity(block.Number)
	timestamp, timestampErr := quantity(block.Timestamp)
	age := time.Now().Unix() - timestamp
	if numberErr != nil || timestampErr != nil || number <= 0 || !fixedHex(block.Hash, 32) || age > maxAge || age < -30 {
		return 0, errors.New("invalid or stale finalized EVM block")
	}
	return number, nil
}

// Transfer is a validated event from the configured stablecoin contract.
type Transfer struct {
	Hash   string
	Index  int64
	Block  int64
	Amount decimal.Decimal
	// Timestamp is the containing block's Unix time in seconds, verified against
	// the event's block identity. Payment expiry must use this, not scan time.
	Timestamp int64
}

func (b *BSC) Transfers(ctx context.Context, address string, from, to int64) ([]Transfer, error) {
	if !fixedHex(address, 20) || from <= 0 || to < from || to-from >= MaxEVMScanBlocks {
		return nil, errors.New("invalid EVM transfer scan")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	head, err := b.Finalized(ctx)
	if err != nil {
		return nil, err
	}
	if to > head {
		return nil, errors.New("EVM transfer scan exceeds finalized height")
	}
	contract, decimals := b.spec.contract, b.spec.decimals
	recipient := "0x" + strings.Repeat("0", 24) + strings.ToLower(address[2:])
	var logs []struct {
		Address   string   `json:"address"`
		Topics    []string `json:"topics"`
		Data      string   `json:"data"`
		TxHash    string   `json:"transactionHash"`
		Block     string   `json:"blockNumber"`
		BlockHash string   `json:"blockHash"`
		Index     string   `json:"logIndex"`
		Removed   bool     `json:"removed"`
	}
	if err := b.call(ctx, "eth_getLogs", []any{map[string]any{
		"fromBlock": fmt.Sprintf("0x%x", from), "toBlock": fmt.Sprintf("0x%x", to), "address": contract,
		"topics": []any{transferTopic, nil, recipient},
	}}, &logs); err != nil {
		return nil, err
	}
	transfers := make([]Transfer, 0, len(logs))
	seen := make(map[string]bool, len(logs))
	type eventBlock struct {
		Number string `json:"number"`
		Hash   string `json:"hash"`
		Time   string `json:"timestamp"`
	}
	blocks := make(map[int64]eventBlock)
	for _, item := range logs {
		block, blockErr := quantity(item.Block)
		index, indexErr := quantity(item.Index)
		if item.Removed || !strings.EqualFold(item.Address, contract) || len(item.Topics) != 3 ||
			!strings.EqualFold(item.Topics[0], transferTopic) || !strings.EqualFold(item.Topics[2], recipient) ||
			!fixedHex(item.Topics[1], 32) || !strings.HasPrefix(item.Topics[1][2:], strings.Repeat("0", 24)) ||
			!fixedHex(item.TxHash, 32) || !fixedHex(item.BlockHash, 32) || !fixedHex(item.Data, 32) || blockErr != nil || indexErr != nil || block < from || block > to {
			return nil, errors.New("unexpected EVM USDT transfer log")
		}
		identity := strings.ToLower(item.TxHash) + ":" + item.Index
		if seen[identity] {
			return nil, errors.New("duplicate EVM USDT transfer log")
		}
		seen[identity] = true
		header, present := blocks[block]
		if !present {
			if err := b.call(ctx, "eth_getBlockByNumber", []any{item.Block, false}, &header); err != nil {
				return nil, err
			}
			blocks[block] = header
		}
		headerNumber, numberErr := quantity(header.Number)
		timestamp, timeErr := quantity(header.Time)
		if numberErr != nil || headerNumber != block || !fixedHex(header.Hash, 32) || !strings.EqualFold(header.Hash, item.BlockHash) ||
			timeErr != nil || timestamp <= 0 || timestamp > time.Now().Unix()+15 {
			return nil, errors.New("invalid EVM transfer block identity or timestamp")
		}
		units, _ := new(big.Int).SetString(item.Data[2:], 16)
		if units.Sign() == 0 {
			continue
		}
		transfers = append(transfers, Transfer{Hash: strings.ToLower(item.TxHash), Index: index, Block: block, Amount: decimal.NewFromBigInt(units, -decimals), Timestamp: timestamp})
	}
	return transfers, nil
}

func quantity(value string) (int64, error) {
	if !strings.HasPrefix(value, "0x") || len(value) < 3 || (len(value) > 3 && value[2] == '0') {
		return 0, errors.New("invalid RPC quantity")
	}
	number, err := strconv.ParseUint(value[2:], 16, 63)
	if err == nil && value != fmt.Sprintf("0x%x", number) {
		return 0, errors.New("invalid RPC quantity")
	}
	return int64(number), err
}

func fixedHex(value string, size int) bool {
	if len(value) != 2+2*size || !strings.HasPrefix(value, "0x") {
		return false
	}
	_, err := hex.DecodeString(value[2:])
	return err == nil
}

// VerifiedUSDTTransfer requires one exact Transfer in a successful transaction
// anchored to the canonical finalized chain. Settlement checks the block time
// against the locked local order window, even if finality arrived later.
func (b *BSC) VerifiedUSDTTransfer(ctx context.Context, address, hash string, amount decimal.Decimal) (Transfer, error) {
	spec, err := assetDefinition(b.spec.network, AssetUSDT)
	if err != nil || b.spec != spec || !fixedHex(address, 20) || !fixedHex(hash, 32) || !amount.IsPositive() {
		return Transfer{}, errors.New("invalid USDT transfer request")
	}
	head, err := b.Finalized(ctx)
	if err != nil {
		return Transfer{}, err
	}
	var receipt struct {
		Hash      string `json:"transactionHash"`
		BlockHash string `json:"blockHash"`
		Number    string `json:"blockNumber"`
		Status    string `json:"status"`
		Logs      []struct {
			Address string   `json:"address"`
			Topics  []string `json:"topics"`
			Data    string   `json:"data"`
			Index   string   `json:"logIndex"`
			Removed bool     `json:"removed"`
		} `json:"logs"`
	}
	if err := b.call(ctx, "eth_getTransactionReceipt", []any{hash}, &receipt); err != nil {
		return Transfer{}, err
	}
	height, err := quantity(receipt.Number)
	if err != nil || height <= 0 || height > head || !strings.EqualFold(receipt.Hash, hash) || receipt.Status != "0x1" || !fixedHex(receipt.BlockHash, 32) {
		return Transfer{}, errors.New("USDT transaction is not finalized")
	}
	var block struct {
		Number string `json:"number"`
		Hash   string `json:"hash"`
		Time   string `json:"timestamp"`
	}
	if err := b.call(ctx, "eth_getBlockByNumber", []any{receipt.Number, false}, &block); err != nil {
		return Transfer{}, err
	}
	timestamp, err := quantity(block.Time)
	if err != nil || timestamp <= 0 || timestamp > time.Now().Unix()+15 || block.Number != receipt.Number || !strings.EqualFold(block.Hash, receipt.BlockHash) {
		return Transfer{}, errors.New("invalid USDT transaction block")
	}
	recipient := "0x" + strings.Repeat("0", 24) + address[2:]
	var match Transfer
	for _, event := range receipt.Logs {
		if event.Removed || !strings.EqualFold(event.Address, spec.contract) || len(event.Topics) != 3 || !strings.EqualFold(event.Topics[0], transferTopic) || !fixedHex(event.Topics[1], 32) || !strings.EqualFold(event.Topics[2], recipient) || !fixedHex(event.Data, 32) {
			continue
		}
		units, _ := new(big.Int).SetString(event.Data[2:], 16)
		if !amount.Equal(decimal.NewFromBigInt(units, -spec.decimals)) {
			continue
		}
		index, err := quantity(event.Index)
		if err != nil || match.Hash != "" {
			return Transfer{}, errors.New("invalid or ambiguous USDT transfer")
		}
		match = Transfer{Hash: strings.ToLower(hash), Index: index, Block: height, Timestamp: timestamp, Amount: amount}
	}
	if match.Hash == "" {
		return Transfer{}, errors.New("missing USDT transfer")
	}
	return match, nil
}
