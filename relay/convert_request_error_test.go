package relay

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MoeForge/moego/ojson"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	kitreasoning "github.com/QuantumNous/new-api/relaykit/relayconvert/reasoning"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	hosttypes "github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type imageReservation struct {
	held, limit int
}

func (s *imageReservation) Reserve(quota int) error {
	if quota > s.limit {
		return errors.New("insufficient image quota")
	}
	s.held = max(s.held, quota)
	return nil
}
func (s *imageReservation) GetPreConsumedQuota() int { return s.held }
func (*imageReservation) Settle(int) error           { return nil }
func (*imageReservation) Refund(*gin.Context)        {}
func (*imageReservation) NeedsRefund() bool          { return false }

func (s *imageReservation) ReserveBeforeSubmit(quota int) error { return s.Reserve(quota) }

type brokenImageClientWriter struct {
	gin.ResponseWriter
	flushOnly bool
}

func (w *brokenImageClientWriter) Write(p []byte) (int, error) {
	if w.flushOnly {
		return w.ResponseWriter.Write(p)
	}
	return 0, io.ErrClosedPipe
}
func (w *brokenImageClientWriter) WriteString(s string) (int, error) {
	if w.flushOnly {
		return w.ResponseWriter.WriteString(s)
	}
	return 0, io.ErrClosedPipe
}
func (*brokenImageClientWriter) FlushError() error { return io.ErrClosedPipe }

