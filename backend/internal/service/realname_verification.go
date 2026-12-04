package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/smarttoken-foundry/stf/internal/pkg/errors"
	"github.com/smarttoken-foundry/stf/internal/pkg/logger"
)

// 实名认证（骨架实现）。
//
// 设计口径（2026-09-18 与用户确认）：
//  1. **认证通道可插拔**：RealnameProvider 接口 + RealnameProviderRegistry 注册表。
//     当前**不注册任何 provider**（刻意的留空实现）—— 待用户提供厂商密钥后，
//     只需新增一个 adapter 并在组装处注册，本文件其余逻辑无需改动。
//  2. **姓名与证件号不落库**：只在调用 provider 时经内存透传，本地仅保存核验结论、
//     第三方流水号与请求元信息（PII 最小化）。任何日志都不得包含姓名与证件号。
//  3. **强制时机 = 充值下单前**（由 PaymentHandler.CreateOrder 调用
//     EnforceRechargeGate），注册与登录不拦截。
//  4. **默认关闭**：config.enabled=false 时全链路零行为变化。

const (
	defaultRealnameTimeoutSeconds = 10
	realnameMinTimeoutSeconds     = 3
	realnameMaxTimeoutSeconds     = 60

	realnameStatusPending  = "pending"
	realnameStatusVerified = "verified"
	realnameStatusFailed   = "failed"
)

var (
	// ErrRealnameProviderUnavailable 总开关已开但认证通道未就绪（未注册 / 未配置 provider）。
	ErrRealnameProviderUnavailable = infraerrors.New(
		503, "REALNAME_PROVIDER_UNAVAILABLE", "实名认证通道尚未配置，请联系管理员",
	)
	// ErrRealnameRequired 充值前需要完成实名认证。
	ErrRealnameRequired = infraerrors.New(
		403, "REALNAME_VERIFICATION_REQUIRED", "请先完成实名认证后再充值",
	)
	// ErrRealnameDisabled 总开关未开启。
	ErrRealnameDisabled = infraerrors.New(
		400, "REALNAME_VERIFICATION_DISABLED", "当前未开启实名认证",
	)
)

// RealnameVerificationConfig 实名认证配置（对应 settings.realname_verification_config）。
type RealnameVerificationConfig struct {
	// Enabled 总开关。默认 false。
	Enabled bool `json:"enabled"`
	// EnforceOnRecharge 是否在充值下单前强制校验。默认 true（总开关开启后生效）。
	EnforceOnRecharge bool `json:"enforce_on_recharge"`
	// Provider 认证通道名，需与已注册的 RealnameProvider.Name() 一致。
	Provider string `json:"provider"`
	// AccessKey / SecretKey 厂商凭据。**不得回传明文**，见 RealnameVerificationConfigView。
	AccessKey string `json:"access_key"`
	SecretKey string `json:"secret_key"`
	// Region 厂商区域（如 cn-hangzhou）。
	Region string `json:"region"`
	// Endpoint 自定义服务地址（留空则用 adapter 内置默认值）。
	Endpoint string `json:"endpoint"`
	// TimeoutSeconds 单次核验超时。
	TimeoutSeconds int `json:"timeout_seconds"`
}

// defaultRealnameVerificationConfig 返回内置默认值（fail-closed：默认不开启）。
func defaultRealnameVerificationConfig() RealnameVerificationConfig {
	return RealnameVerificationConfig{
		Enabled:           false,
		EnforceOnRecharge: true,
		TimeoutSeconds:    defaultRealnameTimeoutSeconds,
	}
}

// RealnameVerificationConfigView 管理端读取用视图：凭据只回传「是否已配置」与掩码尾部。
type RealnameVerificationConfigView struct {
	Enabled             bool   `json:"enabled"`
	EnforceOnRecharge   bool   `json:"enforce_on_recharge"`
	Provider            string `json:"provider"`
	AccessKeyConfigured bool   `json:"access_key_configured"`
	SecretKeyConfigured bool   `json:"secret_key_configured"`
	SecretKeyMasked     string `json:"secret_key_masked"`
	Region              string `json:"region"`
	Endpoint            string `json:"endpoint"`
	TimeoutSeconds      int    `json:"timeout_seconds"`
	// ProviderAvailable 通道是否真的可用（已注册 + 凭据齐备）。
	// 管理端据此判断「开关打开了但通道没配好」这一状态。
	ProviderAvailable  bool     `json:"provider_available"`
	RegisteredProvider []string `json:"registered_providers"`
}

