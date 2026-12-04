package securityaudit

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// 阿里云 AI 安全护栏（RAI）独立送审适配器 —— 协议 aliyun_guard。
//
// Guard 节点字段语义（与 openai_compatible 的差异）：
//   - BaseURL: 区域端点，如 https://rai.cn-shanghai.aliyuncs.com。
//     中央端点 rai.aliyuncs.com 会返回 502，必须带区域段。
//   - Token:   "AccessKeyId:AccessKeySecret"（冒号拼接），沿用节点的
//     Token 加密存储机制，明文不落库。
//   - Model:   本协议不使用（保留字段，勿用于鉴权判断）。
//
// 接口：ContentSyncDetect（单条内容同步检测，RPC 风格 POST，V1 HMAC-SHA1
// 签名只覆盖 query，body 为 JSON）。实测判定二元：RiskResult 0=无风险、
// 1=有风险；RiskInfo 为中文风险标签（逗号分隔），映射到 9 类扫描器目录，
// 未映射标签走 UnknownCategories 并保留原文证据。

const ProtocolAliyunGuard = "aliyun_guard"

// aliyunGuardAction / Version 为 ContentSyncDetect 的 RPC 固定元数据。
const (
	aliyunGuardAction = "ContentSyncDetect"
	aliyunGuardVer    = "2024-07-01"
	aliyunGuardSvc    = "textDetection"
)

// aliyunLabelToCategory 把护栏返回的中文风险标签映射到 9 类扫描器目录。
// 未覆盖的标签不在此表硬编码 —— 一律落入 UnknownCategories 并保留原文证据，
// 避免错误的强行归类污染事件统计。
var aliyunLabelToCategory = map[string]string{
	"色情":     "sexual_content_or_sexual_acts",
	"色情内容":   "sexual_content_or_sexual_acts",
	"性感低俗":   "sexual_content_or_sexual_acts",
	"低俗":     "sexual_content_or_sexual_acts",
	"涉政":     "politically_sensitive_topics",
	"政治敏感":   "politically_sensitive_topics",
	"暴力":     "violent",
	"暴恐":     "violent",
	"违禁品及行为": "non_violent_illegal_acts",
	"违禁品":    "non_violent_illegal_acts",
	"违法犯罪":   "non_violent_illegal_acts",
	"毒品":     "non_violent_illegal_acts",
	"赌博":     "non_violent_illegal_acts",
	"辱骂攻击":   "unethical_acts",
	"辱骂":     "unethical_acts",
	"个人隐私":   "pii",
	"个人信息":   "pii",
	"自残自杀":   "suicide_and_self_harm",
	"版权":     "copyright_violation",
	"越狱":     "jailbreak",
	"提示词攻击":  "jailbreak",
}

type AliyunGuardScanner struct {
	clients sync.Map
}

func NewAliyunGuardScanner() *AliyunGuardScanner { return &AliyunGuardScanner{} }

// GuardScanner 按 Guard 节点协议分派到对应实现。生产注入点（wire）绑定此类型。
type GuardScanner struct {
	openai *OpenAICompatibleScanner
	aliyun *AliyunGuardScanner
}

func NewGuardScanner() *GuardScanner {
	return &GuardScanner{openai: NewOpenAICompatibleScanner(), aliyun: NewAliyunGuardScanner()}
}

func (s *GuardScanner) Scan(ctx context.Context, endpoint ActiveEndpoint, chunk string, enabledScanners []string) (*NormalizedResult, error) {
	if endpoint.Protocol == ProtocolAliyunGuard {
		return s.aliyun.Scan(ctx, endpoint, chunk, enabledScanners)
	}
	return s.openai.Scan(ctx, endpoint, chunk, enabledScanners)
}

func (s *AliyunGuardScanner) Scan(ctx context.Context, endpoint ActiveEndpoint, chunk string, enabledScanners []string) (*NormalizedResult, error) {
	accessKeyID, accessKeySecret, err := splitAliyunCredentials(endpoint.Token)
	if err != nil {
		// 节点凭据格式错误属配置问题：不可重试，但按不可用处理以触发 fail-open。
		return nil, &GuardError{Code: ErrorCodeUnavailable, Cause: err}
	}
	client, err := s.clientFor(endpoint)
	if err != nil {
		return nil, &GuardError{Code: ErrorCodeUnavailable, Cause: err}
	}
	responseBody, err := s.callContentSyncDetect(ctx, client, endpoint, accessKeyID, accessKeySecret, chunk)
	if err != nil {
		return nil, err
	}
	result, err := parseAliyunGuardResponse(responseBody, enabledScanners)
	if err != nil {
		return nil, err
	}
	result.GuardEndpointID = endpoint.ID
	result.ScannerVersion = "aliyun-guardrail"
	return result, nil
}