func TestImageHelperSettlesAfterClientDisconnect(t *testing.T) {
	service.InitHttpClient()
	var pngBytes bytes.Buffer
	require.NoError(t, png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	imageData := base64.StdEncoding.EncodeToString(pngBytes.Bytes())
	store, err := service.NewStudioTaskStore(t.TempDir(), nil)
	require.NoError(t, err)
	service.SetImageRecoveryStore(store)
	t.Cleanup(func() { service.SetImageRecoveryStore(nil) })
	database := setupRelayChannelDB(t)
	require.NoError(t, database.AutoMigrate(&model.User{}, &model.Token{}, &model.Log{}))
	oldLogDB := model.LOG_DB
	model.LOG_DB = database
	oldBatch, oldLog, oldRedis, oldStreamTimeout := common.BatchUpdateEnabled, common.LogConsumeEnabled, common.RedisEnabled, constant.StreamingTimeout
	common.BatchUpdateEnabled, common.LogConsumeEnabled, common.RedisEnabled, constant.StreamingTimeout = false, true, false, 30
	t.Cleanup(func() {
		model.LOG_DB = oldLogDB
		common.BatchUpdateEnabled, common.LogConsumeEnabled, common.RedisEnabled, constant.StreamingTimeout = oldBatch, oldLog, oldRedis, oldStreamTimeout
	})
	for _, tc := range []struct {
		name                                 string
		stream, sse, edit, before, bodyAbort bool
		brokenWrite, brokenFlush             bool
		connected                            bool
		response, statusMapping              string
		allowRetry                           bool
		serverDeadline                       bool
		status, charge                       int
	}{
		{name: "connected client still receives JSON", connected: true, charge: 20000},
		{name: "connected client still receives SSE", connected: true, stream: true, sse: true, charge: 40000},
		{name: "JSON disconnect before headers", charge: 20000},
		{name: "multipart edit disconnect before headers", edit: true, charge: 20000},
		{name: "disconnect while reading JSON body", bodyAbort: true, charge: 20000},
		{name: "JSON returned to streaming client", stream: true, charge: 20000},
		{name: "SSE drains all completions after disconnect", stream: true, sse: true, bodyAbort: true, charge: 40000},
		{name: "SSE drains after client write failure", stream: true, sse: true, brokenWrite: true, charge: 40000},
		{name: "SSE drains after client flush failure", stream: true, sse: true, brokenFlush: true, charge: 40000},
		{name: "explicit rate limit retains failover", connected: true, status: http.StatusTooManyRequests, response: `{"error":{"type":"rate_limit_error","message":"rate limited"}}`, allowRetry: true},
		{name: "disconnected client cannot retry rate limit", status: http.StatusTooManyRequests, response: `{"error":{"type":"rate_limit_error","message":"rate limited"}}`},
		{name: "mapped proxy error stays uncertain", connected: true, status: http.StatusBadGateway, statusMapping: `{"502":"429"}`, response: `{"error":{"type":"upstream_error","message":"proxy error"}}`},
		{name: "mapped rejection retains failover", connected: true, status: http.StatusTooManyRequests, statusMapping: `{"429":"502"}`, response: `{"error":{"type":"rate_limit_error","message":"rate limited"}}`, allowRetry: true},
		{name: "upstream failure still refunds", status: http.StatusBadGateway, response: `{"error":{"type":"upstream_error","message":"generation failed"}}`},
		{name: "malformed upstream answer is not replayed", response: `{"data":`, status: http.StatusOK},
		{name: "invalid image cannot be charged without recoverable originals", connected: true, response: `{"data":[{"b64_json":"bm90IGFuIGltYWdl"}]}`, status: http.StatusOK},
		{name: "cancelled before submission sends nothing", before: true},
		{name: "JSON keeps worker deadline", connected: true, serverDeadline: true},
		{name: "multipart keeps worker deadline", connected: true, edit: true, serverDeadline: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user := model.User{Username: tc.name, AffCode: common.NewRequestId(), Quota: 200000, Status: common.UserStatusEnabled}
			require.NoError(t, database.Create(&user).Error)
			token := model.Token{UserId: user.Id, Key: common.NewRequestId(), RemainQuota: 200000, Status: common.TokenStatusEnabled}
			require.NoError(t, database.Create(&token).Error)
			channel := model.Channel{Name: tc.name, Type: constant.ChannelTypeOpenAI}
			require.NoError(t, database.Create(&channel).Error)
			clientContext, cancel := context.WithCancel(context.Background())
			if tc.serverDeadline {
				cancel()
				clientContext, cancel = context.WithTimeout(context.Background(), 250*time.Millisecond)
			}
			defer cancel()
			submitted := make(chan struct{}, 1)
			deadlineObserved := make(chan bool, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, err := io.Copy(io.Discard, r.Body)
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				submitted <- struct{}{}
				if tc.serverDeadline {
					select {
					case <-r.Context().Done():
						deadlineObserved <- true
					case <-time.After(3 * time.Second):
						deadlineObserved <- false
					}
					return
				}
				contentType, response := "application/json", tc.response
				if response == "" {
					response = `{"data":[{"b64_json":"` + imageData + `"}]}`
				}
				if tc.sse {
					contentType = "text/event-stream"
					response = fmt.Sprintf("data: {\"type\":\"image_generation.completed\",\"b64_json\":\"%s\"}\n\ndata: {\"type\":\"image_generation.completed\",\"b64_json\":\"%s\"}\n\ndata: [DONE]\n\n", imageData, imageData)
				}
				w.Header().Set("Content-Type", contentType)
				if !tc.connected && !tc.brokenWrite && !tc.brokenFlush && !tc.bodyAbort {
					cancel()
				}
				status := cmp.Or(tc.status, http.StatusOK)
				w.WriteHeader(status)
				if tc.bodyAbort {
					_, _ = io.WriteString(w, response[:10])
					w.(http.Flusher).Flush()
					cancel()
					response = response[10:]
				}
				_, _ = io.WriteString(w, response)
			}))
			t.Cleanup(upstream.Close)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			path, mode := "/v1/images/generations", relayconstant.RelayModeImagesGenerations
			body := `{"model":"gpt-image-2","prompt":"cat","n":2}`
			if tc.stream {
				body = `{"model":"gpt-image-2","prompt":"cat","n":2,"stream":true}`
			}
			c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)).WithContext(clientContext)
			c.Request.Header.Set("Content-Type", "application/json")
			if tc.edit {
				path, mode = "/v1/images/edits", relayconstant.RelayModeImagesEdits
				var form strings.Builder
				writer := multipart.NewWriter(&form)
				require.NoError(t, writer.WriteField("model", "gpt-image-2"))
				require.NoError(t, writer.WriteField("prompt", "cat"))
				require.NoError(t, writer.WriteField("n", "2"))
				file, err := writer.CreateFormFile("image", "reference.png")
				require.NoError(t, err)
				_, err = file.Write([]byte("fixture"))
				require.NoError(t, err)
				require.NoError(t, writer.Close())
				c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.String())).WithContext(clientContext)
				c.Request.Header.Set("Content-Type", writer.FormDataContentType())
			}
			if tc.brokenWrite || tc.brokenFlush {
				c.Writer = &brokenImageClientWriter{ResponseWriter: c.Writer, flushOnly: tc.brokenFlush}
			}
			common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
			common.SetContextKey(c, constant.ContextKeyChannelKey, "fixture-key")
			common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-image-2")
			request, err := helper.GetAndValidOpenAIImageRequest(c, mode)
			require.NoError(t, err)
			requestID := common.NewRequestId()
			c.Set(common.RequestIdKey, requestID)
			c.Set("status_code_mapping", tc.statusMapping)
			common.SetContextKey(c, constant.ContextKeyChannelId, channel.Id)
			info := &relaycommon.RelayInfo{Request: request, OriginModelName: "gpt-image-2", RelayMode: mode, RelayFormat: types.RelayFormatOpenAIImage,
				RequestURLPath: path, IsStream: tc.stream,
				RequestId: requestID, UserId: user.Id, TokenId: token.Id, TokenKey: token.Key, ForcePreConsume: true,
				UserSetting: dto.UserSetting{QuotaWarningEnabled: common.GetPointer(false)},
				PriceData:   hosttypes.PriceData{UsePrice: true, ModelPrice: 0.04, GroupRatioInfo: hosttypes.GroupRatioInfo{GroupRatio: 1}},
			}
			require.Nil(t, service.PreConsumeBilling(c, 40000, info))
			require.NoError(t, database.First(&user, user.Id).Error)
			require.NoError(t, database.First(&token, token.Id).Error)
			require.Equal(t, 160000, user.Quota)
			require.Equal(t, 160000, token.RemainQuota)
			originalRequest, originalWriter := c.Request, c.Writer
			if tc.before {
				cancel()
			}
			apiErr := ImageHelper(c, info)
			if tc.serverDeadline {
				require.True(t, <-deadlineObserved, "the worker deadline must cancel upstream I/O")
			}
			apiErr = RefundFailedRequestBilling(c, info, apiErr)
			assert.Same(t, originalRequest, c.Request)
			assert.Same(t, originalWriter, c.Writer)
			if tc.charge == 0 {
				require.NotNil(t, apiErr)
				assert.Equal(t, !tc.allowRetry, types.IsSkipRetryError(apiErr))
				if tc.allowRetry {
					assert.Equal(t, "retry", service.DecideRelayRetry(c, apiErr, 1).Action)
				}
				info.Billing.Refund(c) // A repeated failure cleanup must not credit twice.
			} else {
				require.Nil(t, apiErr)
				require.NoError(t, info.Billing.Settle(tc.charge)) // Settlement is idempotent.
				info.Billing.Refund(c)                             // A settled request cannot be refunded by later cleanup.
				assert.Equal(t, !tc.connected, c.GetBool("image_client_disconnected"))
				value, exists := common.GetContextKey(c, constant.ContextKeyConsumeLog)
				require.True(t, exists)
				consumeLog, ok := value.(*model.RecordConsumeLogParams)
				require.True(t, ok)
				assert.Equal(t, tc.charge, consumeLog.Quota)
				assert.Equal(t, !tc.connected, ojson.Get(consumeLog.Other.JSONString(), "admin_info.image_client_disconnected").Bool())
				if tc.connected {
					assert.Greater(t, originalWriter.Size(), 0)
				}
			}
			// Refunds are asynchronous; wait for the actual wallet and token rows.
			require.Eventually(t, func() bool {
				return database.First(&user, user.Id).Error == nil && database.First(&token, token.Id).Error == nil &&
					user.Quota == 200000-tc.charge && token.RemainQuota == 200000-tc.charge && token.UsedQuota == tc.charge
			}, 3*time.Second, time.Millisecond)
			assert.Equal(t, tc.charge, user.UsedQuota)
			require.NoError(t, database.First(&channel, channel.Id).Error)
			assert.Equal(t, int64(tc.charge), channel.UsedQuota)
			var logs []model.Log
			require.NoError(t, database.Where("request_id = ?", requestID).Find(&logs).Error)
			if tc.charge > 0 {
				require.Len(t, logs, 1)
				assert.Equal(t, tc.charge, logs[0].Quota)
				assert.Equal(t, user.Id, logs[0].UserId)
				assert.Equal(t, token.Id, logs[0].TokenId)
				assert.Equal(t, model.LogTypeConsume, logs[0].Type)
				assert.Equal(t, 1, user.RequestCount)
				if !tc.stream {
					task, err := store.GetAPIResult(user.Id, token.Id, requestID)
					require.NoError(t, err)
					assert.Equal(t, "ready", task.Status)
					assert.Equal(t, requestID, ojson.Get(logs[0].Other, "image_recovery_id").String())
					file, _, err := store.APIResultResponse(user.Id, token.Id, requestID)
					require.NoError(t, err)
					payload, err := io.ReadAll(file)
					require.NoError(t, err)
					require.NoError(t, file.Close())
					assert.Contains(t, string(payload), imageData)
				}
			} else {
				assert.Empty(t, logs)
				assert.Zero(t, user.RequestCount)
			}
			if tc.before {
				assert.Empty(t, submitted)
				assert.Equal(t, 499, apiErr.StatusCode)
			} else {
				assert.Len(t, submitted, 1)
			}
		})
	}
}

