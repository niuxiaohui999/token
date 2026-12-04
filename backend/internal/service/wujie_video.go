package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// ──────────────────────────────────────────────────────────
// 科华minimax（聚合网关）视频透传 —— 与 ctyun_video 同构，差异只有两点：
//
//   1) 默认 base URL 不同（https://notoken.pro）；
//   2) 上游原生路径挂在 /api/v3 下（火山方舟原生样式），而天翼云是 /v1。
//
// 上游端点（同一把 API Key，Bearer 鉴权）：
//   - POST {base}/api/v3/contents/generations/tasks      创建视频任务（异步，返回 cgt-xxx）
//   - GET  {base}/api/v3/contents/generations/tasks/{id} 查询任务（succeeded 后带 usage.total_tokens）
//
// 计费口径：与天翼云一致——查询响应自带 usage.total_tokens（视频按输出 token 结算，
// 上游无独立输入 token），直接走分组 per-token 定价（output_price），
// 复用 GrokVideoPendingBilling 快照与 Claim 机制保证单任务只扣一次费。
//
// 刻意未实现：素材上传/查询（天翼云的 /api/assets/*）。上游未提供同类端点，
// 无凭据可验证的路径不如不注册，避免给客户端返回误导性的 404。
// ──────────────────────────────────────────────────────────

type WujieVideoEndpoint string

const (
	WujieVideoEndpointTaskCreate WujieVideoEndpoint = "wujie_task_create"
	WujieVideoEndpointTaskGet    WujieVideoEndpoint = "wujie_task_get"
)

// DefaultWujieVideoBaseURL 科华minimax默认 base URL（host 根；/api/v3 由 upstreamPath 提供）。
// 与前端 CUSTOM_BASE_URL_PRESETS 中的预设保持一致。
const DefaultWujieVideoBaseURL = "https://notoken.pro"

// wujieVideoAPIPrefix 上游原生 API 路径前缀（火山方舟样式）。
const wujieVideoAPIPrefix = "/api/v3"

func (e WujieVideoEndpoint) httpMethod() string {
	switch e {
	case WujieVideoEndpointTaskGet:
		return http.MethodGet
	default:
		return http.MethodPost
	}
}

func (e WujieVideoEndpoint) RequiresRequestBody() bool {
	return e == WujieVideoEndpointTaskCreate
}

func (e WujieVideoEndpoint) IsTaskGet() bool {
	return e == WujieVideoEndpointTaskGet
}

// upstreamPath 返回含 /api/v3 前缀的完整原生路径。
func (e WujieVideoEndpoint) upstreamPath(resourceID string) string {
	switch e {
	case WujieVideoEndpointTaskCreate:
		return wujieVideoAPIPrefix + "/contents/generations/tasks"
	case WujieVideoEndpointTaskGet:
		return wujieVideoAPIPrefix + "/contents/generations/tasks/" + resourceID
	default:
		return ""
	}
}

// buildWujieVideoURL 构建上游 URL：账号 base_url（缺省科华minimax官方）+ 原生路径。
// base_url 允许写成 host 根（https://notoken.pro）或带 /api/v3（https://notoken.pro/api/v3），
// 统一剥掉尾部斜杠与 /api/v3 后再拼原生路径，保证两种写法等价、不会出现 /api/v3/api/v3。
func buildWujieVideoURL(account *Account, endpoint WujieVideoEndpoint, resourceID string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(account.GetCredential("base_url")), "/")
	if base == "" {
		base = DefaultWujieVideoBaseURL
	}
	if strings.HasSuffix(base, wujieVideoAPIPrefix) {
		base = strings.TrimRight(strings.TrimSuffix(base, wujieVideoAPIPrefix), "/")
	}
	if base == "" {
		base = DefaultWujieVideoBaseURL
	}
	path := endpoint.upstreamPath(strings.TrimSpace(resourceID))
	if path == "" {
		return "", fmt.Errorf("unsupported wujie video endpoint: %s", endpoint)
	}
	return base + path, nil
}

// ParseWujieVideoRequest 从请求体提取 model（火山方舟请求体顶层 model 字段）。
func ParseWujieVideoRequest(body []byte) string {
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return ""
	}
	return strings.TrimSpace(gjson.GetBytes(body, "model").String())
}

// WujieVideoTaskUsage 从查询任务响应中提取计费要素。
// 上游成功响应形如：
//
//	{"id":"task_xxx","model":"doubao-seedance-2.0-mini","status":"processing",
//	 "content":{"video_url":""},"usage":{"completion_tokens":50638,"total_tokens":50638}}
type WujieVideoTaskUsage struct {
	Status        string
	ResponseID    string
	Model         string
	TotalTokens   int
	VideoDuration int
	Resolution    string
}

