package service

import (
	"context"
	"encoding/json"
	"fmt"
	htmlescape "html"
	"log/slog"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

var modelProbeReleaseScript = redis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
  return redis.call("DEL", KEYS[1])
end
return 0
`)

// ModelProbeService 定时探测「模型广场对外提供的模型」是否可用。
//
// 判定口径刻意宽松：**HTTP 2xx 即视为健康**。不校验补全内容，因为：
//   - 思考类模型（glm、deepseek-reasoner）会把 max_tokens 全部花在 reasoning 上，
//     正文为空但服务完全正常；
//   - 我们要回答的是「用户现在调这个模型会不会失败」，而不是「模型答得对不对」。
//
// 探测走「最近一次真实调用命中的账号 + 上游模型名」，复用渠道探测的 provider
// 适配器发请求。不复刻网关选路：选路涉及分组授权、优先级、影子账号与故障转移，
// 复刻一份迟早和线上不一致。
type ModelProbeService struct {
	repo         ModelProbeRepository
	plaza        *ModelPlazaService
	accounts     AccountRepository
	emailService *EmailService
	settingRepo  SettingRepository
	redisClient  *redis.Client
	instanceID   string
	// probe 是探测执行函数，默认走真实 HTTP；单测可注入桩。
	probe func(ctx context.Context, t probeTarget, prompt string) (statusCode int, latency time.Duration, err error)
	// attemptGap 是同一模型两次尝试的间隔，单测可缩短。
	attemptGap time.Duration

	running  atomic.Bool
	lastRun  atomic.Int64 // Unix 秒
	loopOnce sync.Once
	cancel   context.CancelFunc
}

// NewModelProbeService 创建探测服务。
func NewModelProbeService(
	repo ModelProbeRepository,
	plaza *ModelPlazaService,
	accounts AccountRepository,
	emailService *EmailService,
	settingRepo SettingRepository,
	redisClient *redis.Client,
) *ModelProbeService {
	return &ModelProbeService{
		repo:         repo,
		plaza:        plaza,
		accounts:     accounts,
		emailService: emailService,
		settingRepo:  settingRepo,
		redisClient:  redisClient,
		instanceID:   uuid.NewString(),
		probe:        defaultModelProbeRequest,
		attemptGap:   modelProbeAttemptGap,
	}
}

// defaultModelProbeRequest 通过渠道探测的 provider 适配器发一次最小请求。
//
// 只复用适配器的「请求体 + 请求头」，URL 自己拼：渠道探测的 joinURL 是硬拼，
// 而线上不少账号的 base_url 已经带版本段（百度千帆 /v2、智谱 /api/paas/v4），
// 硬拼会得到 /v2/v1/chat/completions 这种地址，上游一律回 404——把正常模型
// 误判成离线比不探测更糟。buildOpenAIEndpointURL 是网关自己用的同一套规则，
// 已经处理了版本后缀，这里直接复用，保证「探测的地址」就是「真实调用的地址」。
func defaultModelProbeRequest(ctx context.Context, t probeTarget, prompt string) (int, time.Duration, error) {
	start := time.Now()
	status, rawBody, err := postProbeRequest(ctx, t, prompt)
	latency := time.Since(start)
	if err != nil {
		return status, latency, err
	}
	if status < 200 || status >= 300 {
		if snippet := summarizeProbeBody(rawBody); snippet != "" {
			return status, latency, fmt.Errorf("upstream HTTP %d: %s", status, snippet)
		}
		return status, latency, fmt.Errorf("upstream HTTP %d", status)
	}
	return status, latency, nil
}

// postProbeRequest 用适配器构造请求并直接 POST 到算好的上游地址。
func postProbeRequest(ctx context.Context, t probeTarget, prompt string) (int, []byte, error) {
	adapter, apiMode, ok := providerAdapterFor(t.Provider, "")
	if !ok {
		return 0, nil, fmt.Errorf("unsupported provider %q", t.Provider)
	}
	body, err := buildRequestBody(adapter, t.Provider, apiMode, t.UpstreamModel, prompt, nil)
	if err != nil {
		return 0, nil, err
	}
	targetURL := probeUpstreamURL(t.Endpoint, adapter.buildPath(t.UpstreamModel))
	if targetURL == "" {
		return 0, nil, fmt.Errorf("empty upstream endpoint")
	}
	respBytes, status, err := postRawJSON(ctx, targetURL, body, adapter.buildHeaders(t.APIKey))
	return status, respBytes, err
}

// probeUpstreamURL 按「网关怎么拼就怎么拼」的规则算出完整的上游地址。
//
// 规则（与真实调用一致）：
//  1. base 路径的尾部与 adapter 路径的头部有重叠段时，去掉 adapter 里重复的那几段
//     （base=/api/paas/v4 + /api/paas/v4/chat/completions → /api/paas/v4/chat/completions）；
//  2. 没重叠但 base 已经以版本段结尾（/v1、/v2、/v1beta）时，丢掉 adapter 的版本段
//     （base=/v2 + /v1/chat/completions → /v2/chat/completions）；
//  3. 其余情况直接拼接（base 无版本段 + /v1/chat/completions）。
func probeUpstreamURL(base, adapterPath string) string {
	base = strings.TrimSpace(base)
	adapterPath = strings.TrimSpace(adapterPath)
	if base == "" || adapterPath == "" {
		return ""
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return joinURL(base, adapterPath)
	}

	baseSegments := splitURLPath(parsed.Path)
	pathSegments := splitURLPath(adapterPath)
	if len(pathSegments) == 0 {
		return base
	}

	// 1. 最长重叠：base 尾部 k 段 == adapter 头部 k 段。
	overlap := 0
	maxK := len(baseSegments)
	if len(pathSegments) < maxK {
		maxK = len(pathSegments)
	}
	for k := maxK; k > 0; k-- {
		match := true
		for i := 0; i < k; i++ {
			if baseSegments[len(baseSegments)-k+i] != pathSegments[i] {
				match = false
				break
			}
		}
		if match {
			overlap = k
			break
		}
	}
	if overlap > 0 {
		pathSegments = pathSegments[overlap:]
	} else if len(baseSegments) > 0 && isOpenAIAPIVersionSegment(baseSegments[len(baseSegments)-1]) &&
		isOpenAIAPIVersionSegment(pathSegments[0]) {
		// 2. 两边都带版本段：以 base 为准，丢掉 adapter 的版本段。
		pathSegments = pathSegments[1:]
	}

	joined := strings.TrimRight(parsed.Path, "/")
	for _, segment := range pathSegments {
		joined += "/" + segment
	}
	if joined == "" {
		joined = "/"
	}
	parsed.Path = joined
	parsed.RawPath = ""
	parsed.Fragment = ""
	return parsed.String()
}

// splitURLPath 把路径拆成非空段。
func splitURLPath(path string) []string {
	parts := strings.Split(path, "/")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// summarizeProbeBody 从错误响应里摘一段可读信息，写进 last_error 供运维判断。
func summarizeProbeBody(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	const maxLen = 160
	text := strings.TrimSpace(string(raw))
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > maxLen {
		text = text[:maxLen] + "…"
	}
	return text
}

// Start 启动后台循环。首轮延迟 40 秒，避开启动时迁移与缓存预热。
func (s *ModelProbeService) Start() {
	if s == nil {
		return
	}
	s.loopOnce.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		s.cancel = cancel
		go func() {
			// 首轮等一个完整周期，不在启动后立刻跑。
			//
			// 原来只等 40 秒：每次发版重启都会紧跟着探测一轮，于是「发版」和
			// 「多一次探测」强绑定。运营一天发几次版，就多几轮探测；某个上游
			// 模型只要在这几分钟里抖一下，就会收到一封告警（下一轮成功再补一封
			// 恢复）。重启不需要重新体检——状态表里躺着上一轮结果，看板照常显示。
			cfg := s.loadConfig(ctx)
			wait := time.Duration(cfg.IntervalMinutes) * time.Minute
			if wait <= 0 {
				wait = 10 * time.Minute
			}
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return
			}
			for {
				s.runScheduled(ctx)
				cfg := s.loadConfig(ctx)
				wait := time.Duration(cfg.IntervalMinutes) * time.Minute
				if wait <= 0 {
					wait = 10 * time.Minute
				}
				select {
				case <-time.After(wait):
				case <-ctx.Done():
					return
				}
			}
		}()
	})
}

// Stop 停止后台循环，并主动交还 leader 锁。
func (s *ModelProbeService) Stop() {
	if s == nil || s.cancel == nil {
		return
	}
	s.cancel()
	s.releaseLeadershipOnShutdown()
}

// releaseLeadershipOnShutdown 释放本实例持有的 leader 锁。
//
// 不释放的话，容器重启后旧锁还要占满 15 分钟 TTL：新实例每轮 SetNX 都失败、
// 直接返回，表现是「新版本已经部署，但状态表一动不动」，排查成本极高（真踩过）。
// 优雅退出覆盖部署重启这个最常见的场景；进程崩溃时仍靠 TTL 兜底。
func (s *ModelProbeService) releaseLeadershipOnShutdown() {
	if s.redisClient == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := modelProbeReleaseScript.Run(ctx, s.redisClient,
		[]string{modelProbeLeaderLockKey}, s.instanceID).Result(); err != nil {
		slog.Warn("model probe leader lock release on shutdown failed", "error", err)
	}
}

func (s *ModelProbeService) runScheduled(ctx context.Context) {
	cfg := s.loadConfig(ctx)
	if !cfg.Enabled {
		return
	}
	runCtx, cancel := context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	if err := s.RunOnce(runCtx); err != nil && runCtx.Err() == nil {
		slog.Warn("model probe run failed", "error", err)
	}
}

// acquireLeadership 多实例部署时只让一台执行探测，避免同一模型被重复打 3×N 次。
//
// 用 SET NX PX（SetNX）而不是 Lua：Redis 集群/代理对 SET 的选项顺序敏感，
// 自造脚本容易写出 SET ... PEXPIRE 这种不存在的语法（线上真踩过）。
// 跑完立刻释放，否则 TTL（15 分钟）会挡住 10 分钟后的下一轮。
func (s *ModelProbeService) acquireLeadership(ctx context.Context) (func(), bool) {
	if s.redisClient == nil {
		return func() {}, true
	}
	ok, err := s.redisClient.SetNX(ctx, modelProbeLeaderLockKey, s.instanceID, modelProbeLeaderLockTTL).Result()
	if err != nil {
		// 锁不可用不该让探测停摆：宁可多打一遍，也不要整片空白。
		slog.Warn("model probe leader lock unavailable, running anyway", "error", err)
		return func() {}, true
	}
	if !ok {
		return nil, false
	}
	release := func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if _, err := modelProbeReleaseScript.Run(releaseCtx, s.redisClient,
			[]string{modelProbeLeaderLockKey}, s.instanceID).Result(); err != nil {
			slog.Warn("model probe leader lock release failed", "error", err)
		}
	}
	return release, true
}

// loadConfig 读取探测配置，读不到就用默认值（功能默认可用的前提是存在收件人）。
func (s *ModelProbeService) loadConfig(ctx context.Context) ModelProbeConfig {
	if s.settingRepo == nil {
		return DefaultModelProbeConfig()
	}
	raw, err := s.settingRepo.GetValue(ctx, ModelProbeConfigKey)
	if err != nil {
		return DefaultModelProbeConfig()
	}
	return decodeModelProbeConfig(raw)
}

// GetConfig 供管理端读取配置。
func (s *ModelProbeService) GetConfig(ctx context.Context) ModelProbeConfig {
	return s.loadConfig(ctx)
}

// SaveConfig 保存配置。返回归一化后的结果，前端据此回填。
func (s *ModelProbeService) SaveConfig(ctx context.Context, cfg ModelProbeConfig) (ModelProbeConfig, error) {
	cfg.Normalize()
	if s.settingRepo == nil {
		return cfg, fmt.Errorf("setting repository unavailable")
	}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return cfg, err
	}
	if err := s.settingRepo.Set(ctx, ModelProbeConfigKey, string(encoded)); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// RunOnce 执行一轮完整探测。后台循环用；多实例下只有抢到锁的那台会跑。
func (s *ModelProbeService) RunOnce(ctx context.Context) error {
	return s.runOnce(ctx, false)
}

// runOnce 是 RunOnce / ProbeNow 的共用实现。
//
// skipLeader=true 时不抢锁：运维点「立即探测」的语义是「现在就跑一遍」，
// 因为别的实例持锁而静默返回 200、实际什么都没做，是最坏的失败方式
// （接口看着成功、页面看着没变，人只能怀疑功能坏了）。跨实例重叠最坏是
// 多打一遍上游，比「看起来跑了其实没跑」便宜得多。
func (s *ModelProbeService) runOnce(ctx context.Context, skipLeader bool) error {
	if s == nil || s.repo == nil {
		return nil
	}
	if !skipLeader {
		release, leader := s.acquireLeadership(ctx)
		if !leader {
			return nil
		}
		defer release()
	}

	cfg := s.loadConfig(ctx)
	targets, err := s.resolveTargets(ctx)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return nil
	}

	// 探测目标 = 系统当前在售模型（渠道/账号 mapping 白名单）。把状态表收敛到
	// 这份清单：下架模型的旧行不清掉，仪表盘探测卡会一直挂着残留模型。
	// 目标清单为空时上面已提前返回，不会误删全部状态。
	keep := make([]string, 0, len(targets))
	for _, t := range targets {
		keep = append(keep, t.Model)
	}
	if removed, err := s.repo.DeleteModelProbeStatusesNotIn(ctx, keep); err != nil {
		slog.Warn("model probe stale status prune failed", "error", err)
	} else if removed > 0 {
		slog.Info("model probe stale statuses pruned", "removed", removed, "kept", len(keep))
	}

	previous, err := s.repo.ListModelProbeStatuses(ctx)
	if err != nil {
		return err
	}
	prevMap := make(map[string]*ModelProbeStatus, len(previous))
	for _, row := range previous {
		if row != nil {
			prevMap[row.Model] = row
		}
	}

	if !s.running.CompareAndSwap(false, true) {
		return nil
	}
	defer func() {
		s.running.Store(false)
		s.lastRun.Store(time.Now().Unix())
	}()

	// 并发度固定 3：13 个模型 × 3 次 ≈ 39 次请求，串行要几分钟；
	// 并发再高会在上游高峰期制造额外压力，反而干扰真实业务。
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var allAttempts []*ModelProbeAttempt

	for _, target := range targets {
		target := target
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			status, attempts := s.probeOne(ctx, target, cfg)
			prev := prevMap[status.Model]
			status.OfflineRounds = nextOfflineRounds(status, prev)
			mu.Lock()
			allAttempts = append(allAttempts, attempts...)
			mu.Unlock()

			if err := s.repo.UpsertModelProbeStatus(ctx, status); err != nil {
				slog.Warn("model probe status upsert failed", "model", status.Model, "error", err)
				return
			}
			s.maybeNotify(ctx, cfg, status, prev, attempts)
		}()
	}
	wg.Wait()

	if len(allAttempts) > 0 {
		if err := s.repo.InsertModelProbeAttempts(ctx, allAttempts); err != nil {
			slog.Warn("model probe attempts insert failed", "error", err)
		}
	}
	if _, err := s.repo.DeleteModelProbeAttemptsBefore(ctx, time.Now().UTC().Add(-modelProbeResultRetention)); err != nil {
		slog.Warn("model probe cleanup failed", "error", err)
	}
	return nil
}

// probeOne 对单个目标执行 Attempts 次探测，并汇总成状态行。
func (s *ModelProbeService) probeOne(ctx context.Context, t probeTarget, cfg ModelProbeConfig) (*ModelProbeStatus, []*ModelProbeAttempt) {
	now := time.Now().UTC()
	status := &ModelProbeStatus{
		Model:         t.Model,
		Platform:      t.Platform,
		AccountID:     t.AccountID,
		AccountName:   t.AccountName,
		UpstreamModel: t.UpstreamModel,
		Probed:        t.SkipReason == "",
		Healthy:       true,
		LastCheckedAt: &now,
	}
	if t.SkipReason != "" {
		status.LastError = t.SkipReason
		status.SkipReason = t.SkipReason
		return status, nil
	}

	attempts := make([]*ModelProbeAttempt, 0, cfg.Attempts)
	successes := 0
	var lastErr string
	var lastStatus *int
	var lastLatency *int
	gap := s.attemptGap
	if gap <= 0 {
		gap = modelProbeAttemptGap
	}

	for i := 1; i <= cfg.Attempts; i++ {
		if i > 1 {
			select {
			case <-time.After(gap):
			case <-ctx.Done():
				i = cfg.Attempts + 1
				continue
			}
		}
		attemptCtx, cancel := context.WithTimeout(ctx, time.Duration(cfg.TimeoutSeconds)*time.Second)
		code, latency, err := s.probe(attemptCtx, t, "hi")
		cancel()

		attempt := &ModelProbeAttempt{
			Model:         t.Model,
			AccountID:     t.AccountID,
			AccountName:   t.AccountName,
			UpstreamModel: t.UpstreamModel,
			Attempt:       i,
			OK:            err == nil,
			CheckedAt:     time.Now().UTC(),
		}
		if code > 0 {
			c := code
			attempt.StatusCode = &c
			lastStatus = &c
		}
		if latency > 0 {
			ms := int(latency / time.Millisecond)
			attempt.LatencyMs = &ms
			lastLatency = &ms
		}
		if err != nil {
			attempt.Error = truncateMessage(err.Error())
			lastErr = attempt.Error
		} else {
			successes++
			lastErr = ""
		}
		attempts = append(attempts, attempt)
	}

	status.LastStatusCode = lastStatus
	status.LastLatencyMs = lastLatency
	if successes > 0 {
		status.Healthy = true
		status.ConsecutiveFailures = 0
		status.LastSuccessAt = &now
		status.LastError = ""
		return status, attempts
	}

	// 全部失败才算离线。
	status.Healthy = false
	status.ConsecutiveFailures = cfg.Attempts
	status.LastError = lastErr
	return status, attempts
}

// pickRoute 为单个模型挑落点：真实流量优先，没有（或落点脏）才用账号映射兜底。
// 返回 (落点, 是否命中, 是否来自兜底)。
func pickRoute(name string, traffic, mapping map[string]ModelRouteRef) (ModelRouteRef, bool, bool) {
	if ref, ok := traffic[name]; ok && ref.AccountID > 0 {
		return ref, true, false
	}
	if ref, ok := mapping[name]; ok && ref.AccountID > 0 {
		return ref, true, true
	}
	return ModelRouteRef{}, false, false
}

// resolveTargets 把「模型广场里的模型」解析成可探测的目标。
//
// 落点有两路来源，按可信度排序：
//  1. 真实流量反查（usage_logs 里该模型最近一次命中的 account + upstream_model）。
//     这是「实际打到了哪里」，与线上天然一致，优先采用；
//  2. 账号凭据的 model_mapping（对外模型 → 上游模型名）。零流量模型没有历史调用可反查，
//     但它在账号映射里是声明过的，据此仍能构造探测目标。没有这层兜底，新上架模型会
//     一直挂在「未探测」，健康监控对最新的模型恰好失明——而新模型恰恰最容易挂。
func (s *ModelProbeService) resolveTargets(ctx context.Context) ([]probeTarget, error) {
	models, err := s.plazaModels(ctx)
	if err != nil {
		return nil, err
	}
	if len(models) == 0 {
		return nil, nil
	}

	routes, err := s.repo.ListRecentModelRoutes(ctx, time.Now().UTC().Add(-modelProbeRouteLookback))
	if err != nil {
		return nil, err
	}
	routeMap := make(map[string]ModelRouteRef, len(routes))
	for _, ref := range routes {
		routeMap[ref.Model] = ref
	}
	mappingMap := s.mappingRoutes(ctx)

	names := make([]string, 0, len(models))
	for name := range models {
		names = append(names, name)
	}
	sort.Strings(names)

	targets := make([]probeTarget, 0, len(names))
	fromMapping := 0
	for _, name := range names {
		ref, ok, viaMapping := pickRoute(name, routeMap, mappingMap)
		if viaMapping {
			fromMapping++
		}
		if !ok {
			targets = append(targets, probeTarget{
				Model: name, Platform: models[name],
				SkipReason: "近 7 天无调用记录，且账号 model_mapping 未声明该模型",
			})
			continue
		}
		account, err := s.accounts.GetByID(ctx, ref.AccountID)
		if err != nil || account == nil {
			targets = append(targets, probeTarget{
				Model: name, Platform: models[name],
				UpstreamModel: ref.UpstreamModel,
				SkipReason:    "上游账号不存在或已删除",
			})
			continue
		}

		provider, ok := probeProviderFor(account.Platform)
		if !ok {
			targets = append(targets, probeTarget{
				Model: name, Platform: account.Platform,
				AccountID:     &account.ID,
				AccountName:   account.Name,
				UpstreamModel: ref.UpstreamModel,
				SkipReason:    "该平台协议不支持探测（无 chat 端点）",
			})
			continue
		}
		apiKey := account.GetCredential("api_key")
		endpoint := account.GetBaseURL()
		if strings.TrimSpace(apiKey) == "" || strings.TrimSpace(endpoint) == "" {
			targets = append(targets, probeTarget{
				Model: name, Platform: account.Platform,
				AccountID:     &account.ID,
				AccountName:   account.Name,
				UpstreamModel: ref.UpstreamModel,
				SkipReason:    "上游账号缺少可用的 API Key 或 Base URL",
			})
			continue
		}

		accountID := account.ID
		targets = append(targets, probeTarget{
			Model:         name,
			Platform:      account.Platform,
			AccountID:     &accountID,
			AccountName:   account.Name,
			UpstreamModel: ref.UpstreamModel,
			Provider:      provider,
			Endpoint:      endpoint,
			APIKey:        apiKey,
		})
	}
	if fromMapping > 0 {
		slog.Info("model probe resolved targets by account mapping fallback",
			"models", len(targets), "from_mapping", fromMapping)
	}
	return targets, nil
}

// mappingRoutes 取「账号 model_mapping 声明过的对外模型 → 落点」作为兜底。
//
// 查询失败只记日志、返回空表：兜底是尽力而为，不能因为一条辅助查询把整轮探测拖垮
// ——真实流量反查那一路仍然可用，退化后的行为就是兜底上线前的样子。
func (s *ModelProbeService) mappingRoutes(ctx context.Context) map[string]ModelRouteRef {
	if s.repo == nil {
		return nil
	}
	refs, err := s.repo.ListAccountModelRoutes(ctx)
	if err != nil {
		slog.Warn("model probe fallback route lookup failed", "error", err)
		return nil
	}
	out := make(map[string]ModelRouteRef, len(refs))
	for _, ref := range refs {
		if ref.AccountID <= 0 {
			continue
		}
		if _, exists := out[ref.Model]; exists {
			continue
		}
		out[ref.Model] = ref
	}
	return out
}

// plazaModels 返回「对外模型名 → 平台」的去重集合。
func (s *ModelProbeService) plazaModels(ctx context.Context) (map[string]string, error) {
	if s.plaza == nil {
		return nil, nil
	}
	groups, err := s.plaza.ListGroups(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, 32)
	for _, group := range groups {
		for _, model := range group.Models {
			name := strings.TrimSpace(model.Name)
			if name == "" {
				continue
			}
			if _, exists := out[name]; !exists {
				out[name] = model.Platform
			}
		}
	}
	return out, nil
}

// GetOverview 返回仪表盘窗口所需的模型状态。
func (s *ModelProbeService) GetOverview(ctx context.Context) (*ModelProbeOverview, error) {
	rows, err := s.repo.ListModelProbeStatuses(ctx)
	if err != nil {
		return nil, err
	}
	overview := &ModelProbeOverview{
		Config:  s.loadConfig(ctx),
		Models:  make([]ModelProbeStatus, 0, len(rows)),
		Running: s.running.Load(),
	}
	var latest *time.Time
	for _, row := range rows {
		if row == nil {
			continue
		}
		if row.LastCheckedAt != nil && (latest == nil || row.LastCheckedAt.After(*latest)) {
			v := *row.LastCheckedAt
			latest = &v
		}
		if !row.Probed {
			overview.Unprobed++
		} else if row.Healthy {
			overview.Healthy++
		} else {
			overview.Offline++
		}
		overview.Models = append(overview.Models, *row)
	}
	overview.UpdatedAt = latest
	return overview, nil
}

// ListAttempts 返回指定模型（留空=全部）最近 window 内的探测明细。
func (s *ModelProbeService) ListAttempts(ctx context.Context, model string, window time.Duration) ([]*ModelProbeAttempt, error) {
	if s == nil || s.repo == nil {
		return nil, nil
	}
	if window <= 0 || window > 7*24*time.Hour {
		window = 24 * time.Hour
	}
	return s.repo.ListModelProbeAttempts(ctx, strings.TrimSpace(model), time.Now().UTC().Add(-window))
}

// ProbeNow 手动触发一轮探测。
// ProbeNow 由管理端「立即探测」调用：不受 leader 锁约束，见 runOnce。
func (s *ModelProbeService) ProbeNow(ctx context.Context) error {
	return s.runOnce(ctx, true)
}

// nextOfflineRounds 维护「连续判离线轮数」。
//
// 与 consecutive_failures 不同：后者是单轮内失败了几次尝试（秒级抖动），
// 这里数的是「连续多少轮都没通过」。只有后者能区分「上游真的挂了」和
// 「免费模型这一分钟在限流」——后者下一轮就恢复，不值得发一封告警。
func nextOfflineRounds(current, previous *ModelProbeStatus) int {
	if current == nil || !current.Probed || current.Healthy {
		return 0
	}
	if previous != nil && previous.Probed && !previous.Healthy && previous.OfflineRounds > 0 {
		return previous.OfflineRounds + 1
	}
	return 1
}

// maybeNotify 在「连续 N 轮判定离线」且冷却到期时发邮件；恢复时按配置补发。
func (s *ModelProbeService) maybeNotify(ctx context.Context, cfg ModelProbeConfig, current, previous *ModelProbeStatus, attempts []*ModelProbeAttempt) {
	if current == nil || !current.Probed {
		return
	}
	now := time.Now().UTC()

	if current.Healthy {
		// 恢复邮件只在「确实发过告警」时补发。
		//
		// 原先只要上一轮是离线就发，于是抖动模型会走出一条
		// 离线(未达告警门槛) → 恢复 的路径：人根本没收到告警，却收到一封「已恢复」。
		if cfg.NotifyRecovery && previous != nil && previous.Probed && !previous.Healthy && previous.AlertedAt != nil {
			current.RecoveredAt = &now
			if err := s.repo.UpsertModelProbeStatus(ctx, current); err != nil {
				slog.Warn("model probe recovery status update failed", "model", current.Model, "error", err)
			}
			s.sendEmail(ctx, cfg, buildModelProbeRecoverySubject(current),
				buildModelProbeRecoveryHTML(current, s.siteName(ctx)))
		}
		return
	}

	threshold := cfg.OfflineRounds
	if threshold <= 0 {
		threshold = 1
	}
	if current.OfflineRounds < threshold {
		slog.Info("model probe offline below alert threshold",
			"model", current.Model, "rounds", current.OfflineRounds, "threshold", threshold)
		return
	}

	if cfg.CooldownMinutes > 0 && previous != nil && previous.AlertedAt != nil {
		if now.Sub(*previous.AlertedAt) < time.Duration(cfg.CooldownMinutes)*time.Minute {
			return
		}
	}
	current.AlertedAt = &now
	if err := s.repo.UpsertModelProbeStatus(ctx, current); err != nil {
		slog.Warn("model probe alert status update failed", "model", current.Model, "error", err)
	}
	s.sendEmail(ctx, cfg, buildModelProbeAlertSubject(current),
		buildModelProbeAlertHTML(current, attempts, s.siteName(ctx)))
	slog.Warn("model probe offline alert", "model", current.Model, "account", current.AccountName,
		"upstream_model", current.UpstreamModel, "rounds", current.OfflineRounds, "last_error", current.LastError)
}

func (s *ModelProbeService) siteName(ctx context.Context) string {
	name := "SmartToken Foundry"
	if s.settingRepo == nil {
		return name
	}
	if v, err := s.settingRepo.GetValue(ctx, SettingKeySiteName); err == nil && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return name
}

func (s *ModelProbeService) resolveRecipients(ctx context.Context, cfg ModelProbeConfig) []string {
	if len(cfg.Recipients) > 0 {
		return sanitizeUsageAlertRecipients(cfg.Recipients)
	}
	if s.settingRepo == nil {
		return nil
	}
	raw, err := s.settingRepo.GetValue(ctx, UsageAlertDefaultRecipientsKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return nil
	}
	entries := ParseNotifyEmails(raw)
	emails := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Disabled {
			continue
		}
		emails = append(emails, entry.Email)
	}
	return sanitizeUsageAlertRecipients(emails)
}

func (s *ModelProbeService) sendEmail(ctx context.Context, cfg ModelProbeConfig, subject, body string) {
	if s.emailService == nil {
		return
	}
	recipients := s.resolveRecipients(ctx, cfg)
	if len(recipients) == 0 {
		slog.Warn("model probe email skipped: no recipients configured", "subject", subject)
		return
	}
	for _, recipient := range recipients {
		sendCtx, cancel := context.WithTimeout(ctx, modelProbeEmailTimeout)
		err := s.emailService.SendEmail(sendCtx, recipient, subject, body)
		cancel()
		if err != nil {
			slog.Warn("model probe email failed", "recipient", recipient, "error", err)
		}
	}
}

// SendTestEmail 发一封样例邮件，供管理端验证 SMTP。
func (s *ModelProbeService) SendTestEmail(ctx context.Context, recipients []string) error {
	if s.emailService == nil {
		return fmt.Errorf("email service unavailable")
	}
	list := sanitizeUsageAlertRecipients(recipients)
	if len(list) == 0 {
		list = s.resolveRecipients(ctx, s.loadConfig(ctx))
	}
	if len(list) == 0 {
		return fmt.Errorf("no recipients")
	}
	sample := &ModelProbeStatus{
		Model: "sample-model", Platform: "openai", AccountName: "示例账号",
		UpstreamModel: "sample-model", Healthy: false, ConsecutiveFailures: 3,
		LastError: "upstream HTTP 503: service unavailable",
	}
	attempts := []*ModelProbeAttempt{
		{Attempt: 1, OK: false, StatusCode: intPtr(503), Error: "upstream HTTP 503"},
		{Attempt: 2, OK: false, StatusCode: intPtr(503), Error: "upstream HTTP 503"},
		{Attempt: 3, OK: false, StatusCode: intPtr(503), Error: "upstream HTTP 503"},
	}
	subject := "[测试] " + buildModelProbeAlertSubject(sample)
	body := buildModelProbeAlertHTML(sample, attempts, s.siteName(ctx))
	var lastErr error
	for _, recipient := range list {
		sendCtx, cancel := context.WithTimeout(ctx, modelProbeEmailTimeout)
		err := s.emailService.SendEmail(sendCtx, recipient, subject, body)
		cancel()
		if err != nil {
			lastErr = err
		}
	}
	return lastErr
}

// buildModelProbeAlertSubject / RecoverySubject 由邮件模板使用。
func buildModelProbeAlertSubject(s *ModelProbeStatus) string {
	return fmt.Sprintf("【模型离线告警】%s 连续探测失败", s.Model)
}

func buildModelProbeRecoverySubject(s *ModelProbeStatus) string {
	return fmt.Sprintf("【模型恢复】%s 已恢复可用", s.Model)
}

func buildModelProbeAlertHTML(status *ModelProbeStatus, attempts []*ModelProbeAttempt, siteName string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<p>%s 检测到模型 <strong>%s</strong> 连续探测失败，当前判定为<strong>离线</strong>。</p>`, htmlescape.EscapeString(siteName), htmlescape.EscapeString(status.Model))
	b.WriteString(`<table cellpadding="6" cellspacing="0" border="1" style="border-collapse:collapse;font-size:13px">`)
	rows := [][2]string{
		{"对外模型", status.Model},
		{"上游账号", status.AccountName},
		{"上游模型", status.UpstreamModel},
		{"平台", status.Platform},
		{"连续失败", fmt.Sprintf("%d 次", status.ConsecutiveFailures)},
		{"最后错误", status.LastError},
	}
	for _, row := range rows {
		fmt.Fprintf(&b, `<tr><td style="background:#f5f7fa">%s</td><td>%s</td></tr>`,
			htmlescape.EscapeString(row[0]), htmlescape.EscapeString(row[1]))
	}
	b.WriteString(`</table><p style="margin-top:12px">探测明细：</p>`)
	b.WriteString(`<table cellpadding="6" cellspacing="0" border="1" style="border-collapse:collapse;font-size:13px">`)
	b.WriteString(`<tr style="background:#f5f7fa"><th>#</th><th>结果</th><th>状态码</th><th>耗时</th><th>错误</th></tr>`)
	for _, a := range attempts {
		result := "成功"
		if !a.OK {
			result = "失败"
		}
		code := "-"
		if a.StatusCode != nil {
			code = fmt.Sprintf("%d", *a.StatusCode)
		}
		latency := "-"
		if a.LatencyMs != nil {
			latency = fmt.Sprintf("%dms", *a.LatencyMs)
		}
		fmt.Fprintf(&b, `<tr><td>%d</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>`,
			a.Attempt, htmlescape.EscapeString(result), htmlescape.EscapeString(code),
			htmlescape.EscapeString(latency), htmlescape.EscapeString(a.Error))
	}
	b.WriteString(`</table>`)
	b.WriteString(`<p style="color:#888;font-size:12px;margin-top:12px">该邮件由模型探测任务自动发送。冷却期内的重复失败不会重复通知。</p>`)
	return b.String()
}

func buildModelProbeRecoveryHTML(status *ModelProbeStatus, siteName string) string {
	return fmt.Sprintf(`<p>%s 检测到模型 <strong>%s</strong> 已恢复可用。</p>
<p>上游账号：%s　上游模型：%s</p>
<p style="color:#888;font-size:12px">该邮件由模型探测任务自动发送。</p>`,
		htmlescape.EscapeString(siteName), htmlescape.EscapeString(status.Model),
		htmlescape.EscapeString(status.AccountName), htmlescape.EscapeString(status.UpstreamModel))
}