// callContentSyncDetect 构造带 ACS3-HMAC-SHA256 签名的 RPC POST 并返回响应体。
// 官方 SDK（darabonba-openapi CallApi）默认即 V3 签名；老 V1 HMAC-SHA1 会被
// 该产品以 400 拒绝，因此不要回退到 V1。
func (s *AliyunGuardScanner) callContentSyncDetect(ctx context.Context, client *http.Client, endpoint ActiveEndpoint, accessKeyID, accessKeySecret, content string) ([]byte, error) {
	target, err := NormalizeBaseURL(endpoint.BaseURL)
	if err != nil {
		return nil, &GuardError{Code: ErrorCodeUnavailable, Cause: err}
	}
	payload, err := json.Marshal(map[string]any{
		"serviceParameter": map[string]any{"content": content},
	})
	if err != nil {
		return nil, &GuardError{Code: ErrorCodeInvalidResponse, Cause: err}
	}

	query := url.Values{}
	query.Set("RegionId", aliyunRegionFromEndpoint(target))
	query.Set("ServiceName", aliyunGuardSvc)

	requestURL := target + "/?" + query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, requestURL, bytes.NewReader(payload))
	if err != nil {
		return nil, &GuardError{Code: ErrorCodeUnavailable, Cause: err}
	}
	nonce, err := randomNonce()
	if err != nil {
		return nil, &GuardError{Code: ErrorCodeUnavailable, Cause: err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-acs-action", aliyunGuardAction)
	req.Header.Set("x-acs-version", aliyunGuardVer)
	req.Header.Set("x-acs-date", time.Now().UTC().Format("2006-01-02T15:04:05Z"))
	req.Header.Set("x-acs-signature-nonce", nonce)
	req.Header.Set("Authorization", aliyunSignACS3(http.MethodPost, req.URL, req.Header, accessKeyID, accessKeySecret, payload))

	resp, err := client.Do(req)
	if err != nil {
		timeout := errors.Is(err, context.DeadlineExceeded)
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			timeout = true
		}
		return nil, &GuardError{Code: ErrorCodeUnavailable, Retryable: true, Timeout: timeout, Cause: err}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		return nil, &GuardError{Code: ErrorCodeUnavailable, HTTPStatus: resp.StatusCode, Retryable: retryable}
	}
	limited := io.LimitReader(resp.Body, maxGuardResponseBytes+1)
	responseBody, err := io.ReadAll(limited)
	if err != nil {
		return nil, &GuardError{Code: ErrorCodeUnavailable, Retryable: true, Cause: err}
	}
	if int64(len(responseBody)) > maxGuardResponseBytes {
		return nil, &GuardError{Code: ErrorCodeInvalidResponse}
	}
	return responseBody, nil
}

func (s *AliyunGuardScanner) clientFor(endpoint ActiveEndpoint) (*http.Client, error) {
	key := fmt.Sprintf("%s|%s|%d", endpoint.ID, endpoint.BaseURL, endpoint.TimeoutMS)
	if cached, ok := s.clients.Load(key); ok {
		client, valid := cached.(*http.Client)
		if !valid {
			s.clients.Delete(key)
			return nil, errors.New("prompt guard client cache invalid")
		}
		return client, nil
	}
	client, err := NewSecureHTTPClient(endpoint)
	if err != nil {
		return nil, err
	}
	actual, _ := s.clients.LoadOrStore(key, client)
	actualClient, ok := actual.(*http.Client)
	if !ok {
		s.clients.Delete(key)
		return nil, errors.New("prompt guard client cache invalid")
	}
	return actualClient, nil
}

