package chainpay

import "errors"

const (
	AssetUSDT       = "USDT"
	AssetUSDC       = "USDC"
	BSCUSDCContract = "0x8ac76a51cc950d9822d68b83fe1ad97b32cd580d"
	// Circle-issued contracts: https://developers.circle.com/stablecoins/usdc-contract-addresses
	EthereumUSDCContract = "0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48"
	PolygonUSDCContract  = "0x3c499c542cef5e3811e1192ce70d8cc03d5c3359"
	// Polygon PoS mapping: https://docs.polygon.technology/pos/reference/mapped-tokens
	ArbitrumUSDTContract = "0xfd086bc7cd5c481dcc9c85ebe478a1c0b69fcbb9"
	PolygonUSDTContract  = "0xc2132d05d31c914a87c6611c10748aeb04b58e8f"
)

type assetSpec struct {
	network         string
	chainID         string
	contract        string
	decimals        int32
	maxFinalizedAge int64
	tradeType       string
}

func assetDefinition(network, asset string) (assetSpec, error) {
	network, err := normalizeNetwork(network)
	if err != nil {
		return assetSpec{}, err
	}
	spec := assetSpec{network: network, decimals: 6, maxFinalizedAge: 180}
	switch network {
	case NetworkBSC:
		spec.chainID, spec.decimals = "0x38", 18
		switch asset {
		case AssetUSDT:
			spec.contract, spec.tradeType = USDTContract, TradeTypeBEP20
		case AssetUSDC:
			spec.contract, spec.tradeType = BSCUSDCContract, "usdc.bep20"
		default:
			return assetSpec{}, errors.New("unsupported BSC asset")
		}
	case NetworkEthereum:
		spec.chainID, spec.maxFinalizedAge = "0x1", 30*60
		switch asset {
		case AssetUSDT:
			spec.contract, spec.tradeType = EthereumUSDTContract, TradeTypeERC20
		case AssetUSDC:
			spec.contract, spec.tradeType = EthereumUSDCContract, "usdc.erc20"
		default:
			return assetSpec{}, errors.New("unsupported Ethereum asset")
		}
	case NetworkPolygon:
		spec.chainID, spec.maxFinalizedAge = "0x89", 5*60
		// Heimdall v2 milestones expose deterministic finality via "finalized".
		// Do not fall back to latest or to an arbitrary confirmation count.
		switch asset {
		case AssetUSDT:
			spec.contract, spec.tradeType = PolygonUSDTContract, "usdt.polygon"
		case AssetUSDC:
			spec.contract, spec.tradeType = PolygonUSDCContract, "usdc.polygon"
		default:
			return assetSpec{}, errors.New("unsupported Polygon asset")
		}
	case NetworkArbitrum:
		if asset != AssetUSDT {
			return assetSpec{}, errors.New("unsupported Arbitrum asset")
		}
		spec.chainID, spec.maxFinalizedAge = "0xa4b1", 45*60
		spec.contract, spec.tradeType = ArbitrumUSDTContract, "usdt.arbitrum"
	case NetworkTRON:
		if asset != AssetUSDT {
			return assetSpec{}, errors.New("unsupported TRON asset")
		}
		spec.contract, spec.tradeType = TRONUSDTContract, TradeTypeTRC20
	}
	return spec, nil
}

// NewAssetScanner accepts bep20, erc20, polygon, arbitrum and trc20 network IDs and
// uppercase asset symbols. Only the explicitly supported pairs are accepted.
// For a keyed TRON endpoint, use NewTRON(endpoint, apiKey) instead.
func NewAssetScanner(endpoint, network, asset string) (Scanner, error) {
	spec, err := assetDefinition(network, asset)
	if err != nil {
		return nil, err
	}
	if spec.network == NetworkTRON {
		return NewTRON(endpoint, "")
	}
	client, err := newRPCClient(endpoint)
	if err != nil {
		return nil, err
	}
	return &BSC{endpoint: endpoint, http: client, spec: spec}, nil
}

// ValidDepositAddress validates the merchant's public receiving address.
func ValidDepositAddress(network, address string) bool {
	n, err := normalizeNetwork(network)
	return err == nil && validNetworkAddress(address, n)
}
