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
// 天翼云边缘AI网关（火山方舟任务型协议）视频透传。
//
// 上游三组端点（同一把 API Key，Bearer 鉴权）：
//   - POST {base}/contents/generations/tasks      创建视频任务（异步，返回 cgt-xxx）
//   - GET  {base}/contents/generations/tasks/{id} 查询任务（succeeded 后带 usage.total_tokens）
//   - POST {base}/api/assets/upload               素材上传（需上游加白）
//   - GET  {base}/api/assets/{id}                 查询素材
//
// 计费口径：查询任务响应自带 usage.total_tokens（视频按输出 token 结算，
// 天翼云无独立输入 token），直接走分组 per-token 定价（output_price），
// 复用 GrokVideoPendingBilling 快照与 Claim 机制保证单任务只扣一次费。
// ──────────────────────────────────────────────────────────

type CtyunVideoEndpoint string

const (
	CtyunVideoEndpointTaskCreate  CtyunVideoEndpoint = "ctyun_task_create"
	CtyunVideoEndpointTaskGet     CtyunVideoEndpoint = "ctyun_task_get"
	CtyunVideoEndpointAssetUpload CtyunVideoEndpoint = "ctyun_asset_upload"
	CtyunVideoEndpointAssetGet    CtyunVideoEndpoint = "ctyun_asset_get"
)

// DefaultCtyunVideoBaseURL 天翼云边缘AI网关默认 base URL（与前端预设保持一致）。
const DefaultCtyunVideoBaseURL = "https://ai.ctaigw.cn/v1"

func (e CtyunVideoEndpoint) httpMethod() string {
	switch e {
	case CtyunVideoEndpointTaskGet, CtyunVideoEndpointAssetGet:
		return http.MethodGet
	default:
		return http.MethodPost
	}
}

func (e CtyunVideoEndpoint) RequiresRequestBody() bool {
	return e == CtyunVideoEndpointTaskCreate || e == CtyunVideoEndpointAssetUpload
}

func (e CtyunVideoEndpoint) IsTaskGet() bool {
	return e == CtyunVideoEndpointTaskGet
}

func (e CtyunVideoEndpoint) upstreamPath(resourceID string) string {
	switch e {
	case CtyunVideoEndpointTaskCreate:
		return "/contents/generations/tasks"
	case CtyunVideoEndpointTaskGet:
		return "/contents/generations/tasks/" + resourceID
	case CtyunVideoEndpointAssetUpload:
		return "/api/assets/upload"
	case CtyunVideoEndpointAssetGet:
		return "/api/assets/" + resourceID
	default:
		return ""
	}
}

// buildCtyunVideoURL 构建上游 URL：账号 base_url（缺省天翼云官方）+ 原生路径。
// base_url 允许自带 /v1 前缀（官方样式）或不带；统一剥掉尾部斜杠后拼接
// 以 /v1 开头的原生路径，保证两种写法等价。
func buildCtyunVideoURL(account *Account, endpoint CtyunVideoEndpoint, resourceID string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(account.GetCredential("base_url")), "/")
	if base == "" {
		base = DefaultCtyunVideoBaseURL
	}
	path := endpoint.upstreamPath(strings.TrimSpace(resourceID))
	if path == "" {
		return "", fmt.Errorf("unsupported ctyun video endpoint: %s", endpoint)
	}
	if !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	return base + path, nil
}

// ParseCtyunVideoRequest 从请求体提取 model（火山方舟请求体顶层 model 字段）。
func ParseCtyunVideoRequest(body []byte) string {
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return ""
	}
	return strings.TrimSpace(gjson.GetBytes(body, "model").String())
}

// CtyunVideoTaskUsage 从查询任务响应中提取计费要素。
// 上游成功响应形如：
//
//	{"id":"cgt-xxx","model":"doubao-seedance-2-0-260128","status":"succeeded",
//	 "content":{"video_url":"..."},"usage":{"completion_tokens":238500,"total_tokens":238500}}
type CtyunVideoTaskUsage struct {
	Status        string
	ResponseID    string
	Model         string // 上游响应模型（doubao-seedance-*）
	TotalTokens   int
	VideoDuration int
	Resolution    string
}

