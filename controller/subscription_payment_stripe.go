package controller

import (
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/stripe/stripe-go/v81"
)

func SubscriptionRequestStripePay(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}

	req, plan, payMoney := subscriptionPaymentQuote(c, model.PaymentProviderStripe)
	if plan == nil {
		return
	}
	if plan.StripePriceId == "" {
		common.ApiErrorT(c, "StripePriceId is not configured for this plan")
		return
	}
	if !strings.HasPrefix(setting.StripeApiSecret, "sk_") && !strings.HasPrefix(setting.StripeApiSecret, "rk_") {
		common.ApiErrorT(c, "Stripe is not configured or key is invalid")
		return
	}
	if setting.StripeWebhookSecret == "" {
		common.ApiErrorT(c, "Stripe webhook is not configured")
		return
	}

	userId := c.GetInt("id")
	user, err := model.GetUserById(userId, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if user == nil {
		common.ApiErrorT(c, "User does not exist")
		return
	}

	params := &stripe.CheckoutSessionParams{
		ExpiresAt:  stripe.Int64(time.Now().Unix() + model.SubscriptionPendingOrderTTLSeconds),
		SuccessURL: stripe.String(paymentReturnPath("/api/subscription/stripe/return?session_id={CHECKOUT_SESSION_ID}")),
		CancelURL:  stripe.String(paymentReturnPath("/my-wallet?tab=subscription")),
		LineItems: []*stripe.CheckoutSessionLineItemParams{
			{
				Price:    stripe.String(plan.StripePriceId),
				Quantity: stripe.Int64(int64(req.Quantity)),
			},
		},
		Mode: stripe.String(string(stripe.CheckoutSessionModeSubscription)),
	}
	checkout, err := createStripeCheckoutSession(params, user.StripeCustomer, user.Email)
	if err != nil {
		logger.LogError(c.Request.Context(), common.LogText("Stripe failed to create subscription payment link user_id=%d plan_id=%d error=%q", userId, plan.Id, err.Error()))
		paymentError(c, common.NewMessage("Failed to start payment"))
		return
	}

	order := &model.SubscriptionOrder{
		QuotedPlan:      plan,
		Quantity:        req.Quantity,
		UserId:          userId,
		PlanId:          plan.Id,
		Money:           payMoney,
		TradeNo:         stripeTradeNo(checkout.ID),
		PaymentMethod:   model.PaymentMethodStripe,
		PaymentProvider: model.PaymentProviderStripe,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := order.Insert(); err != nil {
		paymentError(c, subscriptionOrderCreationError(err))
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "success",
		"data": gin.H{
			"pay_link": checkout.URL,
		},
	})
}

// The return URL only identifies the local order. Fulfillment still requires
// the verified Stripe webhook and the order status API checks its owner.
func SubscriptionStripeReturn(c *gin.Context) {
	c.Redirect(http.StatusFound, subscriptionReturnURL(stripeTradeNo(c.Query("session_id"))))
}
