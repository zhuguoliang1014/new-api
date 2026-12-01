package relay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relay/requestplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"

	"github.com/gin-gonic/gin"
)

// outboundImageCounter is an image adaptor whose upstream body carries the
// image count in a member other than n. OutboundImageCount reads the count
// from that body, nil when the member is absent.
type outboundImageCounter interface {
	OutboundImageCount(body []byte) (*uint, error)
}

// Once an image has been submitted, losing the downstream connection must not
// stop reading the paid upstream result. Discard further client writes while
// allowing response handlers to finish usage collection and settlement.
type imageSettlementWriter struct {
	gin.ResponseWriter
	clientContext context.Context
	disconnected  atomic.Bool
	recovery      *service.ImageRecovery
}

func (w *imageSettlementWriter) Write(p []byte) (int, error) {
	w.recovery.Write(p)
	if w.recovery != nil {
		return len(p), nil
	}
	if w.clientContext.Err() != nil {
		w.disconnected.Store(true)
	}
	if !w.disconnected.Load() {
		n, err := w.ResponseWriter.Write(p)
		if err != nil || n != len(p) {
			w.disconnected.Store(true)
		}
	}
	return len(p), nil
}

func (w *imageSettlementWriter) WriteString(s string) (int, error) {
	w.recovery.Write(common.StringToByteSlice(s))
	if w.recovery != nil {
		return len(s), nil
	}
	if w.clientContext.Err() != nil {
		w.disconnected.Store(true)
	}
	if !w.disconnected.Load() {
		n, err := w.ResponseWriter.WriteString(s)
		if err != nil || n != len(s) {
			w.disconnected.Store(true)
		}
	}
	return len(s), nil
}

func (w *imageSettlementWriter) Flush() {
	_ = w.FlushError()
}

func (w *imageSettlementWriter) FlushError() error {
	if w.recovery != nil {
		return nil
	}
	if w.clientContext.Err() != nil {
		w.disconnected.Store(true)
	}
	if !w.disconnected.Load() {
		if err := http.NewResponseController(w.ResponseWriter).Flush(); err != nil {
			w.disconnected.Store(true)
		}
	}
	return nil
}

