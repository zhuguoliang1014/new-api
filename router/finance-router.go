package router

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"os"
	"strings"

	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/gin-gonic/gin"
)

func setFinanceRouter(api *gin.RouterGroup) {
	// Separate service principal. Its bearer token cannot authenticate as a dashboard user.
	setFinanceFeed(api, "/data/.payment-secrets/finance-read.sha256")
	// The historical ledger is read-only.
	group := api.Group("/finance", middleware.AdminAuth(), middleware.DisableCache(), middleware.RequirePermission(authz.FinanceRead))
	for _, r := range []struct {
		path       string
		permission authz.Permission
		handler    gin.HandlerFunc
	}{
		{"/report", authz.FinanceRead, controller.GetFinanceReport},
		{"/entries", authz.FinanceRead, controller.ListFinanceEntries},
		{"/entries/:id", authz.FinanceRead, controller.GetFinanceEntryDetails},
		{"/attachments/:id", authz.FinanceRead, controller.DownloadFinanceAttachment},
		{"/export", authz.FinanceExport, controller.ExportFinanceCSV},
	} {
		middleware.DeclareAccessTokenPermissionRoute("GET", "/api/finance"+r.path, r.permission)
		group.GET(r.path, middleware.RequirePermission(r.permission), r.handler)
	}
	// Preserve the root-only visibility of New API actual spend.
	settlements := api.Group("/finance", middleware.RootAuth(), middleware.DisableCache(), middleware.RequirePermission(authz.FinanceRead))
	for path, handler := range map[string]gin.HandlerFunc{"/usage": controller.GetFinanceUsage, "/payments": controller.GetFinancePayments} {
		middleware.DeclareAccessTokenPermissionRoute("GET", "/api/finance"+path, authz.FinanceRead)
		settlements.GET(path, handler)
	}
}

// Rotation and revocation take effect at the next request, without restarting a worker.
func setFinanceFeed(api *gin.RouterGroup, digestFile string) {
	feed := api.Group("/finance/feed", middleware.DisableCache(), func(c *gin.Context) {
		headers := c.Request.Header.Values("Authorization")
		if len(headers) != 1 || !strings.HasPrefix(headers[0], "Bearer ") {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		token := strings.TrimPrefix(headers[0], "Bearer ")
		if len(token) < 32 || len(token) > 256 || strings.HasPrefix(token, model.AccessTokenPrefix) ||
			strings.IndexFunc(token, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		saved, err := os.ReadFile(digestFile)
		expected, decodeErr := hex.DecodeString(strings.TrimSpace(string(saved)))
		actual := sha256.Sum256([]byte(token))
		if err != nil || decodeErr != nil || subtle.ConstantTimeCompare(expected, actual[:]) != 1 {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		c.Next()
	})
	feed.GET("/usage", controller.GetFinanceUsage)
	feed.GET("/payments", controller.GetFinancePayments)
	feed.GET("/report", controller.GetFinanceReport)
	feed.GET("/entries", controller.ListFinanceEntries)
}