// Exercise both image transports with a real HTTP connection. Neither an
// expired deadline nor cancellation while reading may leave upstream I/O live.
func TestImageTransportHonorsServerContext(t *testing.T) {
	service.InitHttpClient()
	for _, contentType := range []string{"application/json", "multipart/form-data; boundary=fixture"} {
		for _, readingBody := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/body=%t", contentType, readingBody), func(t *testing.T) {
				submitted := make(chan struct{}, 1)
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					_, _ = io.Copy(io.Discard, r.Body)
					submitted <- struct{}{}
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"data":[`)
					w.(http.Flusher).Flush()
					<-r.Context().Done()
				}))
				defer upstream.Close()
				ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(5*time.Second))
				if !readingBody {
					cancel()
					ctx, cancel = context.WithDeadline(context.Background(), time.Unix(1, 0))
				}
				defer cancel()
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/edits", nil).WithContext(ctx)
				c.Request.Header.Set("Content-Type", contentType)
				info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeImagesEdits, RequestURLPath: "/v1/images/edits", ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeOpenAI, ChannelBaseUrl: upstream.URL, UpstreamModelName: "gpt-image-2"}}
				adaptor := GetAdaptor(constant.APITypeOpenAI)
				adaptor.Init(info)
				response, err := adaptor.DoRequest(c, info, strings.NewReader("fixture"))
				if !readingBody {
					require.Error(t, err)
					assert.Empty(t, submitted)
					return
				}
				require.NoError(t, err)
				resp, ok := response.(*http.Response)
				require.True(t, ok)
				require.NotNil(t, resp)
				defer resp.Body.Close()
				cancel()
				_, err = io.ReadAll(resp.Body)
				require.ErrorIs(t, err, context.Canceled)
				assert.Len(t, submitted, 1)
			})
		}
	}
}

func TestPlaygroundConvertsChatRequestsThroughPassThroughChannels(t *testing.T) {
	service.InitHttpClient()
	settings := model_setting.GetGlobalSettings()
	saved := *settings
	t.Cleanup(func() { *settings = saved })

	for _, tc := range []struct {
		name        string
		playground  bool
		global      bool
		channel     bool
		channelType int
	}{
		{name: "claude channel passthrough", playground: true, channel: true, channelType: constant.ChannelTypeAnthropic},
		{name: "claude global passthrough", playground: true, global: true, channelType: constant.ChannelTypeAnthropic},
		{name: "openai playground model mapping", playground: true, channel: true, channelType: constant.ChannelTypeOpenAI},
		{name: "api channel passthrough preserved", channel: true, channelType: constant.ChannelTypeAnthropic},
		{name: "api global passthrough preserved", global: true, channelType: constant.ChannelTypeAnthropic},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings.PassThroughRequestEnabled = tc.global
			type capturedRequest struct {
				path string
				body []byte
			}
			captured := make(chan capturedRequest, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				captured <- capturedRequest{path: r.URL.Path, body: body}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"error":{"message":"fixture upstream rejection","type":"authentication_error"}}`)
			}))
			t.Cleanup(upstream.Close)

			body := `{"model":"chat-alias","max_tokens":123,"prompt_cache_key":"playground-conversation","messages":[{"role":"system","content":[{"type":"text","text":"Stable instructions","cache_control":{"type":"ephemeral","ttl":"1h"}}]},{"role":"user","content":[{"type":"text","text":"Hello","cache_control":{"type":"ephemeral"}}]}]}`
			path := "/v1/chat/completions"
			if tc.playground {
				path = "/pg/chat/completions"
			}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			common.SetContextKey(c, constant.ContextKeyChannelType, tc.channelType)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
			common.SetContextKey(c, constant.ContextKeyOriginalModel, "chat-alias")
			common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{PassThroughBodyEnabled: tc.channel})
			c.Set("model_mapping", `{"chat-alias":"upstream-model"}`)
			request := &dto.GeneralOpenAIRequest{}
			require.NoError(t, common.UnmarshalBodyReusable(c, request))
			storage, err := common.GetBodyStorage(c)
			require.NoError(t, err)
			t.Cleanup(func() { _ = storage.Close() })
			info := relaycommon.GenRelayInfoOpenAI(c, request)

			apiErr := TextHelper(c, info)

			require.NotNil(t, apiErr)
			assert.Equal(t, http.StatusUnauthorized, apiErr.StatusCode)
			assert.Contains(t, apiErr.Error(), "fixture upstream rejection")
			require.Len(t, captured, 1)
			out := <-captured
			if tc.channelType == constant.ChannelTypeAnthropic {
				assert.Equal(t, "/v1/messages", out.path)
			} else {
				assert.Equal(t, "/v1/chat/completions", out.path)
			}
			if !tc.playground {
				assert.Equal(t, body, string(out.body))
				return
			}
			assert.Equal(t, "upstream-model", ojson.GetBytes(out.body, "model").String())
			assert.Equal(t, int64(123), ojson.GetBytes(out.body, "max_tokens").Int())
			if tc.channelType == constant.ChannelTypeAnthropic {
				assert.Equal(t, "Stable instructions", ojson.GetBytes(out.body, "system.0.text").String())
				assert.Equal(t, "1h", ojson.GetBytes(out.body, "system.0.cache_control.ttl").String())
				assert.Equal(t, "user", ojson.GetBytes(out.body, "messages.0.role").String())
				assert.Equal(t, "ephemeral", ojson.GetBytes(out.body, "messages.0.content.0.cache_control.type").String())
				assert.False(t, ojson.GetBytes(out.body, "prompt_cache_key").Exists())
			} else {
				assert.Equal(t, "playground-conversation", ojson.GetBytes(out.body, "prompt_cache_key").String())
			}
		})
	}
}

