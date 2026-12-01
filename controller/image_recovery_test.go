package controller

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestImageRecoveryReadsRequireOriginalKeyAndEnabledOwner(t *testing.T) {
	oldDB, oldLogDB, oldRedis := model.DB, model.LOG_DB, common.RedisEnabled
	oldMain, oldLog := common.MainDatabaseType(), common.LogDatabaseType()
	oldStore := imageStudioTasks
	t.Cleanup(func() {
		model.DB, model.LOG_DB, common.RedisEnabled = oldDB, oldLogDB, oldRedis
		common.SetDatabaseTypes(oldMain, oldLog)
		imageStudioTasks = oldStore
		service.SetImageRecoveryStore(oldStore)
	})
	initModelListColumnNames(t)
	db := setupTokenControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.User{}))
	for _, user := range []model.User{{Id: 1, Username: "image-owner", AffCode: "owner1", Status: common.UserStatusEnabled}, {Id: 2, Username: "other-owner", AffCode: "owner2", Status: common.UserStatusEnabled}} {
		require.NoError(t, db.Create(&user).Error)
	}
	for _, token := range []model.Token{
		{Id: 11, UserId: 1, Key: "recoverykey1", Status: common.TokenStatusExhausted, RemainQuota: 0},
		{Id: 12, UserId: 1, Key: "recoverykey2", Status: common.TokenStatusEnabled},
		{Id: 21, UserId: 2, Key: "recoverykey3", Status: common.TokenStatusEnabled},
	} {
		require.NoError(t, db.Create(&token).Error)
	}
	store, err := service.NewStudioTaskStore(t.TempDir(), nil)
	require.NoError(t, err)
	imageStudioTasks = store
	service.SetImageRecoveryStore(store)
	id := "image-recovery-fixture-0001"
	info := &relaycommon.RelayInfo{UserId: 1, TokenId: 11, RequestId: id, OriginModelName: "gpt-image-2", RequestURLPath: "/v1/images/generations", ImageRequestCount: 1}
	recovery, err := service.BeginImageRecovery(info, &dto.ImageRequest{Prompt: "cat"})
	require.NoError(t, err)
	defer recovery.Abort()
	var original bytes.Buffer
	require.NoError(t, png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	body := fmt.Sprintf(`{"data":[{"b64_json":"%s"}]}`, base64.StdEncoding.EncodeToString(original.Bytes()))
	recovery.Write([]byte(body))
	require.NoError(t, recovery.Commit(context.Background(), "application/json"))
	router := gin.New()
	results := router.Group("/v1/images/results", middleware.TokenAuthReadOnly(), ImageRecoveryAvailable)
	results.GET("", ListImageRecoveryResults)
	results.GET("/:id", GetImageRecoveryResult)
	results.GET("/:id/response", DownloadImageRecoveryResponse)
	results.GET("/:id/images/:index", DownloadImageRecoveryImage)
	for _, tc := range []struct {
		name, key, path string
		status          int
	}{
		{"missing key", "", "/" + id, 401},
		{"invalid key", "unknown", "/" + id, 401},
		{"same owner different key", "recoverykey2", "/" + id, 404},
		{"different owner", "recoverykey3", "/" + id + "/response", 404},
		{"different owner image", "recoverykey3", "/" + id + "/images/0", 404},
		{"exhausted original key", "recoverykey1", "/" + id, 200},
		{"original response", "recoverykey1", "/" + id + "/response", 200},
		{"original image", "recoverykey1", "/" + id + "/images/0", 200},
		{"other key list", "recoverykey2", "", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/v1/images/results"+tc.path, nil)
			if tc.key != "" {
				req.Header.Set("Authorization", "Bearer sk-"+tc.key)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			if tc.status == 200 {
				assert.Contains(t, w.Header().Get("Cache-Control"), "no-store")
			}
			switch tc.name {
			case "original response":
				assert.Equal(t, body, w.Body.String())
			case "original image":
				assert.Equal(t, original.Bytes(), w.Body.Bytes())
			case "other key list":
				assert.NotContains(t, w.Body.String(), id)
			}
		})
	}
	for _, restriction := range []string{"disabled key", "IP restriction", "disabled user", "deleted key"} {
		t.Run(restriction, func(t *testing.T) {
			require.NoError(t, db.Model(&model.Token{}).Where("id = ?", 11).Updates(map[string]any{"status": common.TokenStatusExhausted, "allow_ips": ""}).Error)
			require.NoError(t, db.Model(&model.User{}).Where("id = ?", 1).Update("status", common.UserStatusEnabled).Error)
			switch restriction {
			case "disabled key":
				require.NoError(t, db.Model(&model.Token{}).Where("id = ?", 11).Update("status", common.TokenStatusDisabled).Error)
			case "IP restriction":
				require.NoError(t, db.Model(&model.Token{}).Where("id = ?", 11).Update("allow_ips", "127.0.0.1").Error)
			case "disabled user":
				require.NoError(t, db.Model(&model.User{}).Where("id = ?", 1).Update("status", common.UserStatusDisabled).Error)
			case "deleted key":
				require.NoError(t, db.Delete(&model.Token{}, 11).Error)
			}
			req := httptest.NewRequest(http.MethodGet, "/v1/images/results/"+id+"/response", nil)
			req.Header.Set("Authorization", "Bearer sk-recoverykey1")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			assert.Contains(t, []int{401, 403}, w.Code)
			assert.NotContains(t, w.Body.String(), "b64_json")
		})
	}
}
