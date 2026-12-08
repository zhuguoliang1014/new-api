package controller

import (
	"context"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/chainpay"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

type chainNetworkHealth struct {
	ID              string `json:"id"`
	Configured      bool   `json:"configured"`
	Healthy         bool   `json:"healthy"`
	AcceptingOrders bool   `json:"accepting_orders"`
	CheckedAt       int64  `json:"checked_at"`
	Status          string `json:"status"`
}

// Configuration is immutable for the life of this process. Share a short cache
// across users so the refresh button cannot flood public RPC endpoints. A new
// process/configuration starts with an empty cache; no result is stored in DB.
type chainNetworkHealthCache struct {
	mu        sync.Mutex
	checkedAt time.Time
	networks  []chainNetworkHealth
}

var chainPaymentHealth = &chainNetworkHealthCache{}

func (cache *chainNetworkHealthCache) check(ctx context.Context, config chainUSDTSettings) []chainNetworkHealth {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if len(cache.networks) > 0 && time.Since(cache.checkedAt) < 30*time.Second {
		return append([]chainNetworkHealth(nil), cache.networks...)
	}
	// A disconnected browser cannot leave a partial result in the shared cache.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	ids := []string{"bep20", "erc20", "polygon", "trc20"}
	results := make([]chainNetworkHealth, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() {
			network := config.networks[id]
			result := chainNetworkHealth{ID: id, Status: "not_configured"}
			defer func() { result.CheckedAt = time.Now().Unix(); results[i] = result }()
			if network.chain == nil || !chainpay.ValidDepositAddress(id, network.address) {
				return
			}
			address := network.address
			result.Configured = true
			result.Status = "rpc_unavailable"
			head, err := network.chain.Finalized(ctx)
			if err != nil || head <= 0 {
				return
			}
			// Probe each supported token's exact contract/recipient log query. Reading
			// a block alone cannot prove that this RPC can reconcile incoming tokens.
			found := false
			for _, asset := range []string{"USDT", "USDC"} {
				scanner := network.scanner(asset)
				if scanner == nil {
					continue
				}
				found = true
				if _, err := scanner.Transfers(ctx, address, head, head); err != nil {
					return
				}
			}
			if !found {
				return
			}
			result.Healthy = true
			result.Status = "healthy"
		})
	}
	wg.Wait()
	cache.checkedAt = time.Now()
	cache.networks = append([]chainNetworkHealth(nil), results...)
	return results
}

func GetChainPaymentNetworkStatus(c *gin.Context) {
	config := chainUSDTConfig()
	results := chainPaymentHealth.check(c.Request.Context(), config)
	// Pausing new checkouts must apply immediately, even to cached healthy RPCs.
	for i := range results {
		network := config.networks[results[i].ID]
		results[i].AcceptingOrders = results[i].Healthy && network.createEnabled && operation_setting.IsPaymentComplianceConfirmed()
		if results[i].Healthy && !results[i].AcceptingOrders {
			results[i].Status = "paused"
		}
	}
	common.ApiSuccess(c, gin.H{"networks": results, "cache_seconds": 30})
}