func TestImageRequestReservesFinalQuantityBeforeUpstream(t *testing.T) {
	service.InitHttpClient()
	previous := common.GetDiskCacheConfig()
	common.SetDiskCacheConfig(common.DiskCacheConfig{Enabled: true, ThresholdMB: 0, MaxSizeMB: 16, Path: t.TempDir()})
	t.Cleanup(func() { common.SetDiskCacheConfig(previous) })
	for _, tc := range []struct {
		name, body, storedBody                        string
		tiered, passThrough, insufficient, retryReset bool
		// deleted makes the channel override delete the count member.
		deleted       bool
		override      any
		count, status int
		// channelType, model and member are the channel's, the model the
		// request names and the upstream member that carries the count;
		// OpenAI, gpt-image-2 and n when empty.
		channelType   int
		model, member string
	}{
		{name: "top-level count", body: `{"model":"gpt-image-2","n":2,"parameters":{}}`, count: 2},
		{name: "vendor count from the client body", body: `{"model":"flux","prompt":"cat","batch_size":4}`, count: 4,
			channelType: constant.ChannelTypeSiliconFlow, model: "flux", member: "batch_size"},
		{name: "vendor count channel override", body: `{"model":"flux","prompt":"cat","n":1}`, override: 3, count: 3,
			channelType: constant.ChannelTypeSiliconFlow, model: "flux", member: "batch_size"},
		{name: "nested vendor count channel override", body: `{"model":"imagen-4.0-generate-001","prompt":"cat","n":1}`, override: 3, count: 3,
			channelType: constant.ChannelTypeGemini, model: "imagen-4.0-generate-001", member: "parameters.sampleCount"},
		{name: "vendor default when the count member is deleted", body: `{"model":"imagen-4.0-generate-001","prompt":"cat","n":1}`, deleted: true, count: 4,
			channelType: constant.ChannelTypeGemini, model: "imagen-4.0-generate-001", member: "parameters.sampleCount"},
		{name: "vendor count in a nested client member", body: `{"model":"flux","prompt":"cat","input":{"num_outputs":3}}`, count: 3,
			channelType: constant.ChannelTypeReplicate, model: "flux", member: "input.num_outputs"},
		{name: "oversized vendor count rejected", body: `{"model":"flux","prompt":"cat","batch_size":129}`, status: http.StatusBadRequest,
			channelType: constant.ChannelTypeSiliconFlow, model: "flux", member: "batch_size"},
		{name: "legacy channel quantity override", body: `{"model":"gpt-image-2","n":1}`, override: 4, count: 4},
		{name: "expression channel quantity override", body: `{"model":"gpt-image-2","n":1}`, override: 4, count: 4, tiered: true},
		{name: "pass-through quantity", body: `{"model":"gpt-image-2","n":2,"parameters":{}}`, count: 2, passThrough: true},
		{name: "large pass-through file", body: `{"model":"gpt-image-2","image":"` + strings.Repeat("A", 1<<20) + `","n":2}`, count: 2, passThrough: true},
		{name: "pass-through duplicate quantity uses last value", body: `{"model":"gpt-image-2","n":1,"n":2}`, count: 2, passThrough: true},
		{name: "pass-through zero quantity", body: `{"model":"gpt-image-2","n":0}`, count: 1, passThrough: true},
		{name: "pass-through file quantity revalidated", body: `{"model":"gpt-image-2","n":1}`, storedBody: `{"model":"gpt-image-2","n":129}`, passThrough: true, status: http.StatusBadRequest},
		{name: "pass-through vendor count", body: `{"model":"flux","prompt":"cat","batch_size":3}`, count: 3, passThrough: true,
			channelType: constant.ChannelTypeSiliconFlow, model: "flux", member: "batch_size"},
		{name: "pass-through file vendor count revalidated", body: `{"model":"flux","prompt":"cat","batch_size":1}`, storedBody: `{"model":"flux","prompt":"cat","batch_size":129}`, passThrough: true, status: http.StatusBadRequest,
			channelType: constant.ChannelTypeSiliconFlow, model: "flux", member: "batch_size"},
		{name: "oversized override rejected", body: `{"model":"gpt-image-2","n":1}`, override: 129, status: http.StatusBadRequest},
		{name: "insufficient reservation blocks upstream", body: `{"model":"gpt-image-2","n":1}`, override: 4, count: 4, insufficient: true, status: http.StatusForbidden},
		{name: "retry drops the previous attempt's quantity", body: `{"model":"gpt-image-2","n":1}`, count: 1, retryReset: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			received := make(chan []byte, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err == nil {
					received <- body
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadGateway)
				_, _ = io.WriteString(w, `{"error":{"message":"fixture upstream failure","type":"upstream_error"}}`)
			}))
			t.Cleanup(upstream.Close)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(tc.body))
			c.Request.Header.Set("Content-Type", "application/json")
			channelType, model, member := cmp.Or(tc.channelType, constant.ChannelTypeOpenAI), cmp.Or(tc.model, "gpt-image-2"), cmp.Or(tc.member, "n")
			common.SetContextKey(c, constant.ContextKeyChannelType, channelType)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
			common.SetContextKey(c, constant.ContextKeyChannelKey, "fixture-key")
			common.SetContextKey(c, constant.ContextKeyOriginalModel, model)
			common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{PassThroughBodyEnabled: tc.passThrough})
			if tc.override != nil {
				common.SetContextKey(c, constant.ContextKeyChannelParamOverride, map[string]any{"operations": []any{map[string]any{"path": member, "mode": "set", "value": tc.override}}})
			}
			if tc.deleted {
				common.SetContextKey(c, constant.ContextKeyChannelParamOverride, map[string]any{"operations": []any{map[string]any{"path": member, "mode": "delete"}}})
			}
			request, err := helper.GetAndValidOpenAIImageRequest(c, relayconstant.RelayModeImagesGenerations)
			require.NoError(t, err)
			if tc.storedBody != "" {
				common.CleanupBodyStorage(c)
				storage, err := common.CreateBodyStorage([]byte(tc.storedBody))
				require.NoError(t, err)
				c.Set(common.KeyBodyStorage, storage)
			}
			reservation := &imageReservation{held: 20000, limit: 500000}
			if tc.insufficient {
				reservation.limit = reservation.held
			}
			info := &relaycommon.RelayInfo{Request: request, OriginModelName: model, RelayMode: relayconstant.RelayModeImagesGenerations,
				RequestURLPath: c.Request.URL.Path, Billing: reservation,
				PriceData: hosttypes.PriceData{UsePrice: true, ModelPrice: 0.04, GroupRatioInfo: hosttypes.GroupRatioInfo{GroupRatio: 1}},
			}
			if tc.tiered {
				expr := `tier("image", fixed(0.04)) * image_count`
				info.TieredBillingSnapshot = &billingexpr.BillingSnapshot{BillingMode: "tiered_expr", ExprString: expr, ExprHash: billingexpr.ExprHashString(expr), GroupRatio: 1, QuotaPerUnit: common.QuotaPerUnit, EstimatedImageCount: common.GetPointer(1)}
				info.BillingRequestInput = &billingexpr.RequestInput{Body: []byte(tc.body), ImageCount: common.GetPointer(1)}
				info.PriceData.UsePrice = false
			}
			if tc.retryReset {
				reservation.held = 80000
				info.PriceData.AddOtherRatio("n", 4)
				info.BillingImageCount = common.GetPointer(3)
			}
			apiErr := ImageHelper(c, info)
			require.NotNil(t, apiErr)
			if tc.status != 0 {
				assert.Equal(t, tc.status, apiErr.StatusCode)
				assert.Empty(t, received, "no upstream submission before quantity validation and reservation")
				return
			}
			assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
			require.Len(t, received, 1)
			body := <-received
			switch {
			case tc.deleted:
				assert.False(t, ojson.GetBytes(body, member).Exists(), string(body))
			case tc.passThrough:
				assert.Equal(t, tc.body, string(body))
			default:
				assert.Equal(t, int64(tc.count), ojson.GetBytes(body, member).Int())
			}
			assert.Equal(t, tc.count*20000, info.PriceData.QuotaToPreConsume)
			assert.GreaterOrEqual(t, reservation.held, info.PriceData.QuotaToPreConsume)
			assert.Nil(t, info.BillingImageCount)
			if tc.tiered {
				assert.Equal(t, tc.body, string(info.BillingRequestInput.Body))
				assert.Equal(t, 1, *info.BillingRequestInput.ImageCount)
			}
		})
	}
}

