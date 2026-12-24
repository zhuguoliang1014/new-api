package model

import (
	"os"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestRedemptionLimitsDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(":memory:")
			case "mysql":
				if os.Getenv("TEST_MYSQL_DSN") == "" {
					t.Skip("TEST_MYSQL_DSN not configured")
				}
				driver = mysql.Open(os.Getenv("TEST_MYSQL_DSN"))
			case "postgres":
				if os.Getenv("TEST_POSTGRES_DSN") == "" {
					t.Skip("TEST_POSTGRES_DSN not configured")
				}
				driver = postgres.Open(os.Getenv("TEST_POSTGRES_DSN"))
			}
			db, err := gorm.Open(driver, &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: "redeem_test_"}})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			if dialect == "sqlite" {
				sqlDB.SetMaxOpenConns(1)
			}
			previousDB, previousType := DB, common.MainDatabaseType()
			DB = db
			common.SetMainDatabaseType(common.DatabaseType(dialect))
			initCol()
			t.Cleanup(func() {
				DB = previousDB
				common.SetMainDatabaseType(previousType)
				initCol()
				assert.NoError(t, sqlDB.Close())
			})
			for _, table := range []any{&User{}, &Redemption{}} {
				require.False(t, db.Migrator().HasTable(table))
				require.NoError(t, db.AutoMigrate(table))
				t.Cleanup(func() { assert.NoError(t, db.Migrator().DropTable(table)) })
			}
			users := []User{{Username: "alice", AffCode: "first"}, {Username: "bob", AffCode: "second"}}
			require.NoError(t, db.Create(&users).Error)
			codes := []Redemption{{BatchID: "promo"}, {BatchID: "promo"}, {BatchID: "separate"}, {}}
			for i := range codes {
				codes[i].Key = common.GetUUID()
				codes[i].Name = "gift"
				codes[i].Quota = 50
				require.NoError(t, codes[i].Insert())
			}
			uid := users[0].Id
			require.Error(t, new(Redemption).claim("invalid", uid))
			var wg sync.WaitGroup
			var results [2]error
			start := make(chan struct{})
			for i := range results {
				wg.Go(func() { <-start; results[i] = new(Redemption).claim(codes[i].Key, uid) })
			}
			close(start)
			wg.Wait()
			winner := 0
			if results[0] != nil {
				winner = 1
			}
			require.NoError(t, results[winner])
			require.ErrorIs(t, results[1-winner], ErrRedemptionBatchClaimed)
			var user User
			require.NoError(t, db.First(&user, uid).Error)
			assert.Equal(t, 50, user.Quota)
			require.NoError(t, codes[winner].Delete())

			require.NoError(t, db.Unscoped().Model(&codes[winner]).Update("redeemed_time", common.GetTimestamp()-60).Error)
			remaining := codes[1-winner].Key
			require.ErrorIs(t, new(Redemption).claim(remaining, uid), ErrRedemptionBatchClaimed)
			require.NoError(t, new(Redemption).claim(remaining, users[1].Id))
			require.NoError(t, new(Redemption).claim(codes[2].Key, uid))
			require.NoError(t, new(Redemption).claim(codes[3].Key, uid))
			require.NoError(t, db.First(&user, uid).Error)
			assert.Equal(t, 150, user.Quota)
		})
	}
}