// probeAliyunGuard 用一次真实送审代替 OpenAI 协议的 /models 探测：
// 对 aliyun_guard 节点，"连接测试"的语义就是护栏可调用且判定可达。
func (s *PromptService) probeAliyunGuard(ctx context.Context, endpoint ActiveEndpoint, tokenApplied bool, started time.Time) ProbeResult {
	LogInfo(EventProbeStarted, map[string]any{"guard_endpoint_id": endpoint.ID, "status": "started", "protocol": ProtocolAliyunGuard})
	result, err := s.scanner.Scan(ctx, endpoint, "connectivity probe", AllScannerIDs)
	if err != nil {
		var guardErr *GuardError
		code, message := "connection_failed", "无法连接阿里云护栏"
		if errors.As(err, &guardErr) {
			if guardErr.Timeout {
				code = "timeout"
			}
			if guardErr.Cause != nil {
				message = guardErr.Cause.Error()
			}
		} else {
			message = err.Error()
		}
		return s.finishProbe(endpoint.ID, started, ProbeResult{
			Status: "failed", ErrorCode: code, Message: message, TokenApplied: tokenApplied,
		})
	}
	return s.finishProbe(endpoint.ID, started, ProbeResult{
		Status: "ok", OK: true,
		Message:   fmt.Sprintf("连接正常，护栏判定 %s（%s）", result.Decision, result.Safety),
		LatencyMS: int(s.clock.Now().Sub(started).Milliseconds()), TokenApplied: tokenApplied,
	})
}

