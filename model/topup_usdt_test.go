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
			// Exercise both creation and upgrading a populated pre-BEpusdt order table.
			require.NoError(t, db.AutoMigrate(tables...))
			require.NoError(t, db.Migrator().DropColumn(&ChainUSDTOrder{}, "bepusdt_trade_id"))
			legacyAddress := "0x" + strings.Repeat("c", 40)
			require.NoError(t, db.Model(&ChainUSDTOrder{}).Omit("bepusdt_trade_id").Create(map[string]any{
				"top_up_id": 8000, "address": legacyAddress, "wallet_branch_id": "fixture", "pay_cents": 250,
				"quota": 1625000, "next_block": 80, "next_check": 0,
			}).Error)
			for range 2 {
				require.NoError(t, db.AutoMigrate(tables...))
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
			require.NoError(t, db.Order("id").Find(&receipts).Error)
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
		})
	}
}
