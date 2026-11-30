package helper

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	kittypes "github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/endpoint_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEndpointBillingFreezesAuthorityAndTransition(t *testing.T) {
	const rules = `{"us.example":{"ratio":0.95,"change_at":1797091200,"after_ratio":1},"api.example":{"ratio":1,"change_at":1797091200,"after_ratio":1.055}}`
	require.NoError(t, endpoint_setting.Update(rules))
	t.Cleanup(func() { require.NoError(t, endpoint_setting.Update(`{}`)) })
	for _, tc := range []struct {
		host string
		at   int64
		want float64
	}{
		{"US.EXAMPLE:443", 1797091199, 0.95},
		{"us.example.", 1797091200, 1},
		{"api.example", 1797091199, 1},
		{"api.example", 1797091200, 1.055},
		{"other.example", 1797091200, 1},
	} {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest("POST", "https://"+tc.host+"/v1/chat/completions", nil)
		ctx.Request.Header.Set("X-Forwarded-Host", "us.example")
		ctx.Request.Header.Set("X-Endpoint-Ratio", "0.01")
		common.SetContextKey(ctx, constant.ContextKeyRequestStartTime, time.Unix(tc.at, 0))
		info := relaycommon.GenRelayInfoOpenAI(ctx, &dto.GeneralOpenAIRequest{})
		assert.Equal(t, tc.want, info.EndpointBilling.Multiplier())
		frozen := info.EndpointBilling
		require.NoError(t, endpoint_setting.Update(`{}`))
		assert.Equal(t, tc.want, frozen.Multiplier())
		require.NoError(t, endpoint_setting.Update(rules))
	}
	for _, bad := range []string{`{"x":{"ratio":0}}`, `{"x":{"ratio":-1}}`, `{"x":{"ratio":101}}`, `{"X":{"ratio":1}}`, `{"x":{"ratio":1,"change_at":1}}`, `{"x":{"ratio":1,"change_at":-1}}`} {
		require.Error(t, endpoint_setting.Update(bad))
		assert.Equal(t, 0.95, endpoint_setting.Resolve("us.example", time.Unix(1797091199, 0)).Multiplier())
	}
}

func TestEndpointPricingReservesAndSettlesTheSameMultiplier(t *testing.T) {
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(k, v string) error { saved[k] = v; return nil }))
	ratios, prices := ratio_setting.ModelRatio2JSONString(), ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(ratios))
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(prices))
		require.NoError(t, endpoint_setting.Update(`{}`))
	})
	require.NoError(t, endpoint_setting.Update(`{"us.example":{"ratio":0.95}}`))
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"group_ratio_setting.group_ratio": `{"default":0.12}`,
		"billing_setting.billing_mode":    `{"endpoint-expr":"tiered_expr"}`,
		"billing_setting.billing_expr":    `{"endpoint-expr":"tier(\"base\", p * 2 + c * 10)"}`,
	}))
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"endpoint-legacy":1}`))
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"endpoint-request":0.01}`))
	for _, name := range []string{"endpoint-expr", "endpoint-legacy", "endpoint-request"} {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest("POST", "https://us.example/v1/chat/completions", nil)
		common.SetContextKey(ctx, constant.ContextKeyOriginalModel, name)
		info := relaycommon.GenRelayInfoOpenAI(ctx, &dto.GeneralOpenAIRequest{})
		info.UserGroup, info.UsingGroup = "default", "default"
		price, err := ModelPriceHelper(ctx, info, 1000, &kittypes.TokenCountMeta{})
		require.NoError(t, err)
		if name == "endpoint-request" {
			assert.Equal(t, 570, price.QuotaToPreConsume)
		} else {
			assert.Equal(t, 114, price.QuotaToPreConsume)
		}
		assert.Equal(t, 0.12, price.GroupRatioInfo.GroupRatio)
		if name == "endpoint-expr" {
			// A subscription may replace the group rate without losing the
			// endpoint discount; persisted tasks must retain the same snapshot.
			info.SubscriptionUsesPlanRatio = true
			info.SubscriptionBillingRatio = 1
			info.TieredBillingSnapshot.GroupRatio = HandleGroupRatio(ctx, info).GroupRatio
			data, err := json.Marshal(info.TieredBillingSnapshot)
			require.NoError(t, err)
			var persisted billingexpr.BillingSnapshot
			require.NoError(t, json.Unmarshal(data, &persisted))
			info.TieredBillingSnapshot = &persisted
			ok, quota, _ := service.TryTieredSettle(info, billingexpr.TokenParams{P: 1000, C: 100, Len: 1000})
			require.True(t, ok)
			assert.Equal(t, 1425, quota)
			assert.Equal(t, 0.95, persisted.EndpointRatio)
			// Task expressions use dollar units, with the same saved endpoint.
			persisted.TaskUsageBilling = true
			persisted.ExprString = `tier("base", u("seconds") * 0.01)`
			persisted.ExprHash = billingexpr.ExprHashString(persisted.ExprString)
			result, _, err := service.EvaluateTaskCompletionUsage(&persisted, map[string]any{"seconds": 2.0})
			require.NoError(t, err)
			assert.Equal(t, 9500, result.ActualQuotaAfterGroup)
		}
	}
}