// RealnameStatus 用户侧状态。
type RealnameStatus struct {
	Enabled           bool   `json:"enabled"`
	EnforceOnRecharge bool   `json:"enforce_on_recharge"`
	Verified          bool   `json:"verified"`
	VerifiedAt        string `json:"verified_at,omitempty"`
	Provider          string `json:"provider,omitempty"`
	// ProviderAvailable=false 表示管理员已开启但通道未就绪（用户此时无法完成认证）。
	ProviderAvailable bool `json:"provider_available"`
}

// RealnameVerificationRecord 核验记录。**不含姓名与证件号**。
type RealnameVerificationRecord struct {
	ID            int64      `json:"id"`
	UserID        int64      `json:"user_id"`
	Provider      string     `json:"provider"`
	ProviderTxnID string     `json:"provider_txn_id"`
	Status        string     `json:"status"`
	RequestID     string     `json:"request_id"`
	FailureCode   string     `json:"failure_code"`
	FailureMsg    string     `json:"failure_msg"`
	ClientIP      string     `json:"client_ip"`
	UserAgent     string     `json:"user_agent"`
	CreatedAt     time.Time  `json:"created_at"`
	VerifiedAt    *time.Time `json:"verified_at,omitempty"`
}

// RealnameVerificationRepository 实名核验记录与用户认证标记的持久化。
type RealnameVerificationRepository interface {
	InsertVerification(ctx context.Context, rec *RealnameVerificationRecord) (int64, error)
	UpdateVerificationResult(ctx context.Context, id int64, status, providerTxnID, failureCode, failureMsg string, verifiedAt *time.Time) error
	GetUserVerifiedAt(ctx context.Context, userID int64) (*time.Time, error)
	MarkUserVerified(ctx context.Context, userID int64, at time.Time) error
	ListUserVerifications(ctx context.Context, userID int64, limit int) ([]RealnameVerificationRecord, error)
	ListVerifications(ctx context.Context, status string, userID int64, limit, offset int) ([]RealnameVerificationRecord, error)
}

// RealnameVerifyInput 传给 provider 的核验入参。**仅在内存中存在，不得持久化或记录日志**。
type RealnameVerifyInput struct {
	RealName  string
	IDNumber  string
	UserID    int64
	RequestID string
}

// RealnameVerifyOutcome provider 返回的核验结论。
type RealnameVerifyOutcome struct {
	Passed        bool
	ProviderTxnID string
	FailureCode   string
	FailureMsg    string
}

// RealnameProvider 实名认证通道。新增厂商只需实现本接口并注册。
//
// 实现方注意：入参含姓名与证件号，**禁止把入参写进日志或错误信息**。
type RealnameProvider interface {
	// Name 通道标识，需与配置里的 provider 字段一致。
	Name() string
	// Ready 凭据是否齐备。未就绪时上层不应把用户挡在门外。
	Ready(cfg RealnameVerificationConfig) bool
	// Verify 执行核验。返回的 error 仅表示**调用失败**（网络/凭据问题），
	// 核验不通过在 outcome.Passed=false 中表达。
	Verify(ctx context.Context, cfg RealnameVerificationConfig, in RealnameVerifyInput) (RealnameVerifyOutcome, error)
}

// RealnameProviderRegistry 认证通道注册表。当前刻意为空（骨架阶段）。
type RealnameProviderRegistry struct {
	mu        sync.RWMutex
	providers map[string]RealnameProvider
}

// NewRealnameProviderRegistry 创建注册表。
func NewRealnameProviderRegistry() *RealnameProviderRegistry {
	return &RealnameProviderRegistry{providers: make(map[string]RealnameProvider)}
}

// Register 注册一个通道实现。
func (r *RealnameProviderRegistry) Register(p RealnameProvider) {
	if r == nil || p == nil {
		return
	}
	name := strings.ToLower(strings.TrimSpace(p.Name()))
	if name == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.providers[name] = p
}