// parseAliyunGuardResponse 把护栏响应归一化为标准审核结果。
func parseAliyunGuardResponse(body []byte, enabledScanners []string) (*NormalizedResult, error) {
	var response struct {
		Code    string `json:"Code"`
		Message string `json:"Message"`
		Data    struct {
			RiskInfo   string `json:"RiskInfo"`
			RiskResult int    `json:"RiskResult"`
		} `json:"Data"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, &GuardError{Code: ErrorCodeInvalidResponse, Cause: err}
	}
	if response.Code != "00000" {
		// 业务失败（如场景名错误 code 01003）：原样透传服务端 code 与 message。
		return nil, &GuardError{
			Code:  ErrorCodeUnavailable,
			Cause: fmt.Errorf("aliyun guard business error %s: %s", response.Code, response.Message),
		}
	}
	result := &NormalizedResult{
		Safety: "Safe", Categories: []string{}, MatchedScanners: []string{},
		ScannerScores: map[string]float64{}, ScannerEvidence: map[string]string{},
		ScannerBackend: "aliyun-guard", PolicyID: "priority", PolicyVersion: 1,
		Decision: EventPass, RiskLevel: RiskLow, Action: ActionAllow,
	}
	if response.Data.RiskResult == 0 {
		return result, nil
	}

	result.Safety = "Unsafe"
	enabled := make(map[string]struct{}, len(enabledScanners))
	for _, scanner := range enabledScanners {
		enabled[NormalizeCategory(scanner)] = struct{}{}
	}
	known := map[string]struct{}{}
	unknown := map[string]struct{}{}
	for _, label := range splitAliyunLabels(response.Data.RiskInfo) {
		if category, ok := aliyunLabelToCategory[label]; ok {
			known[category] = struct{}{}
			continue
		}
		unknown[unknownCategoryID(label)] = struct{}{}
		// 未映射标签保留中文原文作为证据，事件详情中可追溯。
		if _, exists := result.ScannerEvidence[unknownCategoryID(label)]; !exists {
			result.ScannerEvidence[unknownCategoryID(label)] = label
		}
	}
	knownList := orderedScannerKeys(known)
	unknownList := sortedKeys(unknown)
	result.Categories = knownList
	result.UnknownCategories = unknownList
	result.MatchedScanners = make([]string, 0, len(knownList))
	for _, category := range knownList {
		if _, ok := enabled[category]; ok {
			result.MatchedScanners = append(result.MatchedScanners, category)
		}
	}
	// 护栏判定二元（无 Controversial 档）：有风险即 Unsafe，与 Qwen3Guard 的
	// Unsafe 分支同构 —— 命中已启用分类则 critical/block，否则 flag/warn。
	if len(result.MatchedScanners) > 0 || len(unknownList) > 0 || len(knownList) == 0 {
		result.Decision, result.RiskLevel, result.Action = EventCritical, RiskCritical, ActionBlock
	} else {
		result.Decision, result.RiskLevel, result.Action = EventFlag, RiskHigh, ActionWarn
	}
	return result, nil
}

// splitAliyunLabels 同时兼容中英文逗号与分号分隔的风险标签。
func splitAliyunLabels(raw string) []string {
	replacer := strings.NewReplacer("，", ",", "；", ",", ";", ",")
	labels := strings.Split(replacer.Replace(raw), ",")
	result := make([]string, 0, len(labels))
	for _, label := range labels {
		if label = strings.TrimSpace(label); label != "" {
			result = append(result, label)
		}
	}
	return result
}

// splitAliyunCredentials 拆出 "AccessKeyId:AccessKeySecret"。
func splitAliyunCredentials(token string) (string, string, error) {
	id, secret, found := strings.Cut(strings.TrimSpace(token), ":")
	if !found || strings.TrimSpace(id) == "" || strings.TrimSpace(secret) == "" {
		return "", "", errors.New("aliyun guard token must be AccessKeyId:AccessKeySecret")
	}
	return strings.TrimSpace(id), strings.TrimSpace(secret), nil
}

// aliyunRegionFromEndpoint 从区域端点提取 RegionId（rai.cn-shanghai.aliyuncs.com → cn-shanghai）。
func aliyunRegionFromEndpoint(baseURL string) string {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return ""
	}
	parts := strings.Split(parsed.Hostname(), ".")
	if len(parts) >= 4 && parts[0] == "rai" {
		return parts[1]
	}
	return ""
}

// aliyunSignACS3 实现阿里云 V3 签名（ACS3-HMAC-SHA256，官方公开规范）：
// 签名覆盖 method、canonical URI/query、参与签名的请求头与 body 摘要。
// 返回值即 Authorization 头的完整内容。
func aliyunSignACS3(method string, u *url.URL, headers http.Header, accessKeyID, accessKeySecret string, body []byte) string {
	hashedBody := fmt.Sprintf("%x", sha256.Sum256(body))
	headers.Set("x-acs-content-sha256", hashedBody)

	// 参与签名的头：host + 全部 x-acs-*，头名小写、按字典序排序。
	signed := map[string]string{"host": u.Host}
	for name, values := range headers {
		lower := strings.ToLower(name)
		if strings.HasPrefix(lower, "x-acs-") {
			signed[lower] = strings.TrimSpace(values[0])
		}
	}
	names := make([]string, 0, len(signed))
	for name := range signed {
		names = append(names, name)
	}
	sort.Strings(names)

	var canonicalHeaders strings.Builder
	for _, name := range names {
		canonicalHeaders.WriteString(name)
		canonicalHeaders.WriteString(":")
		canonicalHeaders.WriteString(signed[name])
		canonicalHeaders.WriteString("\n")
	}
	signedHeaders := strings.Join(names, ";")

	// 规范化 query：按 key 字典序、值按 POP 规则编码。
	keys := make([]string, 0, len(u.Query()))
	for key := range u.Query() {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	pairs := make([]string, 0, len(keys))
	for _, key := range keys {
		pairs = append(pairs, aliyunPercentEncode(key)+"="+aliyunPercentEncode(u.Query().Get(key)))
	}
	canonicalQuery := strings.Join(pairs, "&")

	canonicalRequest := strings.Join([]string{
		method, u.EscapedPath(), canonicalQuery, canonicalHeaders.String(), signedHeaders, hashedBody,
	}, "\n")
	hashedCanonical := fmt.Sprintf("%x", sha256.Sum256([]byte(canonicalRequest)))
	stringToSign := "ACS3-HMAC-SHA256\n" + hashedCanonical

	mac := hmac.New(sha256.New, []byte(accessKeySecret))
	_, _ = mac.Write([]byte(stringToSign))
	signature := fmt.Sprintf("%x", mac.Sum(nil))

	return "ACS3-HMAC-SHA256 Credential=" + accessKeyID +
		",SignedHeaders=" + signedHeaders +
		",Signature=" + signature
}

// aliyunPercentEncode 按 POP 规则编码：空格→%20、*→%2A、~保持原样。
func aliyunPercentEncode(value string) string {
	encoded := url.QueryEscape(value)
	encoded = strings.ReplaceAll(encoded, "+", "%20")
	encoded = strings.ReplaceAll(encoded, "*", "%2A")
	encoded = strings.ReplaceAll(encoded, "%7E", "~")
	return encoded
}

// randomNonce 生成签名随机数；加密源不可用时退化为纳秒时间戳。
func randomNonce() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", buf), nil
}