func ExtractWujieTaskUsage(body []byte) WujieVideoTaskUsage {
	info := WujieVideoTaskUsage{}
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return info
	}
	info.Status = strings.TrimSpace(gjson.GetBytes(body, "status").String())
	info.ResponseID = strings.TrimSpace(gjson.GetBytes(body, "id").String())
	info.Model = strings.TrimSpace(gjson.GetBytes(body, "model").String())
	info.VideoDuration = int(gjson.GetBytes(body, "duration").Int())
	info.Resolution = strings.TrimSpace(gjson.GetBytes(body, "resolution").String())
	info.TotalTokens = int(gjson.GetBytes(body, "usage.total_tokens").Int())
	return info
}

// IsWujieTaskSucceeded 报告任务是否已成功（上游 status: succeeded）。
func IsWujieTaskSucceeded(status string) bool {
	return strings.EqualFold(strings.TrimSpace(status), "succeeded")
}

// ForwardWujieVideo 把科华minimax任务型请求透传到上游账号并原样回写响应。
// 请求体除 model 按账号映射改写外不做任何转换；响应体原样透传。
// 非 2xx 统一返回 UpstreamFailoverError 交给 handler 层 failover / 透传处理。
func (s *OpenAIGatewayService) ForwardWujieVideo(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	endpoint WujieVideoEndpoint,
	resourceID string,
	body []byte,
	contentType string,
) (*OpenAIForwardResult, error) {
	startTime := time.Now()
	if account == nil {
		return nil, fmt.Errorf("wujie video account is required")
	}
	if account.Platform != PlatformWujieVideo {
		return nil, fmt.Errorf("account platform %s is not supported for wujie video", account.Platform)
	}

	token, _, err := s.GetAccessToken(ctx, account)
	if err != nil {
		return nil, err
	}
	targetURL, err := buildWujieVideoURL(account, endpoint, resourceID)
	if err != nil {
		return nil, err
	}

	requestModel := ""
	if endpoint.RequiresRequestBody() {
		contentType = strings.TrimSpace(contentType)
		if contentType == "" {
			contentType = "application/json"
		}
		if len(body) > 0 && gjson.ValidBytes(body) {
			requestModel = ParseWujieVideoRequest(body)
			if mappedModel := strings.TrimSpace(account.GetMappedModel(requestModel)); mappedModel != "" && mappedModel != requestModel {
				if rewritten, err := sjson.SetBytes(body, "model", mappedModel); err == nil {
					body = rewritten
				}
			}
			if endpoint == WujieVideoEndpointTaskCreate {
				body = StripVideoCallbackURL(body)
			}
		}
	}

	var bodyReader io.Reader
	if endpoint.RequiresRequestBody() && len(body) > 0 {
		bodyReader = strings.NewReader(string(body))
	}
	upstreamCtx, releaseUpstreamCtx := detachUpstreamContext(ctx)
	defer releaseUpstreamCtx()
	upstreamReq, err := http.NewRequestWithContext(upstreamCtx, endpoint.httpMethod(), targetURL, bodyReader)
	if err != nil {
		return nil, err
	}
	upstreamReq.Header.Set("Authorization", "Bearer "+token)
	upstreamReq.Header.Set("Accept", "application/json")
	if endpoint.RequiresRequestBody() {
		upstreamReq.Header.Set("Content-Type", contentType)
	}
	account.ApplyHeaderOverrides(upstreamReq.Header)

	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}
	upstreamStart := time.Now()
	resp, err := s.httpUpstream.Do(upstreamReq, proxyURL, account.ID, account.Concurrency)
	SetOpsLatencyMs(c, OpsUpstreamLatencyMsKey, time.Since(upstreamStart).Milliseconds())
	if err != nil {
		return nil, s.handleOpenAIUpstreamTransportError(ctx, c, account, err, false)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := ReadUpstreamResponseBody(resp.Body, s.cfg, c, openAITooLargeError)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		setOpsUpstreamError(c, resp.StatusCode,
			fmt.Sprintf("wujie video upstream returned status %d", resp.StatusCode),
			truncateString(string(respBody), 512))
		return nil, &UpstreamFailoverError{
			StatusCode:      resp.StatusCode,
			ResponseBody:    respBody,
			ResponseHeaders: resp.Header.Clone(),
		}
	}

	writeGrokMediaResponse(c, resp, respBody, s.responseHeaderFilter)

	usage := ExtractWujieTaskUsage(respBody)
	result := &OpenAIForwardResult{
		UpstreamHeaders:  resp.Header,
		ResponseID:       firstNonEmptyString(usage.ResponseID, resourceID),
		Model:            requestModel,
		BillingModel:     requestModel,
		UpstreamModel:    usage.Model,
		UpstreamEndpoint: endpoint.upstreamPath(resourceID),
		ResponseHeaders:  resp.Header.Clone(),
		Duration:         time.Since(startTime),
	}
	if endpoint.IsTaskGet() && usage.TotalTokens > 0 {
		// 科华minimax视频的 usage.total_tokens 全部为输出侧 token（无独立输入），
		// 记入 OutputTokens 走分组 output_price 的 per-token 定价。
		result.Usage = OpenAIUsage{OutputTokens: usage.TotalTokens}
		// 同上：分辨率与时长已由 ExtractWujieTaskUsage 解析出来，勿丢弃。
		result.VideoCount = 1
		result.VideoResolution = usage.Resolution
		result.VideoDurationSeconds = usage.VideoDuration
	}
	return result, nil
}