// Get 按名称取通道。
func (r *RealnameProviderRegistry) Get(name string) (RealnameProvider, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.providers[strings.ToLower(strings.TrimSpace(name))]
	return p, ok
}

// Names 返回已注册通道名（有序性不保证）。
func (r *RealnameProviderRegistry) Names() []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.providers))
	for name := range r.providers {
		out = append(out, name)
	}
	return out
}

// RealnameService 实名认证服务。
type RealnameService struct {
	repo     RealnameVerificationRepository
	settings SettingRepository
	registry *RealnameProviderRegistry
}

// NewRealnameService 构造服务。
func NewRealnameService(
	repo RealnameVerificationRepository,
	settings SettingRepository,
	registry *RealnameProviderRegistry,
) *RealnameService {
	if registry == nil {
		registry = NewRealnameProviderRegistry()
	}
	return &RealnameService{repo: repo, settings: settings, registry: registry}
}

// normalizeRealnameConfig 归一化配置，非法值回退默认。
func normalizeRealnameConfig(cfg *RealnameVerificationConfig) {
	if cfg == nil {
		return
	}
	cfg.Provider = strings.ToLower(strings.TrimSpace(cfg.Provider))
	cfg.Region = strings.TrimSpace(cfg.Region)
	cfg.Endpoint = strings.TrimSpace(cfg.Endpoint)
	if cfg.TimeoutSeconds <= 0 {
		cfg.TimeoutSeconds = defaultRealnameTimeoutSeconds
	}
	if cfg.TimeoutSeconds < realnameMinTimeoutSeconds {
		cfg.TimeoutSeconds = realnameMinTimeoutSeconds
	}
	if cfg.TimeoutSeconds > realnameMaxTimeoutSeconds {
		cfg.TimeoutSeconds = realnameMaxTimeoutSeconds
	}
}

// GetConfig 读取配置。键缺失或非法时回退默认（默认关闭）。
func (s *RealnameService) GetConfig(ctx context.Context) RealnameVerificationConfig {
	cfg := defaultRealnameVerificationConfig()
	if s == nil || s.settings == nil {
		return cfg
	}
	if ctx == nil {
		ctx = context.Background()
	}
	raw, err := s.settings.GetValue(ctx, SettingKeyRealnameVerificationConfig)
	if err != nil || strings.TrimSpace(raw) == "" {
		return cfg
	}
	parsed := defaultRealnameVerificationConfig()
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return cfg
	}
	normalizeRealnameConfig(&parsed)
	return parsed
}

// providerFor 解析可用通道：名称匹配 + 已注册 + Ready。
func (s *RealnameService) providerFor(cfg RealnameVerificationConfig) (RealnameProvider, bool) {
	if s == nil || s.registry == nil {
		return nil, false
	}
	name := strings.TrimSpace(cfg.Provider)
	if name == "" {
		return nil, false
	}
	p, ok := s.registry.Get(name)
	if !ok || p == nil {
		return nil, false
	}
	if !p.Ready(cfg) {
		return nil, false
	}
	return p, true
}

// GetConfigView 管理端读取配置（凭据脱敏）。
func (s *RealnameService) GetConfigView(ctx context.Context) RealnameVerificationConfigView {
	cfg := s.GetConfig(ctx)
	_, available := s.providerFor(cfg)
	return RealnameVerificationConfigView{
		Enabled:             cfg.Enabled,
		EnforceOnRecharge:   cfg.EnforceOnRecharge,
		Provider:            cfg.Provider,
		AccessKeyConfigured: strings.TrimSpace(cfg.AccessKey) != "",
		SecretKeyConfigured: strings.TrimSpace(cfg.SecretKey) != "",
		SecretKeyMasked:     maskSecretTail(cfg.SecretKey),
		Region:              cfg.Region,
		Endpoint:            cfg.Endpoint,
		TimeoutSeconds:      cfg.TimeoutSeconds,
		ProviderAvailable:   available,
		RegisteredProvider:  s.registry.Names(),
	}
}