func ExtractCtyunTaskUsage(body []byte) CtyunVideoTaskUsage {
	info := CtyunVideoTaskUsage{}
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

// IsCtyunTaskSucceeded 报告任务是否已成功（上游 status: succeeded）。
func IsCtyunTaskSucceeded(status string) bool {
	return strings.EqualFold(strings.TrimSpace(status), "succeeded")
}

// ForwardCtyunVideo 把天翼云任务型请求透传到上游账号并原样回写响应。
// 请求体除 model 按账号映射改写外不做任何转换；响应体原样透传。
// 非 2xx 统一返回 UpstreamFailoverError 交给 handler 层 failover / 透传处理。
//
// ⚠️ AIGC 标识红线（2026-09-18 用户口径：**透传上游标识，不插本平台的**）：
// 上游生成物（如豆包 Seedance）文件内已带签名的 C2PA 内容凭证
// （digitalSourceType=trainedAlgorithmicMedia + c2pa.hash.bmff.v3 完整性校验）。
// 本链路任何转码 / 重封装 / 字节改写都会毁掉该校验 —— 等同于**删除已存在的标识**
// （《人工智能生成合成内容标识办法》第十条禁止）。响应体必须原样透传，
// video_url 直链域名保持上游（如火山 TOS）不变。
func (s *OpenAIGatewayService) ForwardCtyunVideo(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	endpoint CtyunVideoEndpoint,
	resourceID string,
	body []byte,
	contentType string,
) (*OpenAIForwardResult, error) {
	startTime := time.Now()
	if account == nil {
		return nil, fmt.Errorf("ctyun video account is required")
	}
	if account.Platform != PlatformCtyunVideo {
		return nil, fmt.Errorf("account platform %s is not supported for ctyun video", account.Platform)
	}

	token, _, err := s.GetAccessToken(ctx, account)
	if err != nil {
		return nil, err
	}
	targetURL, err := buildCtyunVideoURL(account, endpoint, resourceID)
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
			requestModel = ParseCtyunVideoRequest(body)
			if mappedModel := strings.TrimSpace(account.GetMappedModel(requestModel)); mappedModel != "" && mappedModel != requestModel {
				if rewritten, err := sjson.SetBytes(body, "model", mappedModel); err == nil {
					body = rewritten
				}
			}
			if endpoint == CtyunVideoEndpointTaskCreate {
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
			fmt.Sprintf("ctyun video upstream returned status %d", resp.StatusCode),
			truncateString(string(respBody), 512))
		return nil, &UpstreamFailoverError{
			StatusCode:      resp.StatusCode,
			ResponseBody:    respBody,
			ResponseHeaders: resp.Header.Clone(),
		}
	}

	writeGrokMediaResponse(c, resp, respBody, s.responseHeaderFilter)

	usage := ExtractCtyunTaskUsage(respBody)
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
		// 天翼云视频的 usage.total_tokens 全部为输出侧 token（无独立输入），
		// 记入 OutputTokens 走分组 output_price 的 per-token 定价。
		result.Usage = OpenAIUsage{OutputTokens: usage.TotalTokens}
		// 上游已解析出分辨率与时长，勿丢弃：token 模式按「输出分辨率 × 输入
		// 是否含视频」分档定单价（对齐豆包 Seedance 2.0 口径），档位标签由
		// 这里的分辨率构造。缺这三个字段时 isGrokVideoUsageResult 会因
		// VideoCount<=0 整段跳过视频要素，usage_logs 的视频列也永远是 null。
		result.VideoCount = 1
		result.VideoResolution = usage.Resolution
		result.VideoDurationSeconds = usage.VideoDuration
	}
	return result, nil
}

// ──────────────────────────────────────────────────────────
// 任务-账号绑定与一次性计费 claim（复用 Grok 视频的 Redis 机制，
// requestID 用 ctyun-video: 前缀隔离命名空间）。
// ──────────────────────────────────────────────────────────

// StableCtyunVideoTaskID 是 usage_logs / 计费去重使用的持久任务标识。
func StableCtyunVideoTaskID(taskID string) string {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return ""
	}
	if strings.HasPrefix(taskID, "ctyun-video:") {
		return taskID
	}
	return "ctyun-video:" + taskID
}