func TestOptInSafeToolLossRejectedAsBadRequestWithAdminDiagnostics(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	info := &relaycommon.RelayInfo{
		OriginModelName: "gpt-4o",
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "gpt-4o",
			ChannelOtherSettings: dto.ChannelOtherSettings{
				ToolLossPolicy: string(types.ConversionLossPolicySafe),
			},
		},
	}

	tools, err := common.Marshal([]map[string]any{{"codeExecution": map[string]any{}}})
	require.NoError(t, err)
	req := &dto.GeminiChatRequest{
		Contents: []dto.GeminiChatContent{
			{Role: "user", Parts: []dto.GeminiPart{{Text: "run this"}}},
		},
		Tools: tools,
	}

	result, convErr := service.ConvertRequest(c, info, types.RelayFormatOpenAI, req)
	require.Error(t, convErr)
	var loss *types.ConversionLossError
	require.ErrorAs(t, convErr, &loss)
	require.NotEmpty(t, loss.Diagnostics)
	require.NotNil(t, result)

	apiErr := newConvertRequestFailedError(c, info, convErr)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
	assert.Equal(t, types.ErrorCodeConvertRequestFailed, apiErr.GetErrorCode())
	assert.True(t, types.IsSkipRetryError(apiErr))

	diagnostics := info.ConversionDiagnostics()
	require.NotEmpty(t, diagnostics)
	assert.True(t, hasHostDiagnosticCode(diagnostics, "unsupported_hosted_tool"))

	other := service.GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1)
	adminInfo, ok := other.Snapshot()["admin_info"].(map[string]any)
	require.True(t, ok)
	require.Contains(t, adminInfo, "conversion_diagnostics")
}

