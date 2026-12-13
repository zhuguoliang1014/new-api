package controller

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/endpoint_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestDesktopGrant(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) { testDesktopGrant(t, sqlite.Open(":memory:"), common.DatabaseTypeSQLite) })
	// Run against disposable local, socket-only integration servers when supplied.
	dir := os.Getenv("AIPROXY_DESKTOP_TEST_SOCKETS")
	if dir == "" {
		return
	}
	require.True(t, filepath.IsAbs(dir))
	for _, kind := range []common.DatabaseType{common.DatabaseTypeMySQL, common.DatabaseTypePostgreSQL} {
		t.Run(string(kind), func(t *testing.T) {
			dial := func(name string) gorm.Dialector {
				if kind == common.DatabaseTypeMySQL {
					return mysql.Open("root@unix(" + filepath.Join(dir, "my.sock") + ")/" + name + "?charset=utf8mb4&parseTime=true")
				}
				return postgres.Open("host=" + dir + " port=55342 user=desk dbname=" + name + " sslmode=disable")
			}
			admin, err := gorm.Open(dial("desktop_test"))
			require.NoError(t, err)
			conn, err := admin.DB()
			require.NoError(t, err)
			defer conn.Close()
			dbname := fmt.Sprintf("desktop_grant_%d", time.Now().UnixNano())
			require.NoError(t, admin.Exec("CREATE DATABASE "+dbname).Error)
			defer func() { require.NoError(t, admin.Exec("DROP DATABASE "+dbname).Error) }()
			testDesktopGrant(t, dial(dbname), kind)
		})
	}
}
func testDesktopGrant(t *testing.T, dialect gorm.Dialector, kind common.DatabaseType) {
	user, _ := setupAccessTokenAuditDB(t, dialect, kind)
	conn, err := model.DB.DB()
	require.NoError(t, err)
	defer conn.Close()
	var version string
	query := "SELECT version()"
	if kind == common.DatabaseTypeSQLite {
		query = "SELECT sqlite_version()"
	}
	require.NoError(t, model.DB.Raw(query).Scan(&version).Error)
	t.Log(version)
	require.NoError(t, model.DB.Model(user).Update("role", common.RoleCommonUser).Error)
	require.NoError(t, model.DB.AutoMigrate(&model.Channel{}, &model.Ability{}))
	require.NoError(t, model.DB.Create(&model.Channel{Id: 808, Type: constant.ChannelTypeCodex, Key: "test", Status: common.ChannelStatusEnabled, Name: "desktop-test", Group: "default", Models: "gpt-5.4"}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "gpt-5.4", ChannelId: 808, Enabled: true}).Error)
	available, err := model.DesktopAbilities([]string{"default", "vip"})
	require.NoError(t, err)
	require.Len(t, available, 1)
	require.Equal(t, []constant.EndpointType{constant.EndpointTypeOpenAIResponse}, model.DesktopModelRoutes(available)[0].Protocols)
	hidden, err := model.DesktopAbilities([]string{"vip"})
	require.NoError(t, err)
	require.Empty(t, hidden)
	router := newAccessTokenTestRouter()
	identity, jwt := createAccessTokenTestSession(t, user.Id, "desk-session")
	verifier := base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("a", 32)))
	digest := sha256.Sum256([]byte(verifier))
	state := sha256.Sum256([]byte("state"))
	descriptor := base64.RawURLEncoding.EncodeToString(digest[:]) + "." + base64.RawURLEncoding.EncodeToString(state[:]) + ".43123.macOS"
	exp := time.Now().Add(90 * 24 * time.Hour).Unix()
	authorize := func(request, proof, credential string) (int, string) {
		body, err := common.Marshal(map[string]any{"desktop": request, "expires_at": exp})
		require.NoError(t, err)
		w := accessTokenRequest(router, http.MethodPost, "/api/user/desktop/authorize", credential, proof, string(body))
		var response struct {
			Data struct {
				Code string `json:"code"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
		return w.Code, response.Data.Code
	}
	proof := func() string {
		ctx, err := common.Marshal(service.AccessTokenGenerateContext{Scopes: desktopScopes(), ExpiresAt: exp, Desktop: descriptor})
		require.NoError(t, err)
		return issueSecurityEnrollmentProof(t, identity, service.VerificationOperation{Scope: service.VerificationScopeAccessTokenGenerate, Context: ctx}, "password")
	}
	exchange := func(code, verifier, request string) (int, string) {
		body, err := common.Marshal(map[string]string{"desktop": request, "code": code, "verifier": verifier})
		require.NoError(t, err)
		w := accessTokenRequest(router, http.MethodPost, "/api/user/desktop/exchange", "", "", string(body))
		var response struct {
			Data struct {
				Token string `json:"token"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
		return w.Code, response.Data.Token
	}
	wrong := strings.Replace(descriptor, "43123", "43124", 1)
	status, _ := authorize(wrong, proof(), jwt)
	require.NotEqual(t, 200, status)
	status, _ = authorize(strings.Replace(descriptor, "43123", "22", 1), "", jwt)
	require.Equal(t, 400, status)
	status, _ = authorize(descriptor, "", jwt)
	require.NotEqual(t, http.StatusOK, status)
	status, code := authorize(descriptor, proof(), jwt)
	require.Equal(t, 200, status)
	require.True(t, desktopNonce(code))
	var count int64
	require.NoError(t, model.DB.Model(&model.UserAccessToken{}).Count(&count).Error)
	require.Zero(t, count)
	status, _ = exchange(code, verifier, wrong)
	require.NotEqual(t, 200, status)
	status, _ = exchange(code, strings.Repeat("B", 42)+"A", descriptor)
	require.NotEqual(t, 200, status)
	status, pat := exchange(code, verifier, descriptor)
	require.Equal(t, 200, status)
	require.True(t, strings.HasPrefix(pat, model.AccessTokenPrefix))
	status, _ = exchange(code, verifier, descriptor)
	require.NotEqual(t, 200, status)
	status, _ = authorize(descriptor, "", pat)
	require.NotEqual(t, 200, status)
	require.Equal(t, 200, auditRequest(router, "GET", "/api/user/self", pat).Code)
	var granted model.UserAccessToken
	require.NoError(t, model.DB.First(&granted).Error)
	require.ElementsMatch(t, desktopScopes(), granted.GetScopes())
	require.Equal(t, exp, granted.ExpiresAt)
	require.Equal(t, user.Id, granted.UserId)
	status, code = authorize(descriptor, proof(), jwt)
	require.Equal(t, 200, status)
	flow, err := model.GetAuthFlow(code, model.AuthFlowMatch{Purpose: desktopFlow})
	require.NoError(t, err)
	require.NoError(t, model.DB.Model(flow).Update("expires_at", time.Now().Add(-time.Minute)).Error)
	status, _ = exchange(code, verifier, descriptor)
	require.NotEqual(t, http.StatusOK, status)
	status, code = authorize(descriptor, proof(), jwt)
	require.Equal(t, http.StatusOK, status)
	revoked, err := model.RevokeUserSession(user.Id, identity.SessionID, "logout")
	require.NoError(t, err)
	require.True(t, revoked)
	status, _ = exchange(code, verifier, descriptor)
	require.NotEqual(t, 200, status)
	require.NoError(t, model.DB.Model(&model.UserAccessToken{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
	_, err = model.DeleteUserAccessToken(user.Id, granted.Id)
	require.NoError(t, err)
	require.NotEqual(t, http.StatusOK, auditRequest(router, http.MethodGet, "/api/user/self", pat).Code)
}

func TestDesktopCoworkerKeysRemainIsolated(t *testing.T) {
	t.Setenv("AIPROXY_CODEX_MODELS_FILE", "")
	oldDB, oldLog, oldRedis := model.DB, model.LOG_DB, common.RedisEnabled
	t.Cleanup(func() { model.DB, model.LOG_DB, common.RedisEnabled = oldDB, oldLog, oldRedis })
	withSelfUseModeEnabled(t)
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Token{}))
	owner := &model.User{Id: 101, Group: "default", Username: "desktop-team", Password: "placeholder", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	require.NoError(t, db.Create(owner).Error)
	for i, kind := range []int{constant.ChannelTypeCodex, constant.ChannelTypeAnthropic, constant.ChannelTypeSub2API} {
		require.NoError(t, db.Create(&model.Channel{Id: i + 1, Type: kind, Status: common.ChannelStatusEnabled, Name: fmt.Sprint("desk", i), Group: "default", Key: "test"}).Error)
	}
	require.NoError(t, db.Create(&[]model.Ability{
		{ChannelId: 1, Group: "default", Model: "gpt-5.4", Enabled: true},
		{ChannelId: 2, Group: "default", Model: "claude-sonnet", Enabled: true},
		{ChannelId: 3, Group: "private", Model: "team-manager-only", Enabled: true},
		{ChannelId: 3, Group: "private", Model: "gpt-5.4", Enabled: true},
	}).Error)
	router := gin.New()
	router.GET("/v1/models", middleware.TokenAuth(), func(ctx *gin.Context) { ListModels(ctx, constant.ChannelTypeOpenAI) })
	router.GET("/api/user/self", middleware.UserAuth(), GetSelf)
	router.GET("/api/token/", middleware.UserAuth(), GetAllTokens)
	for _, item := range []struct {
		id       string
		protocol constant.EndpointType
	}{{"gpt-5.4", constant.EndpointTypeOpenAIResponse}, {"claude-sonnet", constant.EndpointTypeAnthropic}} {
		key, err := common.GenerateKey()
		require.NoError(t, err)
		token := &model.Token{UserId: owner.Id, Key: key, Group: "default", ExpiredTime: -1, UnlimitedQuota: true, ModelLimitsEnabled: true, ModelLimits: item.id + ",team-manager-only", Status: common.TokenStatusEnabled}
		require.NoError(t, db.Create(token).Error)
		call := func(path string) *httptest.ResponseRecorder { return auditRequest(router, "GET", path, "sk-"+key) }
		resp := call("/v1/models?desktop=1")
		require.Equal(t, 200, resp.Code)
		var models listModelsResponse
		require.NoError(t, common.Unmarshal(resp.Body.Bytes(), &models))
		require.Len(t, models.Data, 1)
		require.Equal(t, item.id, models.Data[0].Id)
		require.Contains(t, models.Data[0].SupportedEndpointTypes, item.protocol)
		if item.id == "gpt-5.4" {
			require.NotContains(t, models.Data[0].SupportedEndpointTypes, constant.EndpointTypeAnthropic)
		}
		catalog := call("/v1/models?desktop=1&codex=1")
		require.Equal(t, http.StatusOK, catalog.Code)
		var body struct {
			Data []struct {
				ID           string `json:"id"`
				Capabilities struct {
					Levels    []string `json:"levels"`
					Preferred string   `json:"preferred"`
				} `json:"codex"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(catalog.Body.Bytes(), &body))
		require.NotContains(t, catalog.Body.String(), "team-manager-only")
		require.NotContains(t, catalog.Body.String(), "desktop-team")
		require.NotContains(t, catalog.Body.String(), key)
		require.NotContains(t, resp.Body.String(), `"codex":`)
		if item.id == "gpt-5.4" {
			require.Len(t, body.Data, 1)
			require.Equal(t, item.id, body.Data[0].ID)
			require.Contains(t, body.Data[0].Capabilities.Levels, "xhigh")
			require.NotContains(t, body.Data[0].Capabilities.Levels, "persistent")
			file := filepath.Join(t.TempDir(), "models.json")
			t.Setenv("AIPROXY_CODEX_MODELS_FILE", file)
			require.NoError(t, os.WriteFile(file, []byte(`{"gpt-5.4":{"levels":["low","high"],"preferred":"high","base_instructions":"untrusted"},"team-manager-only":{"levels":[]}}`), 0600))
			live := call("/v1/models?desktop=1&codex=1")
			require.Equal(t, http.StatusOK, live.Code)
			require.NoError(t, common.Unmarshal(live.Body.Bytes(), &body))
			require.Len(t, body.Data, 1)
			require.Equal(t, []string{"low", "high"}, body.Data[0].Capabilities.Levels)
			require.Equal(t, "high", body.Data[0].Capabilities.Preferred)
			require.NotContains(t, live.Body.String(), "untrusted")
			require.NotContains(t, live.Body.String(), "team-manager-only")
			require.NoError(t, os.WriteFile(file, []byte(`{"gpt-5.4":{"levels":["low"],"preferred":"high"}}`), 0600))
			require.Equal(t, http.StatusServiceUnavailable, call("/v1/models?desktop=1&codex=1").Code)
			require.Equal(t, http.StatusOK, call("/v1/models?desktop=1").Code)
			t.Setenv("AIPROXY_CODEX_MODELS_FILE", "")
		} else {
			require.Empty(t, body.Data)
		}
		for _, name := range []string{"private", "default", "desktop-team", "team-manager-only"} {
			require.NotContains(t, resp.Body.String(), name)
		}
		require.NotEqual(t, 200, call("/api/user/self").Code)
		require.NotEqual(t, 200, call("/api/token/").Code)
		require.NoError(t, db.Model(token).Update("status", common.TokenStatusDisabled).Error)
		require.Equal(t, 401, call("/v1/models?desktop=1").Code)
		require.Equal(t, http.StatusUnauthorized, call("/v1/models?desktop=1&codex=1").Code)
	}
}

func TestDesktopCodexPersistentOnlyForAuthorizedAstra(t *testing.T) {
	t.Setenv("AIPROXY_CODEX_MODELS_FILE", "")
	response := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(response)
	listDesktopCodexModels(ctx, []model.DesktopRoute{
		{Model: "gpt-6.3-astra", Protocols: []constant.EndpointType{constant.EndpointTypeOpenAIResponse}},
		{Model: "gpt-6.2-astra", Protocols: []constant.EndpointType{constant.EndpointTypeOpenAIResponse}},
		{Model: "gpt-unknown", Protocols: []constant.EndpointType{constant.EndpointTypeOpenAIResponse}},
	})
	var result struct {
		Data []struct {
			ID    string           `json:"id"`
			Codex desktopCodexSpec `json:"codex"`
		} `json:"data"`
	}
	require.Equal(t, http.StatusOK, response.Code)
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
	require.Len(t, result.Data, 3)
	require.Equal(t, "gpt-6.3-astra", result.Data[0].ID)
	require.Contains(t, result.Data[0].Codex.Levels, "persistent")
	require.NotContains(t, result.Data[1].Codex.Levels, "persistent")
	require.Empty(t, result.Data[2].Codex.Levels)
}

func TestDesktopStatusUsesActivePublicEndpointRatios(t *testing.T) {
	response := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(response)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	ctx.Request.Header.Set("X-Forwarded-Host", "unrelated.invalid")
	GetStatus(ctx)
	var payload struct {
		Data struct {
			Version string             `json:"desktop_version"`
			Rates   map[string]float64 `json:"desktop_endpoint_ratios"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
	require.Regexp(t, `^[0-9]+\.[0-9]+\.[0-9]+$`, payload.Data.Version)
	now := time.Now()
	require.Equal(t, map[string]float64{"direct": endpoint_setting.Resolve("us.aiproxycode.com", now).Multiplier(), "optimized": endpoint_setting.Resolve("api.aiproxycode.com", now).Multiplier()}, payload.Data.Rates)
}
