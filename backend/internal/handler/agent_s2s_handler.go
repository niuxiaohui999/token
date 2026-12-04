// 代理商下游系统接入（S2S）：管理端「接入令牌」管理 + 下游系统开号发 Key。
//
// 两个面：
//   - 管理端（admin JWT）：为代理商生成/列表/吊销接入令牌（明文仅创建响应返回一次）；
//   - S2S（接入令牌鉴权，见 middleware.AgentTokenAuth）：下游系统一步完成
//     「建子用户 + 签发默认 API Key」，external_user_id 幂等，并发由唯一索引兜底。
package handler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	infraerrors "github.com/smarttoken-foundry/stf/internal/pkg/errors"
	"github.com/smarttoken-foundry/stf/internal/pkg/pagination"
	"github.com/smarttoken-foundry/stf/internal/pkg/response"
	"github.com/smarttoken-foundry/stf/internal/repository"
	middleware2 "github.com/smarttoken-foundry/stf/internal/server/middleware"
	"github.com/smarttoken-foundry/stf/internal/service"

	"github.com/gin-gonic/gin"
)

const (
	// s2sExternalSource users.external_source 的取值（区分「外部接入」与自然注册）。
	s2sExternalSource = "agent-s2s"
	// s2sDefaultKeyName S2S 开号时签发的默认 Key 名称（轮换按此名定位旧 Key）。
	s2sDefaultKeyName = "默认密钥"
	// s2sPlaceholderEmailDomain 占位邮箱域名（.local 不会被外部投递）。
	s2sPlaceholderEmailDomain = "s2s.local"
)

// s2sExternalIDRe 外部用户 ID 允许的字符集（1-128 位），防止注入与怪异字符。
var s2sExternalIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

// ResolveAgentToken 供 middleware.AgentTokenAuth 解析接入令牌（注入给路由组，避免中间件依赖仓储）。
func (h *AgentHandler) ResolveAgentToken(ctx context.Context, tokenHash string) (int64, int64, bool, error) {
	if h == nil || h.repo == nil {
		return 0, 0, false, errors.New("agent repository is not configured")
	}
	tok, err := h.repo.FindActiveAgentTokenByHash(ctx, tokenHash)
	if errors.Is(err, repository.ErrAgentTokenNotFound) {
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, err
	}
	// last_used_at 是排查用途，异步触碰，不阻塞鉴权路径
	go func(id int64) { _ = h.repo.TouchAgentTokenLastUsed(context.Background(), id) }(tok.ID)
	return tok.ID, tok.AgentUserID, true, nil
}

func requireS2SAgent(c *gin.Context) (int64, bool) {
	agentID := middleware2.AgentS2SAgentIDFromContext(c)
	if agentID <= 0 {
		response.Error(c, http.StatusUnauthorized, "unauthorized")
		return 0, false
	}
	return agentID, true
}

// ── 管理端：接入令牌 ────────────────────────────────────────────────────────

// AdminCreateAgentToken 为代理商生成接入令牌（明文仅本次响应返回一次）。
// POST /api/v1/admin/agents/:id/tokens  {"name":"客户系统-生产"}
func (h *AgentHandler) AdminCreateAgentToken(c *gin.Context) {
	agentID, ok := parseAgentIDParam(c)
	if !ok {
		return
	}
	isAgent, err := h.repo.IsActiveAgent(c.Request.Context(), agentID)
	if err != nil {
		response.InternalError(c, "failed to verify agent: "+err.Error())
		return
	}
	if !isAgent {
		response.NotFound(c, "agent not found")
		return
	}

	var req struct {
		Name string `json:"name"`
	}
	_ = c.ShouldBindJSON(&req) // body 可空（name 选填）

	plain, err := generateAgentTokenPlain()
	if err != nil {
		response.InternalError(c, "failed to generate token: "+err.Error())
		return
	}
	prefix := plain[:len(middleware2.AgentTokenPlainPrefix)+8]
	tok, err := h.repo.CreateAgentToken(c.Request.Context(), agentID, strings.TrimSpace(req.Name), middleware2.HashAgentToken(plain), prefix)
	if err != nil {
		response.InternalError(c, "failed to store token: "+err.Error())
		return
	}
	response.Success(c, gin.H{
		"id":           tok.ID,
		"name":         tok.Name,
		"token":        plain, // 🔴 明文仅此一次，请立即交付客户并自行保管
		"token_prefix": tok.TokenPrefix,
		"created_at":   tok.CreatedAt,
	})
}

// AdminListAgentTokens 列出代理商的接入令牌（不含明文/哈希）。
// GET /api/v1/admin/agents/:id/tokens
func (h *AgentHandler) AdminListAgentTokens(c *gin.Context) {
	agentID, ok := parseAgentIDParam(c)
	if !ok {
		return
	}
	tokens, err := h.repo.ListAgentTokens(c.Request.Context(), agentID)
	if err != nil {
		response.InternalError(c, "failed to list tokens: "+err.Error())
		return
	}
	response.Success(c, gin.H{"items": tokens})
}

