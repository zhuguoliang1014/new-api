package chainpay

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/btcsuite/btcd/btcutil/base58"
)

const (
	NetworkBSC      = "bsc"
	NetworkEthereum = "ethereum"
	NetworkTRON     = "tron"
	NetworkPolygon  = "polygon"
	NetworkArbitrum = "arbitrum"
	// MaxTRONScanBlocks bounds the two HTTP requests needed per scanned block.
	MaxTRONScanBlocks int64 = 12
	MaxEVMScanBlocks  int64 = 500
)

// Scanner reads finalized mainnet asset transfers without signing keys. Transfers
// validates its own finalized upper bound; callers may persist a cursor only
// after a successful scan. Use a separate cursor and event identity per network.
type Scanner interface {
	Finalized(context.Context) (int64, error)
	Transfers(context.Context, string, int64, int64) ([]Transfer, error)
}

var (
	_ Scanner = (*BSC)(nil)
	_ Scanner = (*Ethereum)(nil)
	_ Scanner = (*TRON)(nil)
)

func normalizeNetwork(network string) (string, error) {
	switch network {
	case NetworkBSC, "bep20", "usdt.bep20":
		return NetworkBSC, nil
	case NetworkEthereum, "erc20", "usdt.erc20":
		return NetworkEthereum, nil
	case NetworkTRON, "trc20", "usdt.trc20":
		return NetworkTRON, nil
	case NetworkArbitrum, "usdt.arbitrum":
		return NetworkArbitrum, nil
	case NetworkPolygon, "usdt.polygon":
		return NetworkPolygon, nil
	default:
		return "", errors.New("unsupported payment network")
	}
}

func newRPCClient(endpoint string) (*http.Client, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("USDT RPC requires an HTTPS URL")
	}
	return &http.Client{
		Timeout:       8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

func validNetworkAddress(address, network string) bool {
	if network != NetworkTRON {
		return fixedHex(address, 20)
	}
	if len(address) != 34 || address[0] != 'T' {
		return false
	}
	payload, version, err := base58.CheckDecode(address)
	return err == nil && version == 0x41 && len(payload) == 20
}

func validNetworkHash(hash, network string) bool {
	if network == NetworkTRON {
		return fixedHex("0x"+hash, 32)
	}
	return fixedHex(hash, 32)
}
