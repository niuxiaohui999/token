package handler

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/smarttoken-foundry/stf/internal/pkg/response"
	"github.com/smarttoken-foundry/stf/internal/repository"
	"github.com/smarttoken-foundry/stf/internal/service"
	middleware2 "github.com/smarttoken-foundry/stf/internal/server/middleware"
)

// 桌面 Agent 一次授权接入（浏览器授权 + 本地回调）。
//
// 流程（详见 STF桌面Agent接入指南）：
//  1. 桌面程序监听 127.0.0.1:<port>，打开 /desktop-auth?app_name=&device_id=&redirect_uri=&state=
//  2. 用户在 STF 授权页点「同意」→ POST /api/v1/desktop/authorize/consent（需登录）
//  3. 服务端落一次性 code（库内只存 SHA-256，5 分钟），返回带 code 的回跳 URL
//  4. 桌面程序 POST /api/v1/desktop/exchange（公开，凭 code + device_id）
//     → 拿到账户余额 + 该设备专属 API Key（明文仅此一次）
//  5. 之后 GET /v1/models、POST /v1/chat/completions、GET /v1/me 全走网关，用量自动记账
//
// 与 S2S 的边界：S2S 是管理员预配令牌、给下游系统批量开号；这里只服务"用户本人授权自己的桌面端"。

const (
	desktopAuthCodeTTL      = 5 * time.Minute
	desktopAppNameMaxLen    = 64
	desktopDeviceIDMaxLen   = 64
	desktopKeyNameMaxLen    = 100
	desktopKeyNamePrefix    = "桌面助手"
	desktopAuthCodeByteSize = 32 // 32B → base64url 43 字符，暴力不可行
)

type desktopConsentRequest struct {
	AppName     string `json:"app_name"`
	DeviceID    string `json:"device_id"`
	RedirectURI string `json:"redirect_uri"`
	State       string `json:"state"`
}

type desktopExchangeRequest struct {
	Code     string `json:"code"`
	DeviceID string `json:"device_id"`
}

// DesktopAuthorizeConsent 用户在授权页点「同意」。
// POST /api/v1/desktop/authorize/consent （需登录态）
func (h *AgentHandler) DesktopAuthorizeConsent(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "User not authenticated")
		return
	}

	var req desktopConsentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request body")
		return
	}
	appName := strings.TrimSpace(req.AppName)
	if appName == "" {
		appName = desktopKeyNamePrefix
	}
	if len([]rune(appName)) > desktopAppNameMaxLen {
		response.BadRequest(c, "app_name too long")
		return
	}
	deviceID := strings.TrimSpace(req.DeviceID)
	if !validDesktopDeviceID(deviceID) {
		response.BadRequest(c, "device_id must be 1-64 chars of [A-Za-z0-9._-]")
		return
	}
	redirectURI, err := validateDesktopRedirectURI(req.RedirectURI)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}

	code, err := generateDesktopAuthCode()
	if err != nil {
		response.InternalError(c, "Failed to generate authorization code")
		return
	}
	if err := h.repo.CreateDesktopAuthCode(
		c.Request.Context(), hashDesktopAuthCode(code), subject.UserID,
		deviceID, appName, redirectURI, desktopAuthCodeTTL,
	); err != nil {
		response.InternalError(c, "Failed to persist authorization code")
		return
	}

	response.Success(c, gin.H{
		"code":         code,
		"redirect_url": buildDesktopRedirectURL(redirectURI, code, strings.TrimSpace(req.State)),
		"expires_in":   int(desktopAuthCodeTTL.Seconds()),
	})
}

// DesktopExchange 桌面程序用一次性 code 换取余额与专属 Key。
// POST /api/v1/desktop/exchange （公开，凭 code）
func (h *AgentHandler) DesktopExchange(c *gin.Context) {
	var req desktopExchangeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request body")
		return
	}
	code := strings.TrimSpace(req.Code)
	deviceID := strings.TrimSpace(req.DeviceID)
	if code == "" || !validDesktopDeviceID(deviceID) {
		response.BadRequest(c, "code and device_id are required")
		return
	}

	ctx := c.Request.Context()
	authCode, err := h.repo.ConsumeDesktopAuthCode(ctx, hashDesktopAuthCode(code), deviceID)
	if err != nil {
		if errors.Is(err, repository.ErrDesktopAuthCodeInvalid) {
			response.BadRequest(c, "authorization code invalid or expired")
			return
		}
		response.InternalError(c, "Failed to consume authorization code")
		return
	}

	user, err := h.adminService.GetUser(ctx, authCode.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	// 同一设备重复授权 ⇒ 轮换该设备专属 Key：Key 明文在平台上只存哈希、取不回，
	// 重装/重登必须换一枚新的；旧 Key 立即失效（它只服务这台设备，不影响用户其他 Key）。
	if existing, err := h.repo.GetActiveDesktopAuthorization(ctx, authCode.UserID, deviceID); err == nil &&
		existing != nil && existing.APIKeyID != nil {
		_ = h.apiKeyService.Delete(ctx, *existing.APIKeyID, authCode.UserID)
	}

	keyName := desktopKeyName(authCode.AppName, deviceID)
	key, err := h.apiKeyService.Create(ctx, authCode.UserID, service.CreateAPIKeyRequest{Name: keyName})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if err := h.repo.UpsertDesktopAuthorization(ctx, authCode.UserID, key.ID, deviceID, authCode.AppName); err != nil {
		// Key 已建好但映射没落库：不算致命（用户可以重新授权一次），但要让客户端知道
		response.InternalError(c, "Failed to persist desktop authorization")
		return
	}

	base := desktopPublicBaseURL(c)
	response.Success(c, gin.H{
		"object":     "stf.desktop_authorization",
		"user_id":    user.ID,
		"email":      user.Email,
		"balance":    user.Balance,
		"currency":   "USD",
		"api_key":    key.PlainKey,
		"key_id":     key.ID,
		"key_name":   keyName,
		"app_name":   authCode.AppName,
		"base_url":   base + "/v1",
		"models_url": base + "/v1/models",
		"me_url":     base + "/v1/me",
		"chat_url":   base + "/v1/chat/completions",
	})
}