// AdminRevokeAgentToken 吊销接入令牌（立即生效）。
// DELETE /api/v1/admin/agents/:id/tokens/:tokenId
func (h *AgentHandler) AdminRevokeAgentToken(c *gin.Context) {
	agentID, ok := parseAgentIDParam(c)
	if !ok {
		return
	}
	tokenID, err := strconv.ParseInt(c.Param("tokenId"), 10, 64)
	if err != nil || tokenID <= 0 {
		response.BadRequest(c, "invalid token id")
		return
	}
	if err := h.repo.RevokeAgentToken(c.Request.Context(), agentID, tokenID); err != nil {
		if errors.Is(err, repository.ErrAgentTokenNotFound) {
			response.NotFound(c, "token not found")
			return
		}
		response.InternalError(c, "failed to revoke token: "+err.Error())
		return
	}
	response.Success(c, gin.H{"revoked": true})
}

// ── S2S：下游系统开号发 Key ────────────────────────────────────────────────

type s2sRegisterRequest struct {
	ExternalUserID string `json:"external_user_id"`
	Email          string `json:"email"`
	Username       string `json:"username"`
}

// S2SCreateRegisteredUser 下游系统同步注册：建子用户 + 签发默认 Key（幂等）。
// POST /api/v1/agent/s2s/registered-users
//
// 幂等语义：
//   - 首次：{created:true, api_key}（明文仅此一次）；
//   - 已存在且默认 Key 已发过：{created:false}，**不重发**（哈希存储不可恢复，丢失走 rotate-key）；
//   - 已存在但默认 Key 从未成功发出（上次中途失败）：补发一次，{created:false, api_key}。
func (h *AgentHandler) S2SCreateRegisteredUser(c *gin.Context) {
	agentID, ok := requireS2SAgent(c)
	if !ok {
		return
	}
	var req s2sRegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}
	extID := strings.TrimSpace(req.ExternalUserID)
	if !s2sExternalIDRe.MatchString(extID) {
		response.Error(c, http.StatusUnprocessableEntity, "external_user_id 必须为 1-128 位 [A-Za-z0-9._-]")
		return
	}
	ctx := c.Request.Context()

	// 幂等快路径：已存在 → 确保 Key 状态并返回
	if existing, err := h.repo.FindUserByExternalID(ctx, agentID, extID); err != nil {
		response.InternalError(c, "failed to check existing user: "+err.Error())
		return
	} else if existing != nil {
		h.s2sRespondWithExisting(c, extID, existing)
		return
	}

	email := strings.TrimSpace(req.Email)
	if email == "" {
		email = s2sPlaceholderEmail(agentID, extID)
	}
	username := strings.TrimSpace(req.Username)
	if len(username) > 64 {
		username = username[:64]
	}
	tempPassword, err := randomHex(24) // 随机密码不交付：该用户只经 API Key 使用，永不登录面板
	if err != nil {
		response.InternalError(c, "failed to prepare credentials")
		return
	}

	user, err := h.adminService.CreateUser(ctx, &service.CreateUserInput{
		Email:        email,
		Password:     tempPassword,
		Username:     username,
		Role:         service.RoleUser,
		ActorAdminID: agentID,
	})
	if err != nil {
		// 结构化 4xx（如 409 EMAIL_EXISTS）原样透传：客户系统可直接按 reason 分支处理
		if code, _ := infraerrors.ToHTTP(err); code >= 400 && code < 500 {
			response.ErrorFrom(c, err)
			return
		}
		// 兜底：驱动层唯一冲突也按 409 归一
		if repository.IsUniqueViolation(err, "") {
			response.Error(c, http.StatusConflict, "邮箱已被占用，请更换 email（或省略由平台生成占位邮箱）")
			return
		}
		response.InternalError(c, "failed to create user: "+err.Error())
		return
	}

	// 归属 + 外部标识（并发由唯一索引兜底）
	if err := h.repo.AttachExternalIdentity(ctx, user.ID, agentID, s2sExternalSource, extID); err != nil {
		_ = h.repo.SoftDeleteUser(ctx, user.ID) // 补偿：不留孤儿用户
		if repository.IsUniqueViolation(err, "uniq_users_agent_external") {
			if existing, ferr := h.repo.FindUserByExternalID(ctx, agentID, extID); ferr == nil && existing != nil {
				h.s2sRespondWithExisting(c, extID, existing)
				return
			}
		}
		response.InternalError(c, "failed to attribute user: "+err.Error())
		return
	}

	key, err := h.apiKeyService.Create(ctx, user.ID, service.CreateAPIKeyRequest{Name: s2sDefaultKeyName})
	if err != nil {
		// 用户已建、Key 未发：如实报告；重试会走「补发」路径，不会重复建号
		response.InternalError(c, "user created but key issuance failed, retry to get the key: "+err.Error())
		return
	}
	response.Success(c, gin.H{
		"created":          true,
		"user_id":          user.ID,
		"email":            user.Email,
		"external_user_id": extID,
		"api_key":          key.PlainKey, // 🔴 明文仅此一次
		"key_id":           key.ID,
	})
}

