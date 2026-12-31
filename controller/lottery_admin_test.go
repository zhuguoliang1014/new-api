package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestAdminGrantLotteryDraws(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)

	oldDB, oldLogDB, oldRedis := model.DB, model.LOG_DB, common.RedisEnabled
	model.DB = db
	model.LOG_DB = db
	common.RedisEnabled = false
	t.Cleanup(func() {
		model.DB = oldDB
		model.LOG_DB = oldLogDB
		common.RedisEnabled = oldRedis
	})

	require.NoError(t, db.AutoMigrate(&model.User{}, &model.LotteryBonusBucket{}, &model.AuditLog{}))

	target := model.User{
		Username: "lottery_target",
		AffCode:  "lt_tgt",
		Status:   common.UserStatusEnabled,
	}
	require.NoError(t, db.Create(&target).Error)

	router := gin.New()
	router.POST("/api/lottery/admin/grants/user", func(c *gin.Context) {
		c.Set("id", 1)
		c.Set("role", common.RoleAdminUser)
		AdminGrantLotteryDraws(c)
	})

	t.Run("grants by username", func(t *testing.T) {
		body, err := common.Marshal(map[string]any{
			"username":    "lottery_target",
			"count":       3,
			"expire_days": 7,
			"note":        "vip bonus",
		})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/api/lottery/admin/grants/user", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		var resp struct {
			Success bool                     `json:"success"`
			Data    model.LotteryBonusBucket `json:"data"`
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
		assert.True(t, resp.Success)
		assert.Equal(t, target.Id, resp.Data.UserID)
		assert.Equal(t, 3, resp.Data.Granted)
		assert.Equal(t, 3, resp.Data.Remaining)

		var stored model.LotteryBonusBucket
		require.NoError(t, db.Where("user_id = ?", target.Id).First(&stored).Error)
		assert.Equal(t, "vip bonus", stored.Note)
	})

	t.Run("unknown username returns User not found", func(t *testing.T) {
		body, err := common.Marshal(map[string]any{
			"username":    "does_not_exist",
			"count":       1,
			"expire_days": 7,
		})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/api/lottery/admin/grants/user", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		var resp struct {
			Success bool   `json:"success"`
			Message string `json:"message"`
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
		assert.False(t, resp.Success)
		assert.Equal(t, "User not found", resp.Message)
	})

	t.Run("batch rejects negative expires_at", func(t *testing.T) {
		batchRouter := gin.New()
		batchRouter.POST("/api/lottery/admin/batches", func(c *gin.Context) {
			c.Set("id", 1)
			c.Set("role", common.RoleAdminUser)
			AdminCreateLotteryBatch(c)
		})
		body, err := common.Marshal(map[string]any{
			"title":      "Bad Expiry",
			"draw_count": 1,
			"expires_at": -1,
		})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/api/lottery/admin/batches", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		batchRouter.ServeHTTP(rec, req)

		var resp struct {
			Success bool   `json:"success"`
			Message string `json:"message"`
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
		assert.False(t, resp.Success)
		assert.Equal(t, "Invalid batch eligibility criteria", resp.Message)
	})
}
