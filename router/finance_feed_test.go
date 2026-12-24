package router

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestFinanceReadOnlyAccessToken(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	prev, prevLog := model.DB, model.LOG_DB
	prevMain, prevLogType := common.MainDatabaseType(), common.LogDatabaseType()
	master, redis := common.IsMasterNode, common.RedisEnabled
	t.Cleanup(func() {
		model.DB, model.LOG_DB = prev, prevLog
		common.SetDatabaseTypes(prevMain, prevLogType)
		common.IsMasterNode, common.RedisEnabled = master, redis
		_ = conn.Close()
	})
	common.IsMasterNode, common.RedisEnabled = true, false
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	t.Setenv("LOG_SQL_DSN", "")
	require.NoError(t, model.InitLogDB())
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.AuthzRole{}, &model.CasbinRule{}, &model.UserAccessToken{}, &model.Option{}, &model.AuditLog{}, &model.Log{}, &model.TopUp{}, &model.SubscriptionOrder{}))
	require.NoError(t, authz.Init(db))
	r := gin.New()
	setFinanceRouter(r.Group("/api"))
	tokenFor := func(name string, role int, scope string) string {
		u := model.User{Username: name, Email: name + "@example.invalid", Role: role, Status: common.UserStatusEnabled, AuthVersion: 1, AffCode: name}
		require.NoError(t, db.Create(&u).Error)
		suffix, err := common.GenerateRandomCharsKey(43)
		require.NoError(t, err)
		raw := model.AccessTokenPrefix + suffix
		tok := &model.UserAccessToken{Name: "fixture", TokenHash: model.AccessTokenFingerprint(raw), TokenHint: model.AccessTokenHint(raw), ExpiresAt: time.Now().Unix() + 600}
		require.NoError(t, tok.SetScopes([]string{scope}))
		require.NoError(t, model.CreateUserAccessToken(u.Id, tok, service.AccessTokenMaxPerUser))
		return raw
	}
	approved := tokenFor("read", common.RoleRootUser, "finance:read")
	wrong := tokenFor("profile", common.RoleRootUser, "profile:read")
	admin := tokenFor("admin", common.RoleAdminUser, "finance:read")
	for _, endpoint := range []string{"usage", "payments"} {
		for _, check := range []struct {
			token  string
			status int
		}{{"", 401}, {wrong, 403}, {admin, 403}, {approved, 200}} {
			req := httptest.NewRequest(http.MethodGet, "/api/finance/"+endpoint+"?from=2026-11-01&to=2026-11-01", nil)
			if check.token != "" {
				req.Header.Set("Authorization", "Bearer "+check.token)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, check.status, w.Code)
			if w.Code == 200 {
				var doc struct {
					Success bool `json:"success"`
				}
				require.NoError(t, common.Unmarshal(w.Body.Bytes(), &doc))
				require.True(t, doc.Success)
			}
		}
	}
	for _, endpoint := range []string{"sync", "entries", "external/sub2api"} {
		req := httptest.NewRequest(http.MethodPost, "/api/finance/"+endpoint, nil)
		req.Header.Set("Authorization", "Bearer "+approved)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, 404, w.Code)
	}
}

func TestFinanceFeedScopedServiceCredential(t *testing.T) {
	router := gin.New()
	path := filepath.Join(t.TempDir(), "digest")
	setFinanceFeed(router.Group("/api"), path)
	token := "finance_" + strings.Repeat("c", 64)
	check := func(method, route string, status int, values ...string) {
		t.Helper()
		req := httptest.NewRequest(method, "/api/finance/feed/"+route+"?from=invalid", nil)
		for _, v := range values {
			req.Header.Add("Authorization", "Bearer "+v)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code)
	}
	check("GET", "usage", 401, token)
	hash := sha256.Sum256([]byte(token))
	require.NoError(t, os.WriteFile(path, []byte(hex.EncodeToString(hash[:])+"\n"), 0600))
	for _, route := range []string{"usage", "payments", "report", "entries"} {
		check("GET", route, 401)
		check("GET", route, 401, "finance_"+strings.Repeat("d", 64))
		check("GET", route, 401, token, token)
		check("GET", route, 400, token) // Handler rejects invalid dates after successful authentication.
		check("POST", route, 404, token)
	}
	check("GET", "export", 404, token)
	for _, invalid := range []string{"short", model.AccessTokenPrefix + token, token + " space", strings.Repeat("a", 257)} {
		hash := sha256.Sum256([]byte(invalid))
		require.NoError(t, os.WriteFile(path, []byte(hex.EncodeToString(hash[:])), 0600))
		check("GET", "usage", 401, invalid)
	}
	rotated := strings.Repeat("f", 64)
	hash = sha256.Sum256([]byte(rotated))
	require.NoError(t, os.WriteFile(path, []byte(hex.EncodeToString(hash[:])), 0600))
	check("GET", "usage", 401, token)
	check("GET", "usage", 400, rotated)
	require.NoError(t, os.Remove(path))
	check("GET", "usage", 401, rotated)
	check("GET", "usage", 401, token)
}