func (w *imageSettlementWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func ImageHelper(c *gin.Context, info *relaycommon.RelayInfo) (newAPIError *types.NewAPIError) {
	info.InitChannelMeta(c)
	info.BillingImageCount = nil
	info.ImageRequestCount = 0

	imageReq, ok := info.Request.(*dto.ImageRequest)
	if !ok {
		return types.NewErrorWithStatusCode(fmt.Errorf("invalid request type, expected dto.ImageRequest, got %T", info.Request), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	request, err := common.DeepCopy(imageReq)
	if err != nil {
		return types.NewError(fmt.Errorf("failed to copy request to ImageRequest: %w", err), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	err = helper.ModelMappedHelper(c, info, request)
	if err != nil {
		return types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
	}

	adaptor := GetAdaptor(info.ApiType)
	if adaptor == nil {
		return types.NewError(fmt.Errorf("invalid api type: %d", info.ApiType), types.ErrorCodeInvalidApiType, types.ErrOptionWithSkipRetry())
	}
	adaptor.Init(info)
	imageCount, err := request.ImageCount(false)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	var requestBody io.Reader
	var jsonData []byte
	var outbound struct {
		N *uint `json:"n"`
	}
	validateQuantity := false

	// Agent-mode requests are normalized on the server and must never forward
	// client-controlled model fields through a channel's pass-through path.
	playgroundRequest := common.GetContextKeyString(c, constant.ContextKeyPlaygroundModel) != ""
	geminiImage := info.ChannelType == constant.ChannelTypeGemini && strings.HasPrefix(info.GetUpstreamModelName(), "gemini-") && common.IsImageGenerationModel(info.GetUpstreamModelName())
	if !playgroundRequest && !geminiImage && (model_setting.GetGlobalSettings().PassThroughRequestEnabled || info.ChannelSetting.PassThroughBodyEnabled) {
		storage, err := common.GetBodyStorage(c)
		if err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
		if newAPIError = requestplugin.PassThrough(c, info, storage); newAPIError != nil {
			return newAPIError
		}
		if !strings.Contains(c.Request.Header.Get("Content-Type"), "multipart/form-data") {
			counter, countsOwnMember := adaptor.(outboundImageCounter)
			switch {
			case countsOwnMember:
				// The adaptor sends the count in its own member, which only
				// it can read, so it reads the whole body.
				var raw []byte
				raw, err = storage.Bytes()
				if err == nil {
					err = common.Unmarshal(raw, &outbound)
				}
				if err == nil {
					outbound.N, err = counter.OutboundImageCount(raw)
				}
			case storage.IsDisk():
				reader, readErr := storage.NewReader()
				if readErr != nil {
					return types.NewErrorWithStatusCode(readErr, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
				}
				err = common.DecodeJsonBody(reader, &outbound)
				_ = reader.Close()
			default:
				var raw []byte
				raw, err = storage.Bytes()
				if err == nil {
					err = common.Unmarshal(raw, &outbound)
				}
			}
			if err != nil {
				return types.NewErrorWithStatusCode(fmt.Errorf("invalid image billing parameters: %w", err), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
			}
			validateQuantity = true
			if common.DebugEnabled {
				if raw, readErr := storage.Bytes(); readErr == nil {
					logger.LogDebug(c, "image request body: %s", raw)
				}
			}
		}
		requestBody = common.NewReplayableBodyReader(storage)
	} else {
		convertedRequest, err := adaptor.ConvertImageRequest(c, info, *request)
		if err != nil {
			// An adaptor that already classified its rejection (status code
			// and retry policy) keeps that classification instead of being
			// downgraded to a retryable conversion failure.
			var apiErr *types.NewAPIError
			if errors.As(err, &apiErr) {
				return apiErr
			}
			return types.NewError(err, types.ErrorCodeConvertRequestFailed)
		}
		relaycommon.AppendRequestConversionFromRequest(info, convertedRequest)

		switch convertedRequest.(type) {
		case *bytes.Buffer:
			if newAPIError = requestplugin.PassThrough(c, info, nil); newAPIError != nil {
				return newAPIError
			}
			requestBody = convertedRequest.(io.Reader)
		default:
			jsonData, err = common.Marshal(convertedRequest)
			if err != nil {
				return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
			}

			if jsonData, newAPIError = requestplugin.Outbound(c, info, jsonData); newAPIError != nil {
				return newAPIError
			}
			// apply param override
			if len(info.ParamOverride) > 0 {
				jsonData, err = relaycommon.ApplyParamOverrideWithRelayInfo(jsonData, info)
				if err != nil {
					return newAPIErrorFromParamOverride(err)
				}
			}
			if newAPIError = requestplugin.Egress(c, info, jsonData); newAPIError != nil {
				return newAPIError
			}

		}
	}
	if jsonData != nil {
		// This is a different trust boundary from ingress: channel overrides
		// and request plugins can change the quantity actually submitted, in
		// n or in the member the adaptor sends it in.
		err := common.Unmarshal(jsonData, &outbound)
		if counter, ok := adaptor.(outboundImageCounter); ok && err == nil {
			outbound.N, err = counter.OutboundImageCount(jsonData)
		}
		if err != nil {
			return types.NewErrorWithStatusCode(fmt.Errorf("invalid image billing parameters: %w", err), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
		validateQuantity = true
	}
	if validateQuantity {
		// Validate the count in the body sent upstream, including channel overrides.
		quantityRequest := dto.ImageRequest{N: outbound.N}
		if geminiImage {
			var native dto.GeminiChatRequest
			if common.Unmarshal(jsonData, &native) != nil || native.GenerationConfig.CandidateCount == nil || *native.GenerationConfig.CandidateCount != 1 || outbound.N != nil && *outbound.N != 1 {
				return types.NewErrorWithStatusCode(errors.New("Gemini image generation requires one candidate"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
			}
		}
		if quantityRequest.N == nil {
			quantityRequest.N = common.GetPointer(uint(imageCount))
		}
		imageCount, err = quantityRequest.ImageCount(false)
		if err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
	}
	if jsonData != nil {
		logger.LogDebug(c, "image request body: %s", jsonData)
		body, closer, err := relaycommon.NewOutboundJSONBody(jsonData)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}
		defer closer.Close()
		requestBody = body
	}

	if billingErr := service.PrepareImageBillingForRequest(c, info, imageCount); billingErr != nil {
		return billingErr
	}
	recovery, recoveryErr := service.BeginImageRecovery(info, imageReq)
	if recoveryErr != nil {
		return types.NewErrorWithStatusCode(recoveryErr, types.ErrorCodeBadResponse, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
	}
	defer recovery.Abort()
	if recovery != nil {
		c.Header("X-Image-Result-ID", info.RequestId)
		c.Header("X-Image-Result-URL", "/v1/images/results/"+info.RequestId)
		c.Writer.Header().Add("Access-Control-Expose-Headers", "X-Image-Result-ID, X-Image-Result-URL")
	}

	statusCodeMappingStr := c.GetString("status_code_mapping")
	clientRequest, clientWriter := c.Request, c.Writer
	if err := clientRequest.Context().Err(); err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCode("request_cancelled"), 499, types.ErrOptionWithSkipRetry())
	}
	// Images can keep generating (and charging) after client cancellation.
	// Preserve request values but give submission, result reading and settlement
	// a server-owned lifetime. The configured relay timeout remains effective;
	// bound it here as well when the shared HTTP client has no timeout.
	timeout := 30 * time.Minute
	if common.RelayTimeout > 0 {
		timeout = time.Duration(common.RelayTimeout) * time.Second
	}
	deadline := time.Now().Add(timeout)
	// Internal callers such as the studio worker already have a server-owned
	// deadline. Detaching cancellation must not extend that processing budget.
	if parentDeadline, ok := clientRequest.Context().Deadline(); ok && parentDeadline.Before(deadline) {
		deadline = parentDeadline
	}
	settlementContext, cancel := context.WithDeadline(context.WithoutCancel(clientRequest.Context()), deadline)
	writer := &imageSettlementWriter{ResponseWriter: clientWriter, clientContext: clientRequest.Context(), recovery: recovery}
	upstreamRejected := false
	c.Request, c.Writer = clientRequest.WithContext(settlementContext), writer
	defer func() {
		cancel()
		c.Request, c.Writer = clientRequest, clientWriter
		if writer.disconnected.Load() || clientRequest.Context().Err() != nil {
			c.Set("image_client_disconnected", true)
		}
		// Only a definite rejection can use the normal retry policy. A timeout,
		// 5xx or malformed answer may follow an accepted, paid generation.
		// Also avoid starting a replacement after the client has gone away.
		if newAPIError != nil && (!upstreamRejected || clientRequest.Context().Err() != nil || writer.disconnected.Load()) {
			types.ErrOptionWithSkipRetry()(newAPIError)
		}
	}()

	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		return types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError)
	}
	var httpResp *http.Response
	if resp != nil {
		httpResp = resp.(*http.Response)
		info.IsStream = info.IsStream || strings.HasPrefix(httpResp.Header.Get("Content-Type"), "text/event-stream")
		if httpResp.StatusCode != http.StatusOK {
			if httpResp.StatusCode == http.StatusCreated && info.ApiType == constant.APITypeReplicate {
				// replicate channel returns 201 Created when using Prefer: wait, treat it as success.
				httpResp.StatusCode = http.StatusOK
			} else {
				// Classify the actual upstream status before administrator mappings.
				// In particular, 408/499 and proxy 5xx responses do not prove that
				// the provider stopped generating or did not charge.
				switch httpResp.StatusCode {
				case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
					http.StatusNotFound, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType,
					http.StatusUnprocessableEntity, http.StatusTooManyRequests:
					upstreamRejected = true
				}
				newAPIError = service.RelayErrorHandler(c.Request.Context(), httpResp, false)
				// reset status code 重置状态码
				service.ResetStatusCode(newAPIError, statusCodeMappingStr)
				return newAPIError
			}
		}
	}

	usage, newAPIError := adaptor.DoResponse(c, httpResp, info)
	if writer.disconnected.Load() || clientRequest.Context().Err() != nil {
		c.Set("image_client_disconnected", true)
	}
	if newAPIError != nil {
		// reset status code 重置状态码
		service.ResetStatusCode(newAPIError, statusCodeMappingStr)
		return newAPIError
	}
	if err := recovery.Commit(settlementContext, c.Writer.Header().Get("Content-Type")); err != nil {
		// The captured success was not delivered. Its entity headers must not
		// constrain the JSON error that the controller returns instead.
		c.Writer.Header().Del("Content-Length")
		c.Writer.Header().Del("Content-Type")
		return types.NewErrorWithStatusCode(err, types.ErrorCodeBadResponse, http.StatusInternalServerError, types.ErrOptionWithSkipRetry())
	}
	if recovery != nil {
		c.Set("image_recovery_id", info.RequestId)
		c.Set("image_recovery_expires_at", recovery.ExpiresAt())
	}

	// The log content shows the settled count: the count the handler derived
	// from the upstream response when it did, otherwise the reserved quantity.
	imageN := info.RequestedImageCount()
	if info.BillingImageCount != nil {
		imageN = *info.BillingImageCount
	} else if count, ok := info.PriceData.OtherRatios()["n"]; ok && info.PriceData.UsePrice && count >= 1 && count <= dto.MaxImageN {
		imageN = common.QuotaRound(count)
	}

	if usage.(*dto.Usage).TotalTokens == 0 {
		usage.(*dto.Usage).TotalTokens = 1
	}
	if usage.(*dto.Usage).PromptTokens == 0 {
		usage.(*dto.Usage).PromptTokens = 1
	}

	quality := request.Quality
	if quality == "" {
		quality = "standard"
	}

	var logContent []*common.Message

	if len(request.Size) > 0 {
		logContent = append(logContent, common.NewMessage("Size {{size}}", map[string]any{"size": request.Size}))
	}
	if len(quality) > 0 {
		logContent = append(logContent, common.NewMessage("Quality {{quality}}", map[string]any{"quality": quality}))
	}
	if imageN > 0 {
		logContent = append(logContent, common.NewMessage("Image count {{count}}", map[string]any{"count": imageN}))
	}

	service.PostTextConsumeQuota(c, info, usage.(*dto.Usage), logContent)
	if recovery != nil && clientRequest.Context().Err() == nil {
		// Do not deliver a successful synchronous reply until its images are
		// safely archived. Replaying stored bytes here is delivery, not a new
		// generation or billing attempt.
		if err := recovery.Deliver(clientWriter); err != nil {
			logger.LogError(c, common.LogText("failed to copy response body: %s", err.Error()))
		}
	}
	return nil
}
