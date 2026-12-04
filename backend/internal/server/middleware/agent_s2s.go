// 代理商下游系统接入（S2S）的鉴权中间件：
//   - 解析 `Authorization: Bearer sk-agent-<hex>` 接入令牌（库存 SHA-256），
//     把代理商用户 ID 与令牌 ID 注入上下文；
//   - 令牌维度限速（默认 60 次/分钟，可用 AGENT_S2S_RATE_LIMIT_PER_MIN 覆盖，
//     主要防客户代码故障时的请求风暴；幂等语义由业务层保证）。
//
// 与 AgentTenantScopeGuard 的关系：本中间件服务于 /agent/s2s/*（**非 JWT** 域），
// JWT 域 /admin 与 /agent 不受影响。
package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	// ContextKeyAgentS2SAgentUserID 上下文键：接入令牌对应的代理商用户 ID。
	ContextKeyAgentS2SAgentUserID = "agent_s2s_agent_user_id"
	// ContextKeyAgentS2STokenID 上下文键：接入令牌 ID（限速与排查用）。
	ContextKeyAgentS2STokenID = "agent_s2s_token_id"
	// AgentTokenPlainPrefix 接入令牌明文前缀（区别于用户 API Key 的 `sk-`）。
	AgentTokenPlainPrefix = "sk-agent-"
)

// AgentTokenResolver 解析接入令牌哈希（由 handler 层注入，避免 middleware 反向依赖 repository）。
// 返回 found=false 表示令牌不存在或已吊销。
type AgentTokenResolver func(ctx context.Context, tokenHash string) (tokenID, agentUserID int64, found bool, err error)

// HashAgentToken 计算接入令牌的存储哈希（与业务层写库口径一致）。
func HashAgentToken(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

// AgentS2SAgentIDFromContext 返回当前 S2S 请求的代理商用户 ID；非 S2S 请求返回 0。
func AgentS2SAgentIDFromContext(c *gin.Context) int64 {
	if v, exists := c.Get(ContextKeyAgentS2SAgentUserID); exists {
		if id, ok := v.(int64); ok {
			return id
		}
	}
	return 0
}

// AgentS2STokenIDFromContext 返回当前 S2S 请求的令牌 ID；非 S2S 请求返回 0。
func AgentS2STokenIDFromContext(c *gin.Context) int64 {
	if v, exists := c.Get(ContextKeyAgentS2STokenID); exists {
		if id, ok := v.(int64); ok {
			return id
		}
	}
	return 0
}

// AgentS2SRateLimitPerMin 读取限速配置（正整数；非法或缺省为 60）。
func AgentS2SRateLimitPerMin() int {
	if raw := strings.TrimSpace(os.Getenv("AGENT_S2S_RATE_LIMIT_PER_MIN")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			return v
		}
	}
	return 60
}

// AgentTokenAuth 接入令牌鉴权 + 令牌维度固定窗口限速。
func AgentTokenAuth(resolve AgentTokenResolver, limitPerMin int) gin.HandlerFunc {
	if limitPerMin <= 0 {
		limitPerMin = AgentS2SRateLimitPerMin()
	}
	limiter := newAgentS2SMinuteLimiter(limitPerMin)

	return func(c *gin.Context) {
		if resolve == nil {
			abortAgentS2S(c, http.StatusServiceUnavailable, "AGENT_S2S_UNAVAILABLE", "agent integration is not configured")
			return
		}
		auth := strings.TrimSpace(c.GetHeader("Authorization"))
		plain := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		if !strings.HasPrefix(plain, AgentTokenPlainPrefix) || len(plain) <= len(AgentTokenPlainPrefix) {
			abortAgentS2S(c, http.StatusUnauthorized, "AGENT_TOKEN_INVALID", "invalid agent integration token")
			return
		}

		tokenID, agentUserID, found, err := resolve(c.Request.Context(), HashAgentToken(plain))
		if err != nil {
			abortAgentS2S(c, http.StatusInternalServerError, "AGENT_TOKEN_CHECK_FAILED", "failed to verify agent integration token")
			return
		}
		if !found {
			abortAgentS2S(c, http.StatusUnauthorized, "AGENT_TOKEN_INVALID", "invalid agent integration token")
			return
		}
		if !limiter.allow(tokenID) {
			abortAgentS2S(c, http.StatusTooManyRequests, "AGENT_S2S_RATE_LIMITED", "agent integration rate limit exceeded")
			return
		}

		c.Set(ContextKeyAgentS2SAgentUserID, agentUserID)
		c.Set(ContextKeyAgentS2STokenID, tokenID)
		c.Next()
	}
}

func abortAgentS2S(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, gin.H{
		"code":    status,
		"message": message,
		"reason":  code,
	})
}

// agentS2SMinuteLimiter 固定窗口（自然分钟）计数器：key = tokenID。
//
// 单实例部署场景下的轻量实现（本平台为单机 docker compose）；
// 跨实例共享限速属于多副本时代的问题，届时换 Redis 实现即可。
type agentS2SMinuteLimiter struct {
	mu      sync.Mutex
	limit   int
	entries map[int64]*agentS2SMinuteEntry
}

type agentS2SMinuteEntry struct {
	minute int64
	count  int
}

func newAgentS2SMinuteLimiter(limit int) *agentS2SMinuteLimiter {
	return &agentS2SMinuteLimiter{limit: limit, entries: make(map[int64]*agentS2SMinuteEntry)}
}

func (l *agentS2SMinuteLimiter) allow(tokenID int64) bool {
	now := time.Now().Unix() / 60
	l.mu.Lock()
	defer l.mu.Unlock()

	// 顺手清理过期窗口，防止 map 无限增长（单代理商的令牌数极少，成本可忽略）
	if len(l.entries) > 1024 {
		for k, e := range l.entries {
			if e.minute != now {
				delete(l.entries, k)
			}
		}
	}

	e, ok := l.entries[tokenID]
	if !ok || e.minute != now {
		l.entries[tokenID] = &agentS2SMinuteEntry{minute: now, count: 1}
		return true
	}
	if e.count >= l.limit {
		return false
	}
	e.count++
	return true
}
