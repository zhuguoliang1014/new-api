package controller

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const desktopFlow = "desktop_pkce_v1"

func desktopScopes() []string {
	return []string{"api_key:read", "api_key:reveal", "api_key:write", "profile:read", "wallet:read"}
}

type desktopAuthorization struct {
	service.AuthIdentity
	Desktop   string `json:"desktop"`
	ExpiresAt int64  `json:"expires_at"`
}

func desktopNonce(s string) bool {
	if len(s) != 43 || strings.ContainsAny(s, "\r\n") {
		return false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	return err == nil && len(b) == 32
}

// The browser may only return a short-lived code to a fixed loopback path.
// The public request binds S256, state, port and platform to the same proof.
func parseDesktopRequest(s string) (challenge, platform string, ok bool) {
	parts := strings.Split(s, ".")
	if len(parts) != 4 || !desktopNonce(parts[0]) || !desktopNonce(parts[1]) {
		return
	}
	port, err := strconv.ParseUint(parts[2], 10, 16)
	if err != nil || port < 1024 || strconv.FormatUint(port, 10) != parts[2] || (parts[3] != "macOS" && parts[3] != "Windows") {
		return
	}
	return parts[0], parts[3], true
}

func AuthorizeDesktop(c *gin.Context) {
	identity, ok := requireBrowserSession(c)
	if !ok {
		return
	}
	var input struct {
		Desktop   string `json:"desktop"`
		ExpiresAt int64  `json:"expires_at"`
	}
	if common.DecodeJson(c.Request.Body, &input) != nil {
		writeAccessTokenError(c, 400, "INVALID_REQUEST", "Invalid request body.")
		return
	}
	_, _, valid := parseDesktopRequest(input.Desktop)
	lifetime := input.ExpiresAt - common.GetTimestamp()
	if !valid || lifetime < accessTokenMinLifetimeSecs || lifetime > 91*86400 {
		writeAccessTokenError(c, 400, "INVALID_REQUEST", "Invalid request body.")
		return
	}
	scopes, err := service.NormalizeAccessTokenScopes(identity.UserID, c.GetInt("role"), desktopScopes())
	if err != nil {
		writeAccessTokenError(c, 403, "ACCESS_TOKEN_SCOPE_FORBIDDEN", "You cannot grant one or more of these permissions.")
		return
	}
	context, err := common.Marshal(service.AccessTokenGenerateContext{Scopes: scopes, ExpiresAt: input.ExpiresAt, Desktop: input.Desktop})
	if err != nil {
		writeSecurityOperationError(c, err)
		return
	}
	if middleware.RequireSecurityProof(c, service.VerificationOperation{Scope: service.VerificationScopeAccessTokenGenerate, Context: context}) == nil {
		return
	}
	payload, err := common.Marshal(desktopAuthorization{identity, input.Desktop, input.ExpiresAt})
	if err != nil {
		writeSecurityOperationError(c, err)
		return
	}
	code, _, err := model.CreateAuthFlow(model.AuthFlowCreate{Purpose: desktopFlow, UserId: identity.UserID, SessionId: identity.SessionID, Payload: string(payload), ExpiresAt: time.Now().Add(90 * time.Second)})
	if err != nil {
		writeSecurityOperationError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"code": code})
}