// DesktopMe 用 API Key 查自己的账户状态（余额、Key、分组）。
// GET /v1/me （API Key 鉴权）
func (h *AgentHandler) DesktopMe(c *gin.Context) {
	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok || apiKey == nil {
		response.Unauthorized(c, "Invalid API key")
		return
	}
	user, err := h.adminService.GetUser(c.Request.Context(), apiKey.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	payload := gin.H{
		"object":     "stf.me",
		"user_id":    user.ID,
		"email":      user.Email,
		"balance":    user.Balance,
		"currency":   "USD",
		"key_id":     apiKey.ID,
		"key_name":   apiKey.Name,
		"quota":      apiKey.Quota,
		"quota_used": apiKey.QuotaUsed,
	}
	if apiKey.GroupID != nil {
		payload["group_id"] = *apiKey.GroupID
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, payload)
}

// ── helpers ───────────────────────────────────────────────────────────────

func generateDesktopAuthCode() (string, error) {
	buf := make([]byte, desktopAuthCodeByteSize)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashDesktopAuthCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

// validDesktopDeviceID 设备标识：字母数字与 . _ -，1~64 位。
func validDesktopDeviceID(id string) bool {
	if id == "" || len(id) > desktopDeviceIDMaxLen {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '_' || r == '-':
		default:
			return false
		}
	}
	return true
}

// validateDesktopRedirectURI 只接受本机回环地址 + 显式端口（RFC 8252 §7.3）。
// 拒绝 userinfo / 非 http / 无端口，避免被当成开放重定向跳板。
func validateDesktopRedirectURI(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("redirect_uri is required")
	}
	if len(raw) > 2048 {
		return "", errors.New("redirect_uri too long")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("redirect_uri is invalid")
	}
	if u.Scheme != "http" {
		return "", errors.New("redirect_uri must use http://127.0.0.1:<port>")
	}
	if u.User != nil {
		return "", errors.New("redirect_uri must not contain userinfo")
	}
	host := u.Hostname()
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return "", errors.New("redirect_uri host must be 127.0.0.1, localhost or [::1]")
	}
	if u.Port() == "" {
		return "", errors.New("redirect_uri must include an explicit port")
	}
	return raw, nil
}

func buildDesktopRedirectURL(redirectURI, code, state string) string {
	u, err := url.Parse(redirectURI)
	if err != nil {
		return redirectURI
	}
	q := u.Query()
	q.Set("code", code)
	if state != "" {
		q.Set("state", state)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// desktopKeyName 生成该设备的专属 Key 名。
//
// 必须带设备短码：项目在 0.5.0 加了「同一用户下 Key 名唯一」的拦截，
// 只按应用名命名会让同一用户的第二台设备授权直接 409（冒烟实测踩到）。
// 短码取 device_id 的 SHA-256 前 6 位 —— 不用前缀，否则
// "smoke-device-002" 与 "smoke-device-003" 会撞成同一个 "smoke-de"（同样实测踩到）。
// 轮换时旧 Key 先删再建，同名不冲突。
func desktopKeyName(appName, deviceID string) string {
	parts := []string{desktopKeyNamePrefix}
	if appName != "" && appName != desktopKeyNamePrefix {
		parts = append(parts, appName)
	}
	if tag := desktopDeviceTag(deviceID); tag != "" {
		parts = append(parts, tag)
	}
	name := strings.Join(parts, " · ")
	if runes := []rune(name); len(runes) > desktopKeyNameMaxLen {
		name = string(runes[:desktopKeyNameMaxLen])
	}
	return name
}

// desktopDeviceTag 设备短码：SHA-256 前 6 位十六进制（24 bit，够区分且不暴露原值）。
func desktopDeviceTag(deviceID string) string {
	if deviceID == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(deviceID))
	return hex.EncodeToString(sum[:])[:6]
}

// desktopPublicBaseURL 推断对外地址：优先 X-Forwarded-Proto（Caddy 边缘会写），
// 否则按请求 TLS 判断；Host 用请求 Host（生产 = smarttoken.ghnorth.cn）。
func desktopPublicBaseURL(c *gin.Context) string {
	scheme := "https"
	if proto := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")); proto != "" {
		scheme = strings.ToLower(strings.Split(proto, ",")[0])
	} else if c.Request.TLS == nil {
		scheme = "http"
	}
	host := c.Request.Host
	if host == "" {
		host = "smarttoken.ghnorth.cn"
	}
	return scheme + "://" + host
}
