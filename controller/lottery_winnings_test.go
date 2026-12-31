package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestLotteryWinnings(t *testing.T) {
	oldMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(oldMode) })
	for _, driver := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			var dialect gorm.Dialector
			switch driver {
			case "sqlite":
				dialect = sqlite.Open(":memory:")
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN is not configured")
				}
				dialect = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN is not configured")
				}
				dialect = postgres.Open(dsn)
			}
			db, err := gorm.Open(dialect, &gorm.Config{
				NamingStrategy: schema.NamingStrategy{TablePrefix: fmt.Sprintf("lw_%x_", time.Now().UnixNano())},
			})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			old := model.DB
			model.DB = db
			t.Cleanup(func() {
				model.DB = old
				require.NoError(t, sqlDB.Close())
			})
			var version string
			versionQuery := "SELECT version()"
			if driver == "sqlite" {
				versionQuery = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
			t.Log(driver, version)
			require.NoError(t, db.Migrator().CreateTable(&model.LotteryDrawRecord{}))
			t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(&model.LotteryDrawRecord{})) })
			var records []model.LotteryDrawRecord
			for n := 1; n <= 82; n++ {
				userID := 7
				if n == 82 {
					userID = 9
				}
				records = append(records, model.LotteryDrawRecord{
					UserID:         userID,
					Won:            n <= 21 || n == 82,
					PrizeName:      fmt.Sprintf("p%d", n),
					IdempotencyKey: fmt.Sprintf("draw%d", n),
					CreatedAt:      1800000000 + int64(n),
				})
			}
			require.NoError(t, db.Create(&records).Error)
			type response struct {
				Success bool `json:"success"`
				Data    struct {
					Items []map[string]any `json:"items"`
					Next  string           `json:"next_before_id"`
				} `json:"data"`
			}
			read := func(user int, query string) response {
				t.Helper()
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest(http.MethodGet, "/api/lottery/winnings"+query, nil)
				c.Set("id", user)
				GetLotteryWinnings(c)
				var result response
				require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
				return result
			}
			first := read(7, "?user_id=9")
			require.True(t, first.Success)
			require.Len(t, first.Data.Items, 20)
			require.Equal(t, map[string]any{"id": "21", "prize_name": "p21", "created_at": float64(1800000021)}, first.Data.Items[0])
			require.Equal(t, "2", first.Data.Next)
			require.NoError(t, db.Create(&model.LotteryDrawRecord{UserID: 7, Won: true, PrizeName: "new", IdempotencyKey: "new"}).Error)
			next := read(7, "?before_id="+first.Data.Next)
			require.Len(t, next.Data.Items, 1)
			require.Equal(t, "p1", next.Data.Items[0]["prize_name"])
			require.Equal(t, "0", next.Data.Next)
			empty := read(8, "")
			require.True(t, empty.Success)
			require.NotNil(t, empty.Data.Items)
			require.Empty(t, empty.Data.Items)
			require.False(t, read(0, "").Success)
			require.False(t, read(7, "?before_id=-3").Success)
			require.False(t, read(7, "?before_id=bad").Success)
		})
	}
}