// ExchangeDesktop is intentionally unauthenticated. A single-use code AND
// the verifier held by the initiating app are required. No cookie is accepted.
func ExchangeDesktop(c *gin.Context) {
	var input struct {
		Code     string `json:"code"`
		Verifier string `json:"verifier"`
		Desktop  string `json:"desktop"`
	}
	reject := func() {
		writeAccessTokenError(c, http.StatusBadRequest, "DESKTOP_GRANT_INVALID", "Invalid request body.")
	}
	if common.DecodeJson(c.Request.Body, &input) != nil || !desktopNonce(input.Verifier) || !desktopNonce(input.Code) {
		reject()
		return
	}
	challenge, platform, valid := parseDesktopRequest(input.Desktop)
	digest := sha256.Sum256([]byte(input.Verifier))
	if !valid || subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(digest[:])), []byte(challenge)) != 1 {
		reject()
		return
	}
	suffix, err := common.GenerateRandomCharsKey(43)
	if err != nil {
		writeSecurityOperationError(c, err)
		return
	}
	raw := model.AccessTokenPrefix + suffix
	token := &model.UserAccessToken{Name: "AiProxy Desktop · " + platform, TokenHash: model.AccessTokenFingerprint(raw), TokenHint: model.AccessTokenHint(raw)}
	if err = token.SetScopes(desktopScopes()); err != nil {
		writeSecurityOperationError(c, err)
		return
	}
	_, err = model.ConsumeAuthFlowWithAction(input.Code, model.AuthFlowMatch{Purpose: desktopFlow}, func(tx *gorm.DB, flow *model.AuthFlow) error {
		var grant desktopAuthorization
		if common.UnmarshalJsonStr(flow.Payload, &grant) != nil || grant.Desktop != input.Desktop || grant.UserID != flow.UserId || grant.SessionID != flow.SessionId || grant.ExpiresAt <= common.GetTimestamp() {
			return model.ErrAuthFlowInvalid
		}
		if err := model.ValidateAuthSessionWithTx(tx, grant.AuthIdentity); err != nil {
			return err
		}
		token.ExpiresAt = grant.ExpiresAt
		return model.CreateUserAccessTokenWithTx(tx, grant.UserID, token, service.AccessTokenMaxPerUser)
	})
	if errors.Is(err, model.ErrAccessTokenLimit) {
		writeAccessTokenError(c, 400, "ACCESS_TOKEN_LIMIT", "You can create at most {{count}} access tokens", map[string]any{"count": service.AccessTokenMaxPerUser})
		return
	}
	if err != nil {
		reject()
		return
	}
	recordUserSecurityAudit(c, token.UserId, "access_token.generate", map[string]any{"token_id": token.Id, "name": token.Name, "scopes": desktopScopes(), "expires_at": token.ExpiresAt, "token_ref": token.TokenHash})
	common.ApiSuccess(c, gin.H{"token": raw})
}

// Only expose models where the selected group can serve the protocol. A
// model-wide union can otherwise leak another group's incompatible endpoints.
func DesktopModels(c *gin.Context) {
	userGroup := c.GetString("group")
	visible := service.GetUserVisibleGroups(userGroup)
	groups := make([]string, 0, len(visible))
	for g := range visible {
		if service.IsUserSelectableGroup(userGroup, g) {
			groups = append(groups, g)
		}
	}
	abilities, err := model.DesktopAbilities(groups)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	unpriced := requestModelListPolicy(c).acceptUnsetPrice
	abilities = slices.DeleteFunc(abilities, func(a model.AbilityWithChannel) bool {
		return common.IsImageGenerationModel(a.Model) || a.ChannelType <= 0 || (!unpriced && !helper.HasModelBillingConfig(a.Model))
	})
	routes := model.DesktopModelRoutes(abilities)
	ratios := make(map[string]float64)
	for _, r := range routes {
		ratios[r.Group] = service.GetUserGroupRatio(userGroup, r.Group)
	}
	common.ApiSuccess(c, gin.H{"routes": routes, "ratios": ratios})
}

// ListModels has already applied this key's group, model and pricing filters.
// Never return the underlying groups, account or sibling keys to a key holder.
func listDesktopKeyModels(c *gin.Context, groups, names []string) {
	c.Header("Cache-Control", "private, no-store")
	allowed := make(map[string]bool, len(names))
	for _, name := range names {
		allowed[name] = true
	}
	abilities, err := model.DesktopAbilities(groups)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	selected := abilities[:0]
	for _, a := range abilities {
		if allowed[a.Model] && slices.Contains(groups, a.Group) && !common.IsImageGenerationModel(a.Model) && a.ChannelType > 0 {
			a.Group = "" // intersect the protocols of every possible auto group
			selected = append(selected, a)
		}
	}
	routes := model.DesktopModelRoutes(selected)
	if c.Query("codex") == "1" {
		listDesktopCodexModels(c, routes)
		return
	}
	items := make([]dto.OpenAIModels, 0, len(names))
	for _, route := range routes {
		items = append(items, dto.OpenAIModels{Id: route.Model, Object: "model", SupportedEndpointTypes: route.Protocols})
	}
	c.JSON(http.StatusOK, gin.H{"object": "list", "data": items})
}
