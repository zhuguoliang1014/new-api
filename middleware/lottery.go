package middleware

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// LotteryAccessAuth enforces the configured lottery page visibility server-side.
// Must run after UserAuth() so role is populated in the gin context.
func LotteryAccessAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		visibility := model.GetLotteryVisibility()
		switch visibility {
		case model.LotteryVisibilityDisabled:
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "Lottery feature is currently unavailable",
			})
			c.Abort()
			return
		case model.LotteryVisibilityAdmin:
			if c.GetInt("role") < common.RoleAdminUser {
				c.JSON(http.StatusForbidden, gin.H{
					"success": false,
					"message": "Lottery feature is currently restricted to administrators",
				})
				c.Abort()
				return
			}
		case model.LotteryVisibilityAll:
			// Allowed for all authenticated users.
		default:
			if c.GetInt("role") < common.RoleAdminUser {
				c.JSON(http.StatusForbidden, gin.H{
					"success": false,
					"message": "Lottery feature is currently restricted to administrators",
				})
				c.Abort()
				return
			}
		}
		c.Next()
	}
}

// LotteryDrawRateLimit isolates frequent, authenticated draws from the shared
// login/refresh IP budget. Run after UserAuth and LotteryAccessAuth.
func LotteryDrawRateLimit() gin.HandlerFunc {
	if !common.CriticalRateLimitEnable {
		return defNext
	}
	return userRateLimitFactory(10, 10, "lottery-draw")
}