// ──────────────────────────────────────────────────────────
// 任务-账号绑定与一次性计费 claim（复用 Grok 视频的 Redis 机制，
// requestID 用 wujie-video: 前缀隔离命名空间，与天翼云互不干扰）。
// ──────────────────────────────────────────────────────────

// StableWujieVideoTaskID 是 usage_logs / 计费去重使用的持久任务标识。
func StableWujieVideoTaskID(taskID string) string {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return ""
	}
	if strings.HasPrefix(taskID, "wujie-video:") {
		return taskID
	}
	return "wujie-video:" + taskID
}

func wujieVideoRequestSessionHash(taskID string, userID, apiKeyID int64) string {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" || userID <= 0 || apiKeyID <= 0 {
		return ""
	}
	ownerSeed := fmt.Sprintf("%d:%d:%s", userID, apiKeyID, StableWujieVideoTaskID(taskID))
	return "wujie-video:" + DeriveSessionHashFromSeed(ownerSeed)
}

// WujieVideoLookupSessionHash 导出给 handler 层：状态查询按任务归属账号粘滞。
func WujieVideoLookupSessionHash(taskID string, userID, apiKeyID int64) string {
	return wujieVideoRequestSessionHash(taskID, userID, apiKeyID)
}

// BindWujieVideoTaskAccount 创建成功后把任务 ID 绑定到上游账号，
// 保证后续状态查询/计费归属同一账号。
func (s *OpenAIGatewayService) BindWujieVideoTaskAccount(
	ctx context.Context,
	groupID *int64,
	taskID string,
	userID, apiKeyID, accountID int64,
) error {
	if s == nil || s.cache == nil {
		return fmt.Errorf("wujie video task binding cache is unavailable")
	}
	sessionHash := wujieVideoRequestSessionHash(taskID, userID, apiKeyID)
	cacheKey := s.openAISessionCacheKey(sessionHash)
	if cacheKey == "" || accountID <= 0 {
		return fmt.Errorf("wujie video task binding is invalid")
	}
	ttl := grokVideoPendingBillingTTL(s.cfg)
	if s.cfg != nil && s.cfg.Gateway.OpenAIWS.StickySessionTTLSeconds > 0 {
		if sticky := time.Duration(s.cfg.Gateway.OpenAIWS.StickySessionTTLSeconds) * time.Second; sticky > ttl {
			ttl = sticky
		}
	}
	return s.cache.SetSessionAccountID(ctx, derefGroupID(groupID), cacheKey, accountID, ttl)
}

// ResolveWujieVideoTaskAccount 返回任务创建时绑定的账号 ID（0 = 未绑定）。
func (s *OpenAIGatewayService) ResolveWujieVideoTaskAccount(
	ctx context.Context,
	groupID *int64,
	taskID string,
	userID, apiKeyID int64,
) (int64, error) {
	if s == nil || s.cache == nil {
		return 0, fmt.Errorf("wujie video task binding cache is unavailable")
	}
	cacheKey := s.openAISessionCacheKey(wujieVideoRequestSessionHash(taskID, userID, apiKeyID))
	if cacheKey == "" {
		return 0, fmt.Errorf("wujie video task binding is invalid")
	}
	return s.cache.GetSessionAccountID(ctx, derefGroupID(groupID), cacheKey)
}

// ClaimWujieVideoBilling 单任务一次性计费闸门（status 轮询可能多次看到
// succeeded，必须只扣一次费）。fail-closed：claim 出错视为已计费。
func (s *OpenAIGatewayService) ClaimWujieVideoBilling(
	ctx context.Context,
	taskID string,
	userID, apiKeyID int64,
) (bool, error) {
	if s == nil || s.cache == nil {
		return false, fmt.Errorf("wujie video billing claim cache is unavailable")
	}
	key := grokVideoPendingBillingKey(StableWujieVideoTaskID(taskID), userID, apiKeyID)
	if key == "" {
		return false, fmt.Errorf("wujie video billing claim key is invalid")
	}
	return s.cache.ClaimGrokVideoBilled(ctx, key, grokVideoBilledClaimTTL(s.cfg))
}

// ReleaseWujieVideoBilling 计费落库失败时撤销 claim，让后续轮询重试扣费。
func (s *OpenAIGatewayService) ReleaseWujieVideoBilling(
	ctx context.Context,
	taskID string,
	userID, apiKeyID int64,
) error {
	if s == nil || s.cache == nil {
		return fmt.Errorf("wujie video billing claim cache is unavailable")
	}
	key := grokVideoPendingBillingKey(StableWujieVideoTaskID(taskID), userID, apiKeyID)
	if key == "" {
		return fmt.Errorf("wujie video billing claim key is invalid")
	}
	return s.cache.ReleaseGrokVideoBilled(ctx, key)
}