func TestUnknownModelModifierIsBadRequestWithoutRetry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	info := &relaycommon.RelayInfo{
		OriginModelName: "m@thinkin:on",
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "m@thinkin:on",
		},
	}
	err := helper.ApplyReasoningModelSuffix(c, info)
	require.Error(t, err)
	require.True(t, kitreasoning.IsClientError(err))
	assert.Contains(t, err.Error(), `unsupported model modifier "thinkin"`)
	assert.Contains(t, err.Error(), "re:")

	apiErr := newConvertRequestFailedError(c, info, err)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
	assert.Equal(t, types.ErrorCodeConvertRequestFailed, apiErr.GetErrorCode())
	assert.True(t, types.IsSkipRetryError(apiErr))
}

func hasHostDiagnosticCode(diagnostics []types.ConversionDiagnostic, code string) bool {
	for _, diagnostic := range diagnostics {
		if diagnostic.Code == code {
			return true
		}
	}
	return false
}

func TestGeminiThinkingControlsConvertBestEffort(t *testing.T) {
	gin.SetMode(gin.TestMode)
	settings := model_setting.GetGeminiSettings()
	originalAdapter := settings.ThinkingAdapterEnabled
	t.Cleanup(func() { settings.ThinkingAdapterEnabled = originalAdapter })

	t.Run("openai thinking_budget on gemini 3 becomes thinkingLevel", func(t *testing.T) {
		settings.ThinkingAdapterEnabled = false
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		req := &dto.GeneralOpenAIRequest{
			Model:     "gemini-3.1-pro-preview-thinking",
			Messages:  []dto.Message{{Role: "user", Content: "hello"}},
			ExtraBody: []byte(`{"google":{"thinking_config":{"thinking_budget":8192}}}`),
		}
		info := &relaycommon.RelayInfo{
			RelayFormat:     types.RelayFormatOpenAI,
			OriginModelName: "gemini-3.1-pro-preview-thinking",
			Request:         req,
			ChannelMeta:     &relaycommon.ChannelMeta{UpstreamModelName: "gemini-3.1-pro-preview"},
		}
		require.NoError(t, helper.ApplyReasoningModelSuffix(c, info, req))

		result, err := service.ConvertRequest(c, info, types.RelayFormatGemini, req)
		require.NoError(t, err)
		converted, ok := result.Value.(*dto.GeminiChatRequest)
		require.True(t, ok)
		require.NotNil(t, converted.GenerationConfig.ThinkingConfig)
		assert.Equal(t, "medium", converted.GenerationConfig.ThinkingConfig.ThinkingLevel)
		assert.Nil(t, converted.GenerationConfig.ThinkingConfig.ThinkingBudget)
		assert.True(t, hasHostDiagnosticCode(info.ConversionDiagnostics(), "gemini_budget_to_level"))
	})

	t.Run("thinking alias with native thinking_level keeps the level", func(t *testing.T) {
		settings.ThinkingAdapterEnabled = true
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		req := &dto.GeneralOpenAIRequest{
			Model:     "gemini-3.1-pro-preview-thinking",
			Messages:  []dto.Message{{Role: "user", Content: "hello"}},
			ExtraBody: []byte(`{"google":{"thinking_config":{"thinking_level":"low"}}}`),
		}
		info := &relaycommon.RelayInfo{
			RelayFormat:     types.RelayFormatOpenAI,
			OriginModelName: "gemini-3.1-pro-preview-thinking",
			Request:         req,
			ChannelMeta:     &relaycommon.ChannelMeta{UpstreamModelName: "gemini-3.1-pro-preview-thinking"},
		}
		require.NoError(t, helper.ApplyReasoningModelSuffix(c, info, req))
		assert.Equal(t, "gemini-3.1-pro-preview", info.UpstreamModelName)

		result, err := service.ConvertRequest(c, info, types.RelayFormatGemini, req)
		require.NoError(t, err)
		converted, ok := result.Value.(*dto.GeminiChatRequest)
		require.True(t, ok)
		require.NotNil(t, converted.GenerationConfig.ThinkingConfig)
		assert.Equal(t, "low", converted.GenerationConfig.ThinkingConfig.ThinkingLevel)
		assert.Nil(t, converted.GenerationConfig.ThinkingConfig.ThinkingBudget)
	})

	t.Run("gemini thinkingBudget converts to openai reasoning_effort", func(t *testing.T) {
		settings.ThinkingAdapterEnabled = false
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-3.1-pro-preview:generateContent", nil)
		budget := 8192
		req := &dto.GeminiChatRequest{
			Contents: []dto.GeminiChatContent{{Role: "user", Parts: []dto.GeminiPart{{Text: "hello"}}}},
			GenerationConfig: dto.GeminiChatGenerationConfig{
				ThinkingConfig: &dto.GeminiThinkingConfig{ThinkingBudget: &budget},
			},
		}
		info := &relaycommon.RelayInfo{
			RelayFormat:     types.RelayFormatGemini,
			OriginModelName: "gemini-3.1-pro-preview",
			Request:         req,
			ChannelMeta:     &relaycommon.ChannelMeta{UpstreamModelName: "gpt-5"},
		}

		result, err := service.ConvertRequest(c, info, types.RelayFormatOpenAI, req)
		require.NoError(t, err)
		converted, ok := result.Value.(*dto.GeneralOpenAIRequest)
		require.True(t, ok)
		assert.Equal(t, "medium", converted.ReasoningEffort)
		assert.True(t, hasHostDiagnosticCode(info.ConversionDiagnostics(), "gemini_budget_to_level"))
	})
}