// UpdateConfig 管理端写入配置。
//
// 脱敏惯例与项目一致：**凭据留空表示保留旧值**，避免前端回显掩码后把真值覆盖成掩码串。
func (s *RealnameService) UpdateConfig(ctx context.Context, in RealnameVerificationConfig) (RealnameVerificationConfigView, error) {
	if s == nil || s.settings == nil {
		return RealnameVerificationConfigView{}, errors.New("realname service not initialized")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	old := s.GetConfig(ctx)
	next := in
	normalizeRealnameConfig(&next)
	if strings.TrimSpace(next.AccessKey) == "" {
		next.AccessKey = old.AccessKey
	}
	if strings.TrimSpace(next.SecretKey) == "" {
		next.SecretKey = old.SecretKey
	}
	// 开启总开关时要求通道可用，否则会把用户挡在充值门外却无法完成认证。
	if next.Enabled {
		if _, ok := s.providerFor(next); !ok {
			return RealnameVerificationConfigView{}, infraerrors.BadRequest(
				"REALNAME_PROVIDER_NOT_READY",
				"认证通道未就绪（provider 未注册或凭据不完整），无法开启实名认证",
			)
		}
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return RealnameVerificationConfigView{}, fmt.Errorf("marshal realname config: %w", err)
	}
	if err := s.settings.Set(ctx, SettingKeyRealnameVerificationConfig, string(encoded)); err != nil {
		return RealnameVerificationConfigView{}, fmt.Errorf("persist realname config: %w", err)
	}
	logger.LegacyPrintf("service.realname",
		"[Realname] config updated enabled=%t enforce_on_recharge=%t provider=%q",
		next.Enabled, next.EnforceOnRecharge, next.Provider)
	return s.GetConfigView(ctx), nil
}

// Status 读取某用户的实名状态。
func (s *RealnameService) Status(ctx context.Context, userID int64) RealnameStatus {
	cfg := s.GetConfig(ctx)
	_, available := s.providerFor(cfg)
	out := RealnameStatus{
		Enabled:           cfg.Enabled,
		EnforceOnRecharge: cfg.EnforceOnRecharge,
		Provider:          cfg.Provider,
		ProviderAvailable: available,
	}
	if s == nil || s.repo == nil || userID <= 0 {
		return out
	}
	if ctx == nil {
		ctx = context.Background()
	}
	at, err := s.repo.GetUserVerifiedAt(ctx, userID)
	if err != nil || at == nil {
		return out
	}
	out.Verified = true
	out.VerifiedAt = at.UTC().Format(time.RFC3339)
	return out
}

// validateRealnameInput 基本形状校验。不做真实性判断（真实性由 provider 负责）。
//
// 仅返回布尔，**不得把入参回显到错误信息里**。
func validateRealnameInput(realName, idNumber string) error {
	name := strings.TrimSpace(realName)
	number := strings.TrimSpace(idNumber)
	if len([]rune(name)) < 2 || len([]rune(name)) > 64 {
		return infraerrors.BadRequest("INVALID_REALNAME_INPUT", "姓名长度不合法")
	}
	switch len(number) {
	case 15, 18:
	default:
		return infraerrors.BadRequest("INVALID_REALNAME_INPUT", "证件号码长度不合法")
	}
	for _, r := range number {
		if (r >= '0' && r <= '9') || r == 'X' || r == 'x' {
			continue
		}
		return infraerrors.BadRequest("INVALID_REALNAME_INPUT", "证件号码格式不合法")
	}
	return nil
}

// Submit 提交实名认证。
//
// 姓名与证件号只在本次调用栈内存在并透传给 provider；落库仅记录结论与流水号。
func (s *RealnameService) Submit(
	ctx context.Context,
	userID int64,
	realName, idNumber, requestID, clientIP, userAgent string,
) (RealnameStatus, error) {
	if s == nil || s.repo == nil {
		return RealnameStatus{}, errors.New("realname service not initialized")
	}
	cfg := s.GetConfig(ctx)
	if !cfg.Enabled {
		return s.Status(ctx, userID), ErrRealnameDisabled
	}
	provider, ok := s.providerFor(cfg)
	if !ok {
		return s.Status(ctx, userID), ErrRealnameProviderUnavailable
	}
	if err := validateRealnameInput(realName, idNumber); err != nil {
		return s.Status(ctx, userID), err
	}
	if ctx == nil {
		ctx = context.Background()
	}

	rec := &RealnameVerificationRecord{
		UserID:    userID,
		Provider:  provider.Name(),
		Status:    realnameStatusPending,
		RequestID: requestID,
		ClientIP:  clientIP,
		UserAgent: truncateString(userAgent, 512),
	}
	id, err := s.repo.InsertVerification(ctx, rec)
	if err != nil {
		return s.Status(ctx, userID), fmt.Errorf("record realname attempt: %w", err)
	}

	verifyCtx, cancel := context.WithTimeout(ctx, time.Duration(cfg.TimeoutSeconds)*time.Second)
	defer cancel()

	outcome, verifyErr := provider.Verify(verifyCtx, cfg, RealnameVerifyInput{
		RealName:  strings.TrimSpace(realName),
		IDNumber:  strings.TrimSpace(idNumber),
		UserID:    userID,
		RequestID: requestID,
	})
	if verifyErr != nil {
		// 调用失败：记录失败原因（**不含 PII**），但不据此判定用户实名失败
		_ = s.repo.UpdateVerificationResult(ctx, id, realnameStatusFailed, "", "PROVIDER_CALL_FAILED", verifyErr.Error(), nil)
		logger.LegacyPrintf("service.realname",
			"[Realname] provider call failed user_id=%d provider=%s err=%v", userID, provider.Name(), verifyErr)
		return s.Status(ctx, userID), ErrRealnameProviderUnavailable
	}

	if !outcome.Passed {
		_ = s.repo.UpdateVerificationResult(ctx, id, realnameStatusFailed, outcome.ProviderTxnID,
			outcome.FailureCode, outcome.FailureMsg, nil)
		logger.LegacyPrintf("service.realname",
			"[Realname] verification rejected user_id=%d provider=%s code=%s", userID, provider.Name(), outcome.FailureCode)
		return s.Status(ctx, userID), infraerrors.New(
			422, "REALNAME_VERIFICATION_FAILED", firstNonEmpty(outcome.FailureMsg, "实名信息核验未通过"),
		)
	}

	now := time.Now().UTC()
	if err := s.repo.UpdateVerificationResult(ctx, id, realnameStatusVerified, outcome.ProviderTxnID, "", "", &now); err != nil {
		return s.Status(ctx, userID), fmt.Errorf("persist realname result: %w", err)
	}
	if err := s.repo.MarkUserVerified(ctx, userID, now); err != nil {
		return s.Status(ctx, userID), fmt.Errorf("mark user verified: %w", err)
	}
	logger.LegacyPrintf("service.realname",
		"[Realname] verification passed user_id=%d provider=%s", userID, provider.Name())
	return s.Status(ctx, userID), nil
}

// EnforceRechargeGate 充值下单前的强制校验。
//
// 口径：
//   - 总开关关 / 未启用充值前强制 ⇒ 放行。
//   - 已实名 ⇒ 放行。
//   - **通道不可用时放行**（刻意的可用性取舍）：若通道没配好就拦截，用户会被挡在充值门外
//     却又无法完成认证 —— 形成死锁并直接影响收入。此时放行并打告警，由运维尽快补齐通道。
//     通道就绪后同一入口即变为真实拦截。
func (s *RealnameService) EnforceRechargeGate(ctx context.Context, userID int64) error {
	cfg := s.GetConfig(ctx)
	if !cfg.Enabled || !cfg.EnforceOnRecharge {
		return nil
	}
	if _, ok := s.providerFor(cfg); !ok {
		logger.LegacyPrintf("service.realname",
			"[Realname] 总开关已开但通道未就绪，充值拦截降级放行（provider=%q）", cfg.Provider)
		return nil
	}
	status := s.Status(ctx, userID)
	if status.Verified {
		return nil
	}
	return ErrRealnameRequired
}

// ListUserVerifications 用户侧查询自己的核验记录。
func (s *RealnameService) ListUserVerifications(ctx context.Context, userID int64, limit int) ([]RealnameVerificationRecord, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("realname service not initialized")
	}
	return s.repo.ListUserVerifications(ctx, userID, limit)
}

// ListVerifications 管理端查询核验记录。
func (s *RealnameService) ListVerifications(ctx context.Context, status string, userID int64, limit, offset int) ([]RealnameVerificationRecord, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("realname service not initialized")
	}
	return s.repo.ListVerifications(ctx, strings.TrimSpace(status), userID, limit, offset)
}
