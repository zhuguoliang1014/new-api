package model

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/chainpay"
	"github.com/btcsuite/btcd/btcutil/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestChainUSDTSettlement(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(":memory:")
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN is not configured")
				}
				driver = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN is not configured")
				}
				driver = postgres.Open(dsn)
			}
			db, err := gorm.Open(driver, &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			if dialect == "sqlite" {
				sqlDB.SetMaxOpenConns(1)
			}
			previousDB, previousLogDB, previousType := DB, LOG_DB, common.MainDatabaseType()
			DB, LOG_DB = db, db
			common.SetMainDatabaseType(common.DatabaseType(dialect))
			tables := []any{&User{}, &TopUp{}, &ChainUSDTOrder{}, &ChainUSDTReceipt{}, &WalletCreditEmail{}, &Log{}, &SubscriptionOrder{}}
			t.Cleanup(func() {
				DB, LOG_DB = previousDB, previousLogDB
				common.SetMainDatabaseType(previousType)
				require.NoError(t, db.Migrator().DropTable(tables...))
				require.NoError(t, sqlDB.Close())
			})
			// Exercise a fresh schema, then upgrade populated legacy tables with the
			// original event index and no gateway, network, or mill-precision columns.
			for range 2 {
				require.NoError(t, db.AutoMigrate(tables...))
				require.NoError(t, MigrateChainUSDTNetwork(db))
			}
			require.NoError(t, db.Migrator().DropIndex(&ChainUSDTReceipt{}, "idx_chain_usdt_network_event"))
			require.NoError(t, db.Migrator().DropColumn(&ChainUSDTReceipt{}, "network"))
			require.NoError(t, db.Migrator().DropColumn(&ChainUSDTReceipt{}, "asset"))
			require.NoError(t, db.Exec("CREATE UNIQUE INDEX idx_chain_usdt_event ON chain_usdt_receipts (tx_hash, log_index)").Error)
			require.NoError(t, db.Migrator().DropColumn(&ChainUSDTOrder{}, "network"))
			require.NoError(t, db.Migrator().DropColumn(&ChainUSDTOrder{}, "pay_millis"))
			require.NoError(t, db.Migrator().DropColumn(&ChainUSDTOrder{}, "asset"))
			require.NoError(t, db.Migrator().DropColumn(&ChainUSDTOrder{}, "pay_amount"))
			require.NoError(t, db.Migrator().DropColumn(&ChainUSDTOrder{}, "bepusdt_trade_id"))
			legacyAddress := "0x" + strings.Repeat("c", 40)
			require.NoError(t, db.Model(&ChainUSDTOrder{}).Omit("bepusdt_trade_id", "network", "pay_millis", "asset", "pay_amount").Create(map[string]any{
				"top_up_id": 8000, "address": legacyAddress, "wallet_branch_id": "fixture", "pay_cents": 250,
				"quota": 1625000, "next_block": 80, "next_check": 0,
			}).Error)
			legacyHash := "0x" + strings.Repeat("d", 64)
			require.NoError(t, db.Model(&ChainUSDTReceipt{}).Omit("network", "asset").Create(map[string]any{
				"top_up_id": 8000, "tx_hash": legacyHash, "log_index": 0, "block_number": 80,
				"amount": "2.5", "disposition": "amount_mismatch",
			}).Error)
			for pass := range 2 {
				require.NoError(t, db.AutoMigrate(tables...))
				require.NoError(t, MigrateChainUSDTNetwork(db))
				if pass == 0 {
					require.NoError(t, db.Model(&ChainUSDTOrder{}).Where("top_up_id = ?", 8000).Update("network", "").Error)
					require.NoError(t, db.Model(&ChainUSDTReceipt{}).Where("top_up_id = ?", 8000).Update("network", "").Error)
					require.NoError(t, db.Model(&ChainUSDTOrder{}).Where("top_up_id = ?", 8000).Update("asset", "").Error)
					require.NoError(t, db.Model(&ChainUSDTReceipt{}).Where("top_up_id = ?", 8000).Update("asset", "").Error)
				}
			}
			var version string
			versionSQL := "SELECT VERSION()"
			if dialect == "sqlite" {
				versionSQL = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(versionSQL).Scan(&version).Error)
			t.Log(version)
			var legacy ChainUSDTOrder
			require.NoError(t, db.Take(&legacy, 8000).Error)
			require.Empty(t, legacy.BEpusdtTradeID)
			require.Equal(t, legacyAddress, legacy.Address)
			require.EqualValues(t, 80, legacy.NextBlock)
			assert.Equal(t, "bep20", legacy.Network)
			assert.Zero(t, legacy.PayMillis)
			assert.Empty(t, legacy.PayAmount)
			assert.Equal(t, "USDT", legacy.Asset)
			assert.True(t, decimal.New(250, -2).Equal(legacy.PaymentAmount()))
			assert.Equal(t, "bep20", (ChainUSDTOrder{}).PaymentNetwork())
			assert.Equal(t, "USDT", (ChainUSDTOrder{}).PaymentAsset())
			assert.Equal(t, "1.234", (ChainUSDTOrder{PayCents: 123, PayMillis: 1234}).PaymentAmount().String())
			assert.Equal(t, "0.001", (ChainUSDTOrder{PayAmount: "0.001", PayMillis: 1234}).PaymentAmount().String())
			assert.True(t, (ChainUSDTOrder{PayAmount: "invalid", PayMillis: 1234}).PaymentAmount().IsZero())
			var legacyReceipt ChainUSDTReceipt
			require.NoError(t, db.Where("top_up_id = ?", 8000).Take(&legacyReceipt).Error)
			assert.Equal(t, "bep20", legacyReceipt.Network)
			assert.Equal(t, "USDT", legacyReceipt.Asset)
			assert.Equal(t, "2.5", legacyReceipt.Amount)
			assert.Equal(t, legacyHash, legacyReceipt.TxHash)
			assert.False(t, db.Migrator().HasIndex(&ChainUSDTReceipt{}, "idx_chain_usdt_event"))
			indexes, err := db.Migrator().GetIndexes(&ChainUSDTReceipt{})
			require.NoError(t, err)
			foundNetworkIndex := false
			for _, index := range indexes {
				if index.Name() == "idx_chain_usdt_network_event" {
					foundNetworkIndex = true
					// The PostgreSQL driver's metadata lists columns in table order,
					// which differs from index order after adding the network column.
					assert.ElementsMatch(t, []string{"network", "tx_hash", "log_index"}, index.Columns())
					unique, known := index.Unique()
					assert.True(t, known && unique)
					if dialect == "postgres" {
						var definition string
						require.NoError(t, db.Raw("SELECT pg_get_indexdef(CAST(? AS regclass))", index.Name()).Scan(&definition).Error)
						assert.Contains(t, definition, "(network, tx_hash, log_index)")
					} else {
						assert.Equal(t, []string{"network", "tx_hash", "log_index"}, index.Columns())
					}
				}
			}
			require.True(t, foundNetworkIndex)
			duplicate := legacyReceipt
			duplicate.ID = 0
			require.Error(t, db.Create(&duplicate).Error)
			duplicate.ID, duplicate.Network = 0, "erc20"
			require.NoError(t, db.Create(&duplicate).Error)
			key, err := hdkeychain.NewMaster([]byte("chain USDT public test fixture"), &chaincfg.MainNetParams)
			require.NoError(t, err)
			const hard = hdkeychain.HardenedKeyStart
			for _, index := range []uint32{hard + 44, hard + 60, hard, 0} {
				key, err = key.Derive(index)
				require.NoError(t, err)
			}
			pub, err := key.Neuter()
			require.NoError(t, err)
			ctx := context.Background()
			user := User{Username: "chain-usdt-test", Status: common.UserStatusEnabled, Quota: 1000}
			require.NoError(t, db.Create(&user).Error)
			topUp, order, err := CreateChainUSDTOrder(ctx, user.Id, 250, 325, 1625000, 100, pub.String(), true)
			require.NoError(t, err)
			require.True(t, strings.HasPrefix(topUp.TradeNo, "USDT"))
			again, same, err := CreateChainUSDTOrder(ctx, user.Id, 500, 600, 3000000, 100, pub.String(), true)
			require.NoError(t, err)
			require.Equal(t, topUp.Id, again.Id)
			require.Equal(t, order.Address, same.Address)
			assert.EqualValues(t, 2500, order.PayMillis)
			assert.Equal(t, "bep20", order.Network)
			require.ErrorIs(t, ManualCompleteTopUp(topUp.TradeNo, ""), ErrPaymentMethodMismatch)
			require.Equal(t, ChainUSDTBEpusdtPending, same.BEpusdtTradeID)
			secondUser := User{Username: "second-usdt-test", AffCode: "usdt2", Status: common.UserStatusEnabled, Quota: 500}
			require.NoError(t, db.Create(&secondUser).Error)
			second, secondOrder, err := CreateChainUSDTOrder(ctx, secondUser.Id, 250, 325, 1625000, 100, pub.String(), true)
			require.NoError(t, err)
			require.NotEqual(t, order.Address, secondOrder.Address)
			const gatewayID = "GatewayTrade000001"
			const secondGatewayID = "GatewayTrade000002"
			require.NoError(t, RegisterChainUSDTBEpusdtOrder(ctx, topUp.Id, gatewayID))
			require.NoError(t, RegisterChainUSDTBEpusdtOrder(ctx, topUp.Id, gatewayID))
			require.ErrorIs(t, RegisterChainUSDTBEpusdtOrder(ctx, topUp.Id, secondGatewayID), gorm.ErrRecordNotFound)
			require.NoError(t, RegisterChainUSDTBEpusdtOrder(ctx, second.Id, secondGatewayID))
			require.NoError(t, db.Model(order).Update("next_check", common.GetTimestamp()+300).Error)
			event := chainpay.BEpusdtNotification{OrderID: topUp.TradeNo, TradeID: gatewayID, Address: secondOrder.Address, Status: 2}
			require.ErrorIs(t, QueueChainUSDTBEpusdtScan(ctx, event), gorm.ErrRecordNotFound)
			event.Address = order.Address
			for range 2 {
				require.NoError(t, QueueChainUSDTBEpusdtScan(ctx, event))
			}
			_, order, err = LatestChainUSDTOrder(ctx, user.Id)
			require.NoError(t, err)
			require.EqualValues(t, 100, order.NextBlock)
			require.LessOrEqual(t, order.NextCheck, common.GetTimestamp())
			require.NoError(t, db.Take(&user, user.Id).Error)
			require.Equal(t, 1000, user.Quota)
			transfers := []chainpay.Transfer{
				{Hash: "0x" + strings.Repeat("a", 64), Index: 0, Block: 100, Amount: decimal.New(249, -2)},
				{Hash: "0x" + strings.Repeat("b", 64), Index: 1, Block: 100, Amount: decimal.New(250, -2)},
				{Hash: "0x" + strings.Repeat("b", 64), Index: 2, Block: 100, Amount: decimal.New(250, -2)},
			}
			results := make(chan error, 2)
			for range 2 {
				go func() {
					results <- ApplyChainUSDTScan(ctx, *order, 100, 100, transfers)
				}()
			}
			for range 2 {
				require.NoError(t, <-results)
			}
			paid, after, err := LatestChainUSDTOrder(ctx, user.Id)
			require.NoError(t, err)
			require.Equal(t, common.TopUpStatusSuccess, paid.Status)
			require.Equal(t, int64(101), after.NextBlock)
			require.True(t, after.ReviewRequired)
			records := BuildTopUpRecords([]*TopUp{paid})
			require.Len(t, records, 1)
			require.Equal(t, "USDT", records[0].PaymentCurrency)
			require.Equal(t, 3.25, records[0].Amount)
			require.Equal(t, 2.50, records[0].Money)
			var receipts []ChainUSDTReceipt
			require.NoError(t, db.Where("top_up_id = ?", topUp.Id).Order("id").Find(&receipts).Error)
			require.Len(t, receipts, 3)
			require.Equal(t, "amount_mismatch", receipts[0].Disposition)
			require.Equal(t, "credited", receipts[1].Disposition)
			require.Equal(t, "extra_payment", receipts[2].Disposition)
			require.NoError(t, db.Take(&secondUser, secondUser.Id).Error)
			require.Equal(t, 500, secondUser.Quota)
			require.NoError(t, db.Model(after).Update("next_check", 0).Error)
			require.NoError(t, QueueChainUSDTBEpusdtScan(ctx, event))
			require.NoError(t, db.Take(after, topUp.Id).Error)
			require.Zero(t, after.NextCheck)
			other, otherChain, err := CreateChainUSDTOrder(ctx, user.Id, 250, 325, 1625000, 101, pub.String(), true)
			require.NoError(t, err)
			require.NotEqual(t, order.Address, otherChain.Address)
			require.NoError(t, db.Model(other).Update("create_time", common.GetTimestamp()-SubscriptionPendingOrderTTLSeconds-1).Error)
			late := chainpay.Transfer{Hash: fmt.Sprintf("0x%064x", 123), Block: 101, Amount: decimal.New(250, -2)}
			const lateGatewayID = "GatewayTrade000003"
			require.NoError(t, RegisterChainUSDTBEpusdtOrder(ctx, other.Id, lateGatewayID))
			require.NoError(t, QueueChainUSDTBEpusdtScan(ctx, chainpay.BEpusdtNotification{
				OrderID: other.TradeNo, TradeID: lateGatewayID, Address: otherChain.Address, TxHash: late.Hash, Status: 2,
			}))
			require.NoError(t, ApplyChainUSDTScan(ctx, *otherChain, 101, 101, []chainpay.Transfer{late}))
			latest, after, err := LatestChainUSDTOrder(ctx, user.Id)
			require.NoError(t, err)
			require.Equal(t, common.TopUpStatusExpired, latest.Status)
			require.NotZero(t, latest.PaymentReceivedAfterClose)
			require.Equal(t, late.Hash, after.ReviewTx)
			require.NoError(t, db.Take(&user, user.Id).Error)
			require.Equal(t, 1626000, user.Quota)

			t.Run("independent_networks_and_mill_precision", func(t *testing.T) {
				multi := User{Username: "multi-usdt-test", AffCode: "multi-usdt", Status: common.UserStatusEnabled, Quota: 100}
				require.NoError(t, db.Create(&multi).Error)
				type creation struct {
					topUp *TopUp
					order *ChainUSDTOrder
					err   error
				}
				created := make(chan creation, 6)
				for _, network := range []string{"bep20", "erc20", "trc20"} {
					for range 2 {
						go func() {
							topup, order, err := CreateChainUSDTOrderForNetwork(ctx, multi.Id, 1, 0, 650, 200, pub.String(), true, network)
							created <- creation{topup, order, err}
						}()
					}
				}
				orders := make(map[string]creation, 3)
				for range 6 {
					result := <-created
					require.NoError(t, result.err)
					if first, ok := orders[result.order.Network]; ok {
						assert.Equal(t, first.topUp.Id, result.topUp.Id)
						assert.Equal(t, first.order.Address, result.order.Address)
					}
					orders[result.order.Network] = result
				}
				require.Len(t, orders, 3)
				assert.NotEqual(t, orders["bep20"].topUp.Id, orders["erc20"].topUp.Id)
				assert.NotEqual(t, orders["erc20"].topUp.Id, orders["trc20"].topUp.Id)
				assert.NotEqual(t, orders["bep20"].order.Address, orders["erc20"].order.Address)
				assert.True(t, strings.HasPrefix(orders["trc20"].order.Address, "T"))
				// Both readers and scan settlement accept a legacy blank as BEP20.
				require.NoError(t, db.Model(orders["bep20"].order).Updates(map[string]any{"network": "", "asset": ""}).Error)
				defaultTopUp, defaultOrder, err := LatestChainUSDTOrder(ctx, multi.Id)
				require.NoError(t, err)
				assert.Equal(t, orders["bep20"].topUp.Id, defaultTopUp.Id)
				assert.Equal(t, "bep20", defaultOrder.Network)
				sharedHash := "0x" + strings.Repeat("e", 64)
				for _, network := range []string{"bep20", "erc20", "trc20"} {
					topup, order, err := LatestChainUSDTOrderForNetwork(ctx, multi.Id, network)
					require.NoError(t, err)
					assert.Equal(t, orders[network].topUp.Id, topup.Id)
					assert.Equal(t, 0.001, topup.Money)
					assert.Zero(t, topup.Amount)
					assert.Equal(t, "0.001", order.PaymentAmount().String())
					assert.EqualValues(t, 1, order.PayMillis)
					gateway := "GatewayMulti" + network
					require.NoError(t, RegisterChainUSDTBEpusdtOrder(ctx, topup.Id, gateway))
					require.NoError(t, db.Model(order).Update("next_check", common.GetTimestamp()+300).Error)
					notification := chainpay.BEpusdtNotification{OrderID: topup.TradeNo, TradeID: gateway, Address: order.Address, TradeType: "usdt." + network, Status: 2}
					wrongNetwork := notification
					wrongNetwork.TradeType = "usdt.erc20"
					if network == "erc20" {
						wrongNetwork.TradeType = "usdt.bep20"
					}
					require.ErrorIs(t, QueueChainUSDTBEpusdtScan(ctx, wrongNetwork), gorm.ErrRecordNotFound)
					legacyNotification := notification
					legacyNotification.TradeType = ""
					require.NoError(t, QueueChainUSDTBEpusdtScan(ctx, legacyNotification))
					if network == "trc20" {
						wrongCase := notification
						wrongCase.Address = strings.ToLower(order.Address)
						require.ErrorIs(t, QueueChainUSDTBEpusdtScan(ctx, wrongCase), gorm.ErrRecordNotFound)
					} else {
						mixedCase := notification
						mixedCase.Address = "0x" + strings.ToUpper(order.Address[2:])
						require.NoError(t, QueueChainUSDTBEpusdtScan(ctx, mixedCase))
					}
					require.NoError(t, QueueChainUSDTBEpusdtScan(ctx, notification))
					_, order, err = LatestChainUSDTOrderForNetwork(ctx, multi.Id, network)
					require.NoError(t, err)
					transfer := chainpay.Transfer{Hash: sharedHash, Index: 0, Block: 200, Amount: decimal.New(1, -3)}
					wrongScan := *order
					wrongScan.Network = "erc20"
					if network == "erc20" {
						wrongScan.Network = "bep20"
					}
					require.ErrorIs(t, ApplyChainUSDTScan(ctx, wrongScan, 200, 200, []chainpay.Transfer{transfer}), ErrPaymentMethodMismatch)
					wrongScan = *order
					wrongScan.Address = orders["erc20"].order.Address
					if network == "erc20" {
						wrongScan.Address = orders["bep20"].order.Address
					}
					require.ErrorIs(t, ApplyChainUSDTScan(ctx, wrongScan, 200, 200, []chainpay.Transfer{transfer}), ErrPaymentMethodMismatch)
					require.NoError(t, ApplyChainUSDTScan(ctx, *order, 200, 200, []chainpay.Transfer{transfer}))
					require.NoError(t, ApplyChainUSDTScan(ctx, *order, 200, 200, []chainpay.Transfer{transfer}))
					paid, after, err := LatestChainUSDTOrderForNetwork(ctx, multi.Id, network)
					require.NoError(t, err)
					assert.Equal(t, common.TopUpStatusSuccess, paid.Status)
					records := BuildTopUpRecords([]*TopUp{paid})
					require.Len(t, records, 1)
					assert.Equal(t, network, records[0].ChainNetwork)
					assert.Equal(t, 0.001, records[0].Money)
					assert.Equal(t, 0.0013, records[0].Amount)
					receipt := ChainUSDTReceipt{TopUpID: topup.Id, Network: network, TxHash: sharedHash, LogIndex: 0, BlockNumber: 200, Amount: "0.001", Disposition: "credited"}
					require.Error(t, db.Create(&receipt).Error)
					// Replaying the same event on another order in this network cannot
					// create a receipt, move its cursor, or credit the wallet again.
					next, nextOrder, err := CreateChainUSDTOrderForNetwork(ctx, multi.Id, 1, 0, 650, 200, pub.String(), false, network)
					require.NoError(t, err)
					assert.NotEqual(t, topup.Id, next.Id)
					require.Error(t, ApplyChainUSDTScan(ctx, *nextOrder, 200, 200, []chainpay.Transfer{transfer}))
					require.NoError(t, db.Take(nextOrder, next.Id).Error)
					assert.EqualValues(t, 200, nextOrder.NextBlock)
					assert.Equal(t, sharedHash, after.PaidTx)
				}
				require.NoError(t, db.Take(&multi, multi.Id).Error)
				assert.Equal(t, 2050, multi.Quota)
				var count int64
				require.NoError(t, db.Model(&ChainUSDTReceipt{}).Where("tx_hash = ?", sharedHash).Count(&count).Error)
				assert.EqualValues(t, 3, count)
				for _, payMillis := range []int64{0, -1, 1000001} {
					_, _, err := CreateChainUSDTOrderForNetwork(ctx, multi.Id, payMillis, 0, 650, 200, pub.String(), false, "bep20")
					require.ErrorIs(t, err, ErrInvalidTopUpQuota)
				}
				_, _, err = CreateChainUSDTOrderForNetwork(ctx, multi.Id, 1, 0, 650, 200, pub.String(), false, "unsupported")
				require.ErrorIs(t, err, ErrPaymentMethodMismatch)
			})

			t.Run("independent_stablecoin_assets", func(t *testing.T) {
				assetsUser := User{Username: "multi-asset-test", AffCode: "multi-asset", Status: common.UserStatusEnabled, Quota: 100}
				require.NoError(t, db.Create(&assetsUser).Error)
				pairs := []struct{ network, asset string }{
					{"bep20", "USDT"}, {"bep20", "USDC"},
					{"erc20", "USDT"}, {"erc20", "USDC"},
					{"polygon", "USDT"}, {"polygon", "USDC"},
					{"trc20", "USDT"},
				}
				type creation struct {
					topUp *TopUp
					order *ChainUSDTOrder
					err   error
				}
				created := make(chan creation, len(pairs)*2)
				for _, pair := range pairs {
					for range 2 {
						go func() {
							topup, order, err := CreateChainAssetOrder(ctx, assetsUser.Id, decimal.New(1, -3), 0, 650, 400, pub.String(), true, pair.network, pair.asset)
							created <- creation{topup, order, err}
						}()
					}
				}
				orders := make(map[string]creation, len(pairs))
				for range len(pairs) * 2 {
					result := <-created
					require.NoError(t, result.err)
					key := result.order.Network + "/" + result.order.Asset
					if first, ok := orders[key]; ok {
						assert.Equal(t, first.topUp.Id, result.topUp.Id)
						assert.Equal(t, first.order.Address, result.order.Address)
					}
					orders[key] = result
				}
				require.Len(t, orders, len(pairs))
				addresses := make(map[string]bool, len(pairs))
				for _, result := range orders {
					addresses[result.order.Address] = true
				}
				assert.Len(t, addresses, len(pairs))
				defaultTopUp, _, err := LatestChainUSDTOrder(ctx, assetsUser.Id)
				require.NoError(t, err)
				assert.Equal(t, orders["bep20/USDT"].topUp.Id, defaultTopUp.Id)
				sharedHash := "0x" + strings.Repeat("f", 64)
				for i, pair := range pairs {
					topup, order, err := LatestChainAssetOrder(ctx, assetsUser.Id, pair.network, pair.asset)
					require.NoError(t, err)
					assert.Equal(t, orders[pair.network+"/"+pair.asset].topUp.Id, topup.Id)
					assert.Equal(t, strings.ToLower(pair.asset), topup.PaymentMethod)
					assert.Equal(t, PaymentProviderChainUSDT, topup.PaymentProvider)
					assert.Equal(t, pair.asset, inferPaymentCurrency(topup.PaymentMethod, topup.PaymentProvider))
					assert.Zero(t, topup.Amount)
					amount, index := decimal.New(1, -3), int64(0)
					tradeType := strings.ToLower(pair.asset) + "." + pair.network
					if pair.asset == "USDC" {
						index = 1
					}
					assert.True(t, amount.Equal(order.PaymentAmount()))
					assert.Equal(t, amount.String(), order.PayAmount)
					assert.Equal(t, amount.InexactFloat64(), topup.Money)
					gatewayID := fmt.Sprintf("AssetTrade%08d", i)
					require.NoError(t, RegisterChainUSDTBEpusdtOrder(ctx, topup.Id, gatewayID))
					notification := chainpay.BEpusdtNotification{OrderID: topup.TradeNo, TradeID: gatewayID, Address: order.Address, TradeType: tradeType, Status: 2}
					require.NoError(t, db.Model(order).Update("next_check", common.GetTimestamp()+300).Error)
					wrongAsset := notification
					wrongAsset.TradeType = "usdc." + pair.network
					if pair.asset == "USDC" {
						wrongAsset.TradeType = "usdt." + pair.network
					}
					require.ErrorIs(t, QueueChainUSDTBEpusdtScan(ctx, wrongAsset), gorm.ErrRecordNotFound)
					require.NoError(t, QueueChainUSDTBEpusdtScan(ctx, notification))
					notification.TradeType = ""
					require.NoError(t, QueueChainUSDTBEpusdtScan(ctx, notification))
					_, order, err = LatestChainAssetOrder(ctx, assetsUser.Id, pair.network, pair.asset)
					require.NoError(t, err)
					transfer := chainpay.Transfer{Hash: sharedHash, Index: index, Block: 400, Amount: amount}
					wrongScan := *order
					wrongScan.Asset = "USDC"
					if pair.asset == "USDC" {
						wrongScan.Asset = "USDT"
					}
					require.ErrorIs(t, ApplyChainUSDTScan(ctx, wrongScan, 400, 400, []chainpay.Transfer{transfer}), ErrPaymentMethodMismatch)
					require.NoError(t, ApplyChainUSDTScan(ctx, *order, 400, 400, []chainpay.Transfer{transfer}))
					require.NoError(t, ApplyChainUSDTScan(ctx, *order, 400, 400, []chainpay.Transfer{transfer}))
					paid, _, err := LatestChainAssetOrder(ctx, assetsUser.Id, pair.network, pair.asset)
					require.NoError(t, err)
					assert.Equal(t, common.TopUpStatusSuccess, paid.Status)
					records := BuildTopUpRecords([]*TopUp{paid})
					require.Len(t, records, 1)
					assert.Equal(t, pair.asset, records[0].ChainAsset)
					assert.Equal(t, pair.asset, records[0].PaymentCurrency)
					assert.Equal(t, pair.network, records[0].ChainNetwork)
					assert.Equal(t, amount.InexactFloat64(), records[0].Money)
					assert.Greater(t, records[0].Amount, float64(0))
					var receipt ChainUSDTReceipt
					require.NoError(t, db.Where("top_up_id = ?", topup.Id).Take(&receipt).Error)
					assert.Equal(t, pair.asset, receipt.Asset)
					assert.Equal(t, index, receipt.LogIndex)
					assert.Equal(t, amount.String(), receipt.Amount)
					receipt.ID = 0
					require.Error(t, db.Create(&receipt).Error)
				}
				require.NoError(t, db.Take(&assetsUser, assetsUser.Id).Error)
				assert.Equal(t, 4650, assetsUser.Quota)
				for _, tc := range []struct{ network, asset, amount string }{
					{"trc20", "USDC", "1"}, {"bep20", "BTC", "1"},
					{"bep20", "USDC", "0.0001"}, {"bep20", "USDT", "-1"}, {"bep20", "USDT", "1000.001"},
				} {
					amount, err := decimal.NewFromString(tc.amount)
					require.NoError(t, err)
					_, _, err = CreateChainAssetOrder(ctx, assetsUser.Id, amount, 0, 5, 400, pub.String(), false, tc.network, tc.asset)
					require.Error(t, err)
				}
			})

			t.Run("finalized_inclusion_time", func(t *testing.T) {
				finalityUser := User{Username: "usdt-finality", AffCode: "usdt-finality", Status: common.UserStatusEnabled, Quota: 100}
				require.NoError(t, db.Create(&finalityUser).Error)
				createdAt := common.GetTimestamp() - SubscriptionPendingOrderTTLSeconds - 600
				fiat := TopUp{UserId: finalityUser.Id, TradeNo: "expired-fiat", PaymentProvider: PaymentProviderEpay, Status: common.TopUpStatusPending, CreateTime: createdAt}
				require.NoError(t, db.Create(&fiat).Error)
				for i, tc := range []struct {
					name   string
					status string
					offset int64
					credit bool
				}{
					{"on_time_waiting_for_finality", common.TopUpStatusPending, SubscriptionPendingOrderTTLSeconds - 1, true},
					{"before_creation", common.TopUpStatusPending, -1, false},
					{"at_deadline", common.TopUpStatusPending, SubscriptionPendingOrderTTLSeconds, false},
					{"after_deadline", common.TopUpStatusPending, SubscriptionPendingOrderTTLSeconds + 1, false},
					{"explicitly_canceled", common.TopUpStatusCanceled, 60, false},
					{"explicitly_expired", common.TopUpStatusExpired, 60, false},
					{"legacy_no_timestamp", common.TopUpStatusPending, -createdAt, false},
				} {
					t.Run(tc.name, func(t *testing.T) {
						topup, order, err := CreateChainUSDTOrderForNetwork(ctx, finalityUser.Id, 1, 0, 650, 300, pub.String(), false, "erc20")
						require.NoError(t, err)
						require.NoError(t, db.Model(topup).Updates(map[string]any{"create_time": createdAt, "status": tc.status}).Error)
						_, err = ExpirePendingTopUpOrders(common.GetTimestamp()-SubscriptionPendingOrderTTLSeconds, 100)
						require.NoError(t, err)
						require.NoError(t, db.Take(topup, topup.Id).Error)
						assert.Equal(t, tc.status, topup.Status)
						transfer := chainpay.Transfer{Hash: fmt.Sprintf("0x%064x", 1000+i), Block: 300, Timestamp: createdAt + tc.offset, Amount: decimal.New(1, -3)}
						require.NoError(t, ApplyChainUSDTScan(ctx, *order, 300, 300, []chainpay.Transfer{transfer}))
						require.NoError(t, db.Take(topup, topup.Id).Error)
						if tc.credit {
							assert.Equal(t, common.TopUpStatusSuccess, topup.Status)
						} else {
							assert.NotEqual(t, common.TopUpStatusSuccess, topup.Status)
							if tc.status != common.TopUpStatusPending {
								assert.Equal(t, tc.status, topup.Status)
							}
						}
						var receipt ChainUSDTReceipt
						require.NoError(t, db.Where("top_up_id = ?", topup.Id).Take(&receipt).Error)
						if tc.credit {
							assert.Equal(t, "credited", receipt.Disposition)
						} else {
							assert.Equal(t, "closed_order", receipt.Disposition)
						}
					})
				}
				require.NoError(t, db.Take(&fiat, fiat.Id).Error)
				assert.Equal(t, common.TopUpStatusExpired, fiat.Status)
				require.NoError(t, db.Take(&finalityUser, finalityUser.Id).Error)
				assert.Equal(t, 750, finalityUser.Quota)
			})
		})
	}
}