// An Ali image model the alibaba task plugin does not claim is rejected by the
// adaptor with a classified 400 that skips retries. ImageHelper must surface
// that classification unchanged instead of wrapping it into a retryable
// conversion failure that other channels would then be asked to serve.
func TestImageHelperKeepsAdaptorClassifiedConvertError(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(`{"model":"wanx-style-repaint-v1","prompt":"a cat"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeAli)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, "https://dashscope.invalid")
	request, err := helper.GetAndValidOpenAIImageRequest(c, relayconstant.RelayModeImagesGenerations)
	require.NoError(t, err)
	info := &relaycommon.RelayInfo{Request: request, OriginModelName: "wanx-style-repaint-v1", RelayMode: relayconstant.RelayModeImagesGenerations,
		RequestURLPath: c.Request.URL.Path, Billing: &imageReservation{limit: 500000},
		PriceData: hosttypes.PriceData{UsePrice: true, ModelPrice: 0.04, GroupRatioInfo: hosttypes.GroupRatioInfo{GroupRatio: 1}},
	}

	apiErr := ImageHelper(c, info)

	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
	assert.Equal(t, types.ErrorCodeInvalidRequest, apiErr.GetErrorCode())
	assert.True(t, types.IsSkipRetryError(apiErr), "other channels must not be asked to serve the same name")
	assert.Contains(t, apiErr.Error(), "not served by the alibaba task plugin")
}

// Image request failures the gateway raises before contacting the upstream are
// request errors: a conversion the adaptor rejects, and a channel override
// condition that meets a request value of another type. Neither may be retried
// on other channels nor count as a channel error that could disable the
// channel.
func TestImageHelperLocalFailuresAreRequestErrors(t *testing.T) {
	for _, tc := range []struct {
		name        string
		channelType int
		override    map[string]any
		code        types.ErrorCode
		status      int
	}{
		{name: "adaptor conversion failure", channelType: constant.ChannelTypeAnthropic, code: types.ErrorCodeConvertRequestFailed, status: http.StatusInternalServerError},
		{
			name:        "override condition meets a request value of another type",
			channelType: constant.ChannelTypeOpenAI,
			override: map[string]any{"operations": []any{map[string]any{
				"path": "size", "mode": "set", "value": "1024x1024",
				"conditions": []any{map[string]any{"path": "quality", "mode": "gt", "value": 1}},
			}}},
			code:   types.ErrorCodeInvalidRequest,
			status: http.StatusBadRequest,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(`{"model":"gpt-image-2","prompt":"a cat","quality":"high"}`))
			c.Request.Header.Set("Content-Type", "application/json")
			common.SetContextKey(c, constant.ContextKeyChannelType, tc.channelType)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, "https://upstream.invalid")
			common.SetContextKey(c, constant.ContextKeyChannelKey, "fixture-key")
			common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-image-2")
			if tc.override != nil {
				common.SetContextKey(c, constant.ContextKeyChannelParamOverride, tc.override)
			}
			request, err := helper.GetAndValidOpenAIImageRequest(c, relayconstant.RelayModeImagesGenerations)
			require.NoError(t, err)
			info := &relaycommon.RelayInfo{Request: request, OriginModelName: "gpt-image-2", RelayMode: relayconstant.RelayModeImagesGenerations,
				RequestURLPath: c.Request.URL.Path, Billing: &imageReservation{limit: 500000},
				PriceData: hosttypes.PriceData{UsePrice: true, ModelPrice: 0.04, GroupRatioInfo: hosttypes.GroupRatioInfo{GroupRatio: 1}},
			}

			apiErr := ImageHelper(c, info)

			require.NotNil(t, apiErr)
			assert.Equal(t, tc.code, apiErr.GetErrorCode())
			assert.Equal(t, tc.status, apiErr.StatusCode)
			assert.False(t, types.IsChannelError(apiErr))
			assert.True(t, types.IsSkipRetryError(apiErr), "the same request fails the same way on every channel")
			assert.Equal(t, "local", service.RelayErrorSource(apiErr))
		})
	}
}
