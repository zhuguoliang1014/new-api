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
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/gin-gonic/gin"
)

func setFinanceRouter(api *gin.RouterGroup) {
	// Separate service principal. Its bearer token cannot authenticate as a dashboard user.
	setHubFeed(api, "/data/.payment-secrets/hub-read.sha256")
	// Historical archive is read-only. Hub owns the active ledger and both callback endpoints.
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
	hub := api.Group("/finance/hub", middleware.RootAuth(), middleware.DisableCache(), middleware.RequirePermission(authz.FinanceRead))
	for path, handler := range map[string]gin.HandlerFunc{"/usage": controller.GetHubUsage, "/payments": controller.GetHubPayments} {
		middleware.DeclareAccessTokenPermissionRoute("GET", "/api/finance/hub"+path, authz.FinanceRead)
		hub.GET(path, handler)
	}
}

// Rotation and revocation take effect at the next request, without restarting a worker.
func setHubFeed(api *gin.RouterGroup, digestFile string) {
	feed := api.Group("/finance/feed", middleware.DisableCache(), func(c *gin.Context) {
		headers := c.Request.Header.Values("Authorization")
		const prefix = "Bearer hub_"
		if len(headers) != 1 || !strings.HasPrefix(headers[0], prefix) || len(headers[0]) != len(prefix)+64 {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		saved, err := os.ReadFile(digestFile)
		expected, decodeErr := hex.DecodeString(strings.TrimSpace(string(saved)))
		actual := sha256.Sum256([]byte(strings.TrimPrefix(headers[0], "Bearer ")))
		if err != nil || decodeErr != nil || subtle.ConstantTimeCompare(expected, actual[:]) != 1 {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		c.Next()
	})
	feed.GET("/usage", controller.GetHubUsage)
	feed.GET("/payments", controller.GetHubPayments)
	feed.GET("/report", controller.GetFinanceReport)
	feed.GET("/entries", controller.ListFinanceEntries)
}