// S2SGetRegisteredUser 查询映射（不含 Key）。
// GET /api/v1/agent/s2s/registered-users/:external_user_id
func (h *AgentHandler) S2SGetRegisteredUser(c *gin.Context) {
	agentID, ok := requireS2SAgent(c)
	if !ok {
		return
	}
	extID := strings.TrimSpace(c.Param("external_user_id"))
	u, err := h.repo.FindUserByExternalID(c.Request.Context(), agentID, extID)
	if err != nil {
		response.InternalError(c, "failed to query user: "+err.Error())
		return
	}
	if u == nil {
		response.NotFound(c, "registered user not found")
		return
	}
	response.Success(c, gin.H{
		"user_id":          u.UserID,
		"email":            u.Email,
		"username":         u.Username,
		"status":           u.Status,
		"created_at":       u.CreatedAt,
		"external_user_id": extID,
	})
}

// S2SRotateRegisteredKey 轮换默认 Key：删旧（同名）建新，旧 Key 立即失效。
// POST /api/v1/agent/s2s/registered-users/:external_user_id/rotate-key
func (h *AgentHandler) S2SRotateRegisteredKey(c *gin.Context) {
	agentID, ok := requireS2SAgent(c)
	if !ok {
		return
	}
	extID := strings.TrimSpace(c.Param("external_user_id"))
	ctx := c.Request.Context()

	u, err := h.repo.FindUserByExternalID(ctx, agentID, extID)
	if err != nil {
		response.InternalError(c, "failed to query user: "+err.Error())
		return
	}
	if u == nil {
		response.NotFound(c, "registered user not found")
		return
	}

	// 只删「默认密钥」——按名定位，客户若另有自建 Key 不受影响
	keys, _, err := h.apiKeyService.List(ctx, u.UserID, pagination.PaginationParams{Page: 1, PageSize: 200}, service.APIKeyListFilters{})
	if err != nil {
		response.InternalError(c, "failed to list keys: "+err.Error())
		return
	}
	for _, k := range keys {
		if k.Name == s2sDefaultKeyName {
			if derr := h.apiKeyService.Delete(ctx, k.ID, u.UserID); derr != nil {
				response.InternalError(c, "failed to revoke previous key: "+derr.Error())
				return
			}
		}
	}

	newKey, err := h.apiKeyService.Create(ctx, u.UserID, service.CreateAPIKeyRequest{Name: s2sDefaultKeyName})
	if err != nil {
		response.InternalError(c, "failed to issue new key: "+err.Error())
		return
	}
	response.Success(c, gin.H{
		"user_id":          u.UserID,
		"external_user_id": extID,
		"api_key":          newKey.PlainKey, // 🔴 明文仅此一次
		"key_id":           newKey.ID,
	})
}

// s2sRespondWithExisting 已存在用户的回应：默认 Key 已发过 → created:false（不重发）；
// 从未成功发过（上次中途失败）→ 补发一次，避免客户卡在「有用户没 Key」。
func (h *AgentHandler) s2sRespondWithExisting(c *gin.Context, extID string, u *repository.ExternalRegisteredUser) {
	ctx := c.Request.Context()
	keys, _, err := h.apiKeyService.List(ctx, u.UserID, pagination.PaginationParams{Page: 1, PageSize: 200}, service.APIKeyListFilters{})
	if err != nil {
		response.InternalError(c, "failed to check existing key: "+err.Error())
		return
	}
	for _, k := range keys {
		if k.Name == s2sDefaultKeyName {
			response.Success(c, gin.H{
				"created":          false,
				"user_id":          u.UserID,
				"email":            u.Email,
				"external_user_id": extID,
				"api_key":          nil, // 幂等命中：不重发（丢失请调用 rotate-key）
			})
			return
		}
	}

	key, err := h.apiKeyService.Create(ctx, u.UserID, service.CreateAPIKeyRequest{Name: s2sDefaultKeyName})
	if err != nil {
		response.InternalError(c, "failed to issue missing key: "+err.Error())
		return
	}
	response.Success(c, gin.H{
		"created":          false,
		"user_id":          u.UserID,
		"email":            u.Email,
		"external_user_id": extID,
		"api_key":          key.PlainKey, // 补发（此前从未成功发出）
		"key_id":           key.ID,
	})
}

// ── helpers ───────────────────────────────────────────────────────────────

// generateAgentTokenPlain 生成接入令牌明文：sk-agent-<64 hex>。
func generateAgentTokenPlain() (string, error) {
	raw, err := randomHex(32)
	if err != nil {
		return "", err
	}
	return middleware2.AgentTokenPlainPrefix + raw, nil
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// s2sPlaceholderEmail 占位邮箱：ext-<agentID>-<externalID>@s2s.local。
// externalID 已通过字符集校验（[A-Za-z0-9._-]），此处仅小写化以保证邮箱规范化一致。
func s2sPlaceholderEmail(agentID int64, externalUserID string) string {
	return fmt.Sprintf("ext-%d-%s@%s", agentID, strings.ToLower(externalUserID), s2sPlaceholderEmailDomain)
}
