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
			tables := []any{&User{}, &TopUp{}, &ChainUSDTOrder{}, &ChainUSDTReceipt{}, &WalletCreditEmail{}, &Log{}, &SubscriptionOrder{}, &SubscriptionPlan{}, &UserSubscription{}, &ChainMerchantStream{}, &ChainPaymentSlot{}}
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
			// Upgrade the previous merchant schema with an unsettled order. Neither
			// repeated startup nor the new promotion may change its original credit.
			require.NoError(t, db.Migrator().DropColumn(&ChainUSDTOrder{}, "bonus_cents"))
			require.NoError(t, db.Migrator().DropColumn(&ChainUSDTOrder{}, "fiat_cents"))
			old := ChainUSDTOrder{TopUpID: 7999, MerchantStreamID: 100, Network: "bep20", Asset: "USDT", Address: "0x" + strings.Repeat("e", 40), PayAmount: "25.01", Quota: 12500000}
			require.NoError(t, db.Omit("BonusCents", "FiatCents").Create(&old).Error)
			for range 2 {
				require.NoError(t, db.AutoMigrate(tables...))
				require.NoError(t, MigrateChainUSDTNetwork(db))
			}
			var upgraded ChainUSDTOrder
			require.NoError(t, db.Where("top_up_id = ?", old.TopUpID).Take(&upgraded).Error)
			assert.Equal(t, old, upgraded)
			require.NoError(t, db.Delete(&old).Error)
			require.NoError(t, db.Exec("CREATE UNIQUE INDEX idx_chain_usdt_orders_address ON chain_usdt_orders (address)").Error)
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
			require.False(t, db.Migrator().HasIndex(&ChainUSDTOrder{}, "idx_chain_usdt_orders_address"))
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
			require.ErrorIs(t, QueueChainUSDTBEpusdtScan(ctx, nil, event), gorm.ErrRecordNotFound)
			event.Address = order.Address
			for range 2 {
				require.NoError(t, QueueChainUSDTBEpusdtScan(ctx, nil, event))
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
			require.NoError(t, QueueChainUSDTBEpusdtScan(ctx, nil, event))
			require.NoError(t, db.Take(after, topUp.Id).Error)
			require.Zero(t, after.NextCheck)
			other, otherChain, err := CreateChainUSDTOrder(ctx, user.Id, 250, 325, 1625000, 101, pub.String(), true)
			require.NoError(t, err)
			require.NotEqual(t, order.Address, otherChain.Address)
			require.NoError(t, db.Model(other).Update("create_time", common.GetTimestamp()-SubscriptionPendingOrderTTLSeconds-1).Error)
			late := chainpay.Transfer{Hash: fmt.Sprintf("0x%064x", 123), Block: 101, Amount: decimal.New(250, -2)}
			const lateGatewayID = "GatewayTrade000003"
			require.NoError(t, RegisterChainUSDTBEpusdtOrder(ctx, other.Id, lateGatewayID))
			require.NoError(t, QueueChainUSDTBEpusdtScan(ctx, nil, chainpay.BEpusdtNotification{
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

			t.Run("shared merchant address matches concurrent payments without changing quota", func(t *testing.T) {
				const address = "0x70997970c51812dc3a010c7d01b50e0d17dc79c8"
				users := []User{{Username: "merchant-one", AffCode: "merch1", Status: common.UserStatusEnabled, Quota: 100}, {Username: "merchant-two", AffCode: "merch2", Status: common.UserStatusEnabled, Quota: 200}}
				for i := range users {
					require.NoError(t, db.Create(&users[i]).Error)
				}
				type result struct {
					top   *TopUp
					order *ChainUSDTOrder
					err   error
				}
				results := make(chan result, 2)
				for _, u := range users {
					go func() {
						top, order, err := CreateChainMerchantOrder(ctx, u.Id, decimal.NewFromInt(25), 2500, 12500000, 1000, address, "bep20", "USDT", nil)
						results <- result{top, order, err}
					}()
				}
				created := []result{<-results, <-results}
				for _, r := range created {
					require.NoError(t, r.err)
					require.Equal(t, address, r.order.Address)
					require.Equal(t, "25", r.order.BasePayAmount)
					require.Equal(t, 12500000, r.order.Quota)
				}
				// The scheduled reconciler must read only legacy orders here; shared
				// merchant addresses are scanned once through their stream cursor.
				dueLegacy, err := DueChainUSDTOrders(ctx, common.GetTimestamp(), 100)
				require.NoError(t, err)
				require.NotEmpty(t, dueLegacy)
				for _, legacy := range dueLegacy {
					require.Zero(t, legacy.MerchantStreamID)
				}
				dueStreams, err := DueChainMerchantStreams(ctx, common.GetTimestamp(), 100)
				require.NoError(t, err)
				require.Len(t, dueStreams, 1)
				require.Equal(t, created[0].order.MerchantStreamID, created[1].order.MerchantStreamID)
				amounts := map[string]bool{created[0].order.PayAmount: true, created[1].order.PayAmount: true}
				require.True(t, amounts["25"])
				require.True(t, amounts["25.01"])
				retry, retryOrder, err := CreateChainMerchantOrder(ctx, created[0].top.UserId, decimal.NewFromInt(50), 5000, 25000000, 9000, address, "bep20", "USDT", nil)
				require.NoError(t, err)
				require.Equal(t, created[0].top.Id, retry.Id)
				ownerOrder, _, ownerErr := PendingChainMerchantOrder(ctx, created[0].top.UserId, 0, "0x70997970C51812DC3a010C7d01B50e0D17dc79C8", "bep20", "USDT")
				require.NoError(t, ownerErr)
				require.Equal(t, retry.Id, ownerOrder.Id)
				require.Equal(t, created[0].order.PayAmount, retryOrder.PayAmount)
				_, _, err = CreateChainMerchantOrder(ctx, users[0].Id, decimal.NewFromInt(25), 2500, 12500000, 1000, address, "polygon", "USDT", nil)
				require.ErrorIs(t, err, ErrChainPaymentPending)
				_, _, err = CreateChainMerchantOrder(ctx, users[0].Id, decimal.NewFromInt(25), 2500, 12500000, 1000, address, "bep20", "USDC", nil)
				require.ErrorIs(t, err, ErrChainPaymentPending)
				var stream ChainMerchantStream
				require.NoError(t, db.Take(&stream, created[0].order.MerchantStreamID).Error)
				transfers := []chainpay.Transfer{}
				for i, r := range created {
					transfers = append(transfers, chainpay.Transfer{Hash: fmt.Sprintf("0x%064x", 70001+i), Index: int64(i), Block: 1000, Timestamp: r.top.CreateTime, Amount: r.order.PaymentAmount()})
				}
				scans := make(chan error, 2)
				for range 2 {
					go func() { scans <- ApplyChainMerchantScan(ctx, stream, 1000, 1000, transfers) }()
				}
				for range 2 {
					require.NoError(t, <-scans)
				}
				for _, u := range users {
					var after User
					require.NoError(t, db.Take(&after, u.Id).Error)
					require.Equal(t, u.Quota+12500000, after.Quota)
				}
				var receipts []ChainUSDTReceipt
				require.NoError(t, db.Where("merchant_stream_id = ?", stream.ID).Find(&receipts).Error)
				require.Len(t, receipts, 2)
				for _, r := range receipts {
					require.Equal(t, "credited", r.Disposition)
					require.Positive(t, r.UserID)
				}
				// Re-quoting the same amount after completion cannot reuse a slot
				// during the late-payment protection window.
				_, nextOrder, err := CreateChainMerchantOrder(ctx, users[0].Id, decimal.NewFromInt(25), 2500, 12500000, 2000, address, "bep20", "USDT", nil)
				require.NoError(t, err)
				require.Equal(t, "25.02", nextOrder.PayAmount)
				require.NoError(t, db.Take(&stream, stream.ID).Error)
				require.EqualValues(t, 1001, stream.NextBlock)
				require.NoError(t, db.Model(&stream).Update("next_block", 1000).Error)
				stream.NextBlock = 1000
				require.NoError(t, ApplyChainMerchantScan(ctx, stream, 1000, 1000, transfers))
				for _, u := range users {
					var after User
					require.NoError(t, db.Take(&after, u.Id).Error)
					require.Equal(t, u.Quota+12500000, after.Quota)
				}
				require.NoError(t, db.Take(&stream, stream.ID).Error)
				wrong := chainpay.Transfer{Hash: fmt.Sprintf("0x%064x", 70020), Index: 0, Block: 1001, Timestamp: common.GetTimestamp(), Amount: decimal.NewFromInt(99)}
				require.NoError(t, ApplyChainMerchantScan(ctx, stream, 1001, 1001, []chainpay.Transfer{wrong}))
				var unmatched ChainUSDTReceipt
				require.NoError(t, db.Where("tx_hash = ?", wrong.Hash).Take(&unmatched).Error)
				require.Equal(t, "unmatched", unmatched.Disposition)
				require.Zero(t, unmatched.TopUpID)
				// A cancelled order's amount is protected and cannot create credit.
				var pending TopUp
				require.NoError(t, db.Take(&pending, nextOrder.TopUpID).Error)
				require.NoError(t, db.Model(&pending).Update("status", common.TopUpStatusCanceled).Error)
				require.NoError(t, db.Take(&stream, stream.ID).Error)
				late := chainpay.Transfer{Hash: fmt.Sprintf("0x%064x", 70021), Index: 0, Block: 1002, Timestamp: pending.CreateTime, Amount: nextOrder.PaymentAmount()}
				require.NoError(t, ApplyChainMerchantScan(ctx, stream, 1002, 1002, []chainpay.Transfer{late}))
				var rejected ChainUSDTReceipt
				require.NoError(t, db.Where("tx_hash = ?", late.Hash).Take(&rejected).Error)
				require.Equal(t, "closed_order", rejected.Disposition)
				// The upper limit must not be exceeded by conflict increments.
				capUser := User{Username: "merchant-cap", AffCode: "merchcap", Status: common.UserStatusEnabled}
				require.NoError(t, db.Create(&capUser).Error)
				_, _, err = CreateChainMerchantOrder(ctx, capUser.Id, decimal.NewFromInt(1000), 0, 100, 5000, "0x3c44cdddb6a900fa2b585dd299e03d12fa4293bc", "bep20", "USDC", nil)
				require.NoError(t, err)
				_, _, err = CreateChainMerchantOrder(ctx, users[1].Id, decimal.NewFromInt(1000), 0, 100, 5000, "0x3c44cdddb6a900fa2b585dd299e03d12fa4293bc", "bep20", "USDC", nil)
				require.ErrorIs(t, err, ErrChainPaymentSlotsFull)

				// Subscription and recharge compete for the same amount slot,
				// but subscription settlement grants only snapshotted rights.
				plan := SubscriptionPlan{Title: "Merchant subscription", PriceAmount: 10, PriceCNY: 66, Enabled: true, DurationUnit: SubscriptionDurationDay, DurationValue: 30, TotalAmount: 5000000, QuotaResetPeriod: SubscriptionResetNever, MaxPurchasePerUser: 2}
				require.NoError(t, db.Create(&plan).Error)
				subTop, subChain, err := CreateChainMerchantOrder(ctx, users[1].Id, decimal.NewFromInt(25), 0, 0, 1003, address, "bep20", "USDT", &plan)
				require.NoError(t, err)
				require.Equal(t, "25.03", subChain.PayAmount)
				// Catalog edits after purchase cannot change granted rights.
				require.NoError(t, db.Model(&plan).Update("title", "Edited later").Error)
				require.NoError(t, db.Take(&stream, stream.ID).Error)
				pay := chainpay.Transfer{Hash: fmt.Sprintf("0x%064x", 70010), Index: 0, Block: 1003, Timestamp: subTop.CreateTime, Amount: subChain.PaymentAmount()}
				require.NoError(t, ApplyChainMerchantScan(ctx, stream, 1003, 1003, []chainpay.Transfer{pay}))
				require.NoError(t, ApplyChainMerchantScan(ctx, stream, 1003, 1003, []chainpay.Transfer{pay}))
				var sub SubscriptionOrder
				require.NoError(t, db.Where("trade_no = ?", subTop.TradeNo).Take(&sub).Error)
				require.Equal(t, common.TopUpStatusSuccess, sub.Status)
				var granted []UserSubscription
				require.NoError(t, db.Where("user_id = ? AND plan_id = ?", users[1].Id, plan.Id).Find(&granted).Error)
				require.Len(t, granted, 1)
				require.EqualValues(t, 5000000, granted[0].AmountTotal)
				var after User
				require.NoError(t, db.Take(&after, users[1].Id).Error)
				require.Equal(t, users[1].Quota+12500000, after.Quota, "subscription must not add wallet quota")
			})

			t.Run("crypto order abuse limits span networks tokens and plans", func(t *testing.T) {
				const address = "0x3c44cdddb6a900fa2b585dd299e03d12fa4293bc"
				buyer := User{Username: "merchant-abuse", AffCode: "abuse", Status: common.UserStatusEnabled}
				require.NoError(t, db.Create(&buyer).Error)
				plan := SubscriptionPlan{Title: "Abuse guard", PriceAmount: 5, PriceCNY: 33, Enabled: true, DurationUnit: SubscriptionDurationDay, DurationValue: 30, QuotaResetPeriod: SubscriptionResetNever}
				require.NoError(t, db.Create(&plan).Error)
				type result struct {
					top   *TopUp
					order *ChainUSDTOrder
					err   error
				}
				results := make(chan result, 2)
				for _, network := range []string{"bep20", "erc20"} {
					go func() {
						var subscription *SubscriptionPlan
						if network == "erc20" {
							subscription = &plan
						}
						top, order, err := CreateChainMerchantOrder(ctx, buyer.Id, decimal.NewFromInt(70), 0, 100, 6000, address, network, "USDT", subscription)
						results <- result{top, order, err}
					}()
				}
				var winner result
				var rejected int
				for range 2 {
					r := <-results
					if r.err != nil {
						require.ErrorIs(t, r.err, ErrChainPaymentPending)
						rejected++
					} else {
						winner = r
					}
				}
				require.Equal(t, 1, rejected, "parallel cross-network requests may create only one order")
				require.NotNil(t, winner.top)
				var requestedPlan *SubscriptionPlan
				if winner.order.PlanID > 0 {
					requestedPlan = &plan
				}
				retry, _, err := CreateChainMerchantOrder(ctx, buyer.Id, decimal.NewFromInt(90), 0, 100, 6000, address, winner.order.Network, "USDT", requestedPlan)
				require.NoError(t, err)
				require.Equal(t, winner.top.Id, retry.Id)
				var count int64
				require.NoError(t, db.Model(&TopUp{}).Where("user_id = ?", buyer.Id).Count(&count).Error)
				require.EqualValues(t, 1, count)
				require.NoError(t, db.Model(&SubscriptionOrder{}).Where("user_id = ?", buyer.Id).Count(&count).Error)
				expectedSubscriptions := int64(0)
				if requestedPlan != nil {
					expectedSubscriptions = 1
				}
				require.Equal(t, expectedSubscriptions, count, "rejected checkouts must not leave stock reservations")
				// At exactly 30 minutes, stale pending status cannot block the user.
				require.NoError(t, db.Model(winner.top).Update("create_time", common.GetTimestamp()-SubscriptionPendingOrderTTLSeconds).Error)
				second, secondOrder, err := CreateChainMerchantOrder(ctx, buyer.Id, decimal.NewFromInt(70), 0, 100, 6000, address, winner.order.Network, "USDT", nil)
				require.NoError(t, err)
				require.Equal(t, "70.01", secondOrder.PayAmount, "expiry must not immediately reuse the old amount")
				require.NoError(t, db.Model(second).Update("status", common.TopUpStatusCanceled).Error)
				for i := 2; i < 5; i++ {
					top, _, err := CreateChainMerchantOrder(ctx, buyer.Id, decimal.NewFromInt(70), 0, 100, 6000, address, "polygon", "USDC", nil)
					require.NoError(t, err)
					require.NoError(t, db.Model(top).Update("status", common.TopUpStatusExpired).Error)
				}
				_, _, err = CreateChainMerchantOrder(ctx, buyer.Id, decimal.NewFromInt(70), 0, 0, 6000, address, "polygon", "USDT", &plan)
				require.ErrorIs(t, err, ErrChainPaymentUnpaidLimit, "switching purpose/token/network cannot reset the 24-hour budget")
				// A confirmed payment no longer consumes the unpaid budget.
				require.NoError(t, db.Model(second).Update("status", common.TopUpStatusSuccess).Error)
				top, _, err := CreateChainMerchantOrder(ctx, buyer.Id, decimal.NewFromInt(70), 0, 100, 6000, address, "polygon", "USDC", nil)
				require.NoError(t, err)
				require.NoError(t, db.Model(top).Update("status", common.TopUpStatusCanceled).Error)
				// The budget is rolling and remains effective across cancellations.
				require.NoError(t, db.Model(winner.top).Update("create_time", common.GetTimestamp()-24*3600).Error)
				_, _, err = CreateChainMerchantOrder(ctx, buyer.Id, decimal.NewFromInt(70), 0, 100, 6000, address, "bep20", "USDC", nil)
				require.NoError(t, err)
			})

			t.Run("matching increments are capped despite multiple accounts", func(t *testing.T) {
				const address = "0x90f79bf6eb2c4f870365e785982e1f101e93b906"
				for i := 0; i < 12; i++ {
					buyer := User{Username: fmt.Sprintf("slot-cap-%d", i), AffCode: fmt.Sprintf("slot%d", i), Status: common.UserStatusEnabled}
					require.NoError(t, db.Create(&buyer).Error)
					top, order, err := CreateChainMerchantOrder(ctx, buyer.Id, decimal.RequireFromString("0.001"), 0, 100, 7000, address, "bep20", "USDT", nil)
					if i == 11 {
						require.ErrorIs(t, err, ErrChainPaymentSlotsFull)
						var count int64
						require.NoError(t, db.Model(&TopUp{}).Where("user_id = ?", buyer.Id).Count(&count).Error)
						require.Zero(t, count)
						continue
					}
					require.NoError(t, err)
					require.Equal(t, decimal.New(int64(1+10*i), -3).String(), order.PayAmount)
					require.Equal(t, 100, order.Quota)
					require.NoError(t, db.Model(top).Update("status", common.TopUpStatusExpired).Error)
				}
			})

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
					require.ErrorIs(t, QueueChainUSDTBEpusdtScan(ctx, nil, wrongNetwork), gorm.ErrRecordNotFound)
					legacyNotification := notification
					legacyNotification.TradeType = ""
					require.NoError(t, QueueChainUSDTBEpusdtScan(ctx, nil, legacyNotification))
					if network == "trc20" {
						wrongCase := notification
						wrongCase.Address = strings.ToLower(order.Address)
						require.ErrorIs(t, QueueChainUSDTBEpusdtScan(ctx, nil, wrongCase), gorm.ErrRecordNotFound)
					} else {
						mixedCase := notification
						mixedCase.Address = "0x" + strings.ToUpper(order.Address[2:])
						require.NoError(t, QueueChainUSDTBEpusdtScan(ctx, nil, mixedCase))
					}
					require.NoError(t, QueueChainUSDTBEpusdtScan(ctx, nil, notification))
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
					require.ErrorIs(t, QueueChainUSDTBEpusdtScan(ctx, nil, wrongAsset), gorm.ErrRecordNotFound)
					require.NoError(t, QueueChainUSDTBEpusdtScan(ctx, nil, notification))
					notification.TradeType = ""
					require.NoError(t, QueueChainUSDTBEpusdtScan(ctx, nil, notification))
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

			t.Run("gateway recharge locks credit and claims a network transaction once", func(t *testing.T) {
				buyer := User{Username: "usdt-gateway", AffCode: "gate1", Status: common.UserStatusEnabled, Quota: 100}
				require.NoError(t, db.Create(&buyer).Error)
				checkout := chainpay.USDTCheckout{Network: "arbitrum", Address: "0x70997970c51812dc3a010c7d01b50e0d17dc79c8", CNY: decimal.NewFromInt(25)}
				credit := ChainRechargeCredit{TotalCents: 2538, BonusCents: 38, Quota: 12690000}
				base := decimal.New(3205128, -6)
				type reserved struct {
					top     *TopUp
					order   *ChainUSDTOrder
					created bool
					err     error
				}
				reservations := make(chan reserved, 2)
				for range 2 {
					go func() {
						top, order, created, err := ReserveUSDTRecharge(ctx, buyer.Id, checkout, base, credit)
						reservations <- reserved{top, order, created, err}
					}()
				}
				first, second := <-reservations, <-reservations
				require.NoError(t, first.err)
				require.NoError(t, second.err)
				require.NotEqual(t, first.created, second.created)
				require.Equal(t, first.top.TradeNo, second.top.TradeNo)
				top, order := first.top, first.order
				assert.Equal(t, ChainUSDTBEpusdtPending, order.BEpusdtTradeID)
				assert.Zero(t, top.Money)
				checkout.OrderID, checkout.TradeID, checkout.Amount = top.TradeNo, "GatewayTrade000001", decimal.New(3215128, -6)
				require.NoError(t, BindUSDTRecharge(ctx, top, order, checkout))
				require.Error(t, BindUSDTRecharge(ctx, top, order, checkout))
				require.NoError(t, CloseUSDTRecharge(ctx, *second.order, common.TopUpStatusFailed), "a stale registration failure cannot close a bound checkout")
				_, retry, created, err := ReserveUSDTRecharge(ctx, buyer.Id, checkout, decimal.NewFromInt(4), credit)
				require.NoError(t, err)
				require.False(t, created)
				require.Equal(t, *order, *retry)
				require.EqualValues(t, 2538, top.Amount)
				require.Equal(t, 3.215128, top.Money)
				transfer := chainpay.Transfer{Hash: "0x" + strings.Repeat("8", 64), Block: 3700, Index: 40, Timestamp: top.CreateTime, Amount: checkout.Amount}
				mismatch := *order
				mismatch.BEpusdtTradeID = "GatewayTrade000002"
				require.ErrorIs(t, ApplyChainUSDTScan(ctx, mismatch, 3700, 3700, []chainpay.Transfer{transfer}), ErrPaymentMethodMismatch)
				scans := make(chan error, 2)
				for range 2 {
					go func() { scans <- ApplyChainUSDTScan(ctx, *order, 3700, 3700, []chainpay.Transfer{transfer}) }()
				}
				for range 2 {
					require.NoError(t, <-scans)
				}
				require.NoError(t, CloseUSDTRecharge(ctx, *order, common.TopUpStatusExpired))
				require.NoError(t, db.Take(top, top.Id).Error)
				require.Equal(t, common.TopUpStatusSuccess, top.Status)
				require.NoError(t, db.Take(order, top.Id).Error)
				require.Zero(t, order.NextCheck)
				require.Equal(t, transfer.Hash, order.PaidTx)
				require.EqualValues(t, 38, order.BonusCents)
				var count int64
				require.NoError(t, db.Model(&ChainUSDTReceipt{}).Where("gateway_claim = ?", "arbitrum:"+transfer.Hash).Count(&count).Error)
				require.EqualValues(t, 1, count)
				// A second order cannot consume a different log in the same transaction.
				next, again, created, err := ReserveUSDTRecharge(ctx, buyer.Id, checkout, base, credit)
				require.NoError(t, err)
				require.True(t, created)
				checkout.OrderID, checkout.TradeID = next.TradeNo, "GatewayTrade000002"
				require.NoError(t, BindUSDTRecharge(ctx, next, again, checkout))
				transfer.Index++
				transfer.Timestamp = next.CreateTime
				require.Error(t, ApplyChainUSDTScan(ctx, *again, 3700, 3700, []chainpay.Transfer{transfer}))
				require.NoError(t, db.Take(&buyer, buyer.Id).Error)
				require.Equal(t, 100+credit.Quota, buyer.Quota)
				// The original deadline is exclusive, irrespective of polling time.
				transfer.Hash = "0x" + strings.Repeat("9", 64)
				transfer.Timestamp = next.CreateTime + SubscriptionPendingOrderTTLSeconds
				require.NoError(t, ApplyChainUSDTScan(ctx, *again, 3700, 3700, []chainpay.Transfer{transfer}))
				require.NoError(t, db.Take(next, next.Id).Error)
				require.Equal(t, common.TopUpStatusExpired, next.Status)
				require.NoError(t, db.Take(&buyer, buyer.Id).Error)
				require.Equal(t, 100+credit.Quota, buyer.Quota)
				for i, network := range chainpay.USDTNetworks() {
					checkout.Network = network
					_, _, created, err := ReserveUSDTRecharge(ctx, buyer.Id, checkout, base, credit)
					if i == 3 {
						require.ErrorIs(t, err, ErrChainPaymentPending)
						require.False(t, created)
					} else {
						require.NoError(t, err)
						require.True(t, created)
					}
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
