package router

// Local routes — kept out of api-router.go so upstream merges only touch the
// minimal hook call sites, not the route bodies themselves.

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// RegisterLocalSelfRoutes registers user-scoped local routes. Call from inside
// the selfRoute block of SetApiRouter, where selfRoute is in scope.
func RegisterLocalSelfRoutes(selfRoute *gin.RouterGroup) {
	selfRoute.POST("/hupijiao/amount", controller.RequestHupijiaoAmount)
	selfRoute.POST("/hupijiao/pay", middleware.CriticalRateLimit(), controller.RequestHupijiaoPay)
}

// RegisterLocalRoutes registers all remaining local routes (webhooks and
// subscription-scoped). Call once from SetApiRouter after the
// subscription route group is defined.
func RegisterLocalRoutes(
	apiRouter *gin.RouterGroup,
	subscriptionRoute *gin.RouterGroup,
) {
	apiRouter.GET("/homepage/models", controller.GetHomepageModels)
	options := apiRouter.Group("/option", middleware.RootAuth())
	options.GET("/homepage_models", controller.GetHomepageModelsConfig)
	options.PUT("/homepage_models", controller.UpdateHomepageModelsConfig)

	// Hupijiao webhooks (no auth — verified by signature in handler)
	apiRouter.POST("/hupijiao/webhook", middleware.AnonymousRequestBodyLimit(), controller.HupijiaoWebhook)
	apiRouter.POST("/hupijiao/subscription/webhook", middleware.AnonymousRequestBodyLimit(), controller.HupijiaoSubscriptionWebhook)

	// Hupijiao subscription pay
	subscriptionRoute.POST("/hupijiao/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestHupijiao)

	// Daily dynamic prize pool lottery routes (user-facing, gated by visibility)
	lotteryRoute := apiRouter.Group("/lottery")
	lotteryRoute.Use(middleware.UserAuth(), middleware.LotteryAccessAuth())
	{
		lotteryRoute.GET("/pool/today", controller.GetLotteryPoolToday)
		lotteryRoute.GET("/me", controller.GetLotteryMe)
		lotteryRoute.GET("/winnings", controller.GetLotteryWinnings)
		lotteryRoute.POST("/draw", middleware.LotteryDrawRateLimit(), controller.ExecuteLotteryDraw)
	}

	// Admin-only lottery management routes
	lotteryAdminRoute := apiRouter.Group("/lottery/admin")
	lotteryAdminRoute.Use(middleware.AdminAuth())
	{
		lotteryAdminRoute.GET("/config", controller.AdminGetLotteryConfig)
		lotteryAdminRoute.PUT("/config", controller.AdminUpdateLotteryConfig)
		lotteryAdminRoute.GET("/prizes", controller.AdminListLotteryPrizes)
		lotteryAdminRoute.POST("/prizes", controller.AdminCreateLotteryPrize)
		lotteryAdminRoute.PUT("/prizes/:id", controller.AdminUpdateLotteryPrize)
		lotteryAdminRoute.DELETE("/prizes/:id", controller.AdminDeleteLotteryPrize)
		lotteryAdminRoute.GET("/pools/today", controller.AdminGetLotteryPoolToday)
		lotteryAdminRoute.GET("/pools", controller.AdminListLotteryPools)
		lotteryAdminRoute.POST("/pools/generate", controller.AdminGenerateLotteryPool)
		lotteryAdminRoute.POST("/pools/simulate", controller.AdminSimulateLotteryPool)
		lotteryAdminRoute.POST("/pools/replenish", controller.AdminReplenishLotteryPool)
		lotteryAdminRoute.POST("/grants/user", controller.AdminGrantLotteryDraws)
		lotteryAdminRoute.GET("/batches", controller.AdminListLotteryBatches)
		lotteryAdminRoute.POST("/batches", controller.AdminCreateLotteryBatch)
		lotteryAdminRoute.PATCH("/batches/:id", controller.AdminToggleLotteryBatch)
		lotteryAdminRoute.GET("/records", controller.AdminListLotteryRecords)
	}
}