func ctyunVideoRequestSessionHash(taskID string, userID, apiKeyID int64) string {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" || userID <= 0 || apiKeyID <= 0 {
		return ""
	}
	ownerSeed := fmt.Sprintf("%d:%d:%s", userID, apiKeyID, StableCtyunVideoTaskID(taskID))
	return "ctyun-video:" + DeriveSessionHashFromSeed(ownerSeed)
}

// CtyunVideoLookupSessionHash 导出给 handler 层：状态查询按任务归属账号粘滞。
func CtyunVideoLookupSessionHash(taskID string, userID, apiKeyID int64) string {
	return ctyunVideoRequestSessionHash(taskID, userID, apiKeyID)
}

// BindCtyunVideoTaskAccount 创建成功后把任务 ID 绑定到上游账号，
// 保证后续状态查询/计费归属同一账号（素材 asset:// 也按账号隔离）。
func (s *OpenAIGatewayService) BindCtyunVideoTaskAccount(
	ctx context.Context,
	groupID *int64,
	taskID string,
	userID, apiKeyID, accountID int64,
) error {
	if s == nil || s.cache == nil {
		return fmt.Errorf("ctyun video task binding cache is unavailable")
	}
	sessionHash := ctyunVideoRequestSessionHash(taskID, userID, apiKeyID)
	cacheKey := s.openAISessionCacheKey(sessionHash)
	if cacheKey == "" || accountID <= 0 {
		return fmt.Errorf("ctyun video task binding is invalid")
	}
	ttl := grokVideoPendingBillingTTL(s.cfg)
	if s.cfg != nil && s.cfg.Gateway.OpenAIWS.StickySessionTTLSeconds > 0 {
		if sticky := time.Duration(s.cfg.Gateway.OpenAIWS.StickySessionTTLSeconds) * time.Second; sticky > ttl {
			ttl = sticky
		}
	}
	return s.cache.SetSessionAccountID(ctx, derefGroupID(groupID), cacheKey, accountID, ttl)
}

// ResolveCtyunVideoTaskAccount 返回任务创建时绑定的账号 ID（0 = 未绑定）。
func (s *OpenAIGatewayService) ResolveCtyunVideoTaskAccount(
	ctx context.Context,
	groupID *int64,
	taskID string,
	userID, apiKeyID int64,
) (int64, error) {
	if s == nil || s.cache == nil {
		return 0, fmt.Errorf("ctyun video task binding cache is unavailable")
	}
	cacheKey := s.openAISessionCacheKey(ctyunVideoRequestSessionHash(taskID, userID, apiKeyID))
	if cacheKey == "" {
		return 0, fmt.Errorf("ctyun video task binding is invalid")
	}
	return s.cache.GetSessionAccountID(ctx, derefGroupID(groupID), cacheKey)
}

// ClaimCtyunVideoBilling 单任务一次性计费闸门（status 轮询可能多次看到
// succeeded，必须只扣一次费）。fail-closed：claim 出错视为已计费。
func (s *OpenAIGatewayService) ClaimCtyunVideoBilling(
	ctx context.Context,
	taskID string,
	userID, apiKeyID int64,
) (bool, error) {
	if s == nil || s.cache == nil {
		return false, fmt.Errorf("ctyun video billing claim cache is unavailable")
	}
	key := grokVideoPendingBillingKey(StableCtyunVideoTaskID(taskID), userID, apiKeyID)
	if key == "" {
		return false, fmt.Errorf("ctyun video billing claim key is invalid")
	}
	return s.cache.ClaimGrokVideoBilled(ctx, key, grokVideoBilledClaimTTL(s.cfg))
}

// ReleaseCtyunVideoBilling 计费落库失败时撤销 claim，让后续轮询重试扣费。
func (s *OpenAIGatewayService) ReleaseCtyunVideoBilling(
	ctx context.Context,
	taskID string,
	userID, apiKeyID int64,
) error {
	if s == nil || s.cache == nil {
		return fmt.Errorf("ctyun video billing claim cache is unavailable")
	}
	key := grokVideoPendingBillingKey(StableCtyunVideoTaskID(taskID), userID, apiKeyID)
	if key == "" {
		return fmt.Errorf("ctyun video billing claim key is invalid")
	}
	return s.cache.ReleaseGrokVideoBilled(ctx, key)
}
