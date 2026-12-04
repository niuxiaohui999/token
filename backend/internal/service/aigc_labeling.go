package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	infraerrors "github.com/smarttoken-foundry/stf/internal/pkg/errors"
	"github.com/smarttoken-foundry/stf/internal/pkg/logger"
	"golang.org/x/sync/singleflight"
)

// 生成合成内容标识（配置 + 交付通道标识）。
//
// 法规依据：《人工智能生成合成内容标识办法》第五条要求隐式标识写入
// 「生成合成内容属性 + 服务提供者名称或编码 + 内容编号」。
//
// 现状（2026-09-18 实测）：
//   - 上游火山方舟已在生成物文件内写入 C2PA 内容凭证（digitalSourceType=
//     trainedAlgorithmicMedia / softwareAgent=Volcengine_Ark_CN），并带签名证书；
//   - 直接上游（电信天翼）无任何标识，纯转发层；
//   - 本平台无自有公众内容展示面（纯 API 中转）。
//
// 口径（2026-09-20 与用户确认，方案 A②）：
//  1. **不改文件字节**。上游 C2PA 带完整性校验（c2pa.hash.bmff.v3），任何改写
//     等于删除既有标识（第十条禁止）—— 视频交付链路禁止转码/重封装。
//  2. 本平台的标识落在**交付通道**（API 响应头），不动响应体、不动文件；
//     既让本平台的标识真实存在于交付环节，又不触碰上游签名。
//  3. **默认关闭**：enabled=false 或编码/名称皆空时，中间件一个头都不发，
//     线上行为零变化。
//
// ⚠️ 响应头为**本平台自定格式，非国标字段**。强制性国标 GB 45438-2025
// 《网络安全技术 人工智能生成合成内容标识方法》的字段与样式规格尚未取得，
// 取得后需按其校正（尤其附录 E 元数据隐式标识格式）。

const (
	aigcLabelingFieldMaxLen = 128

	// 热路径（每个网关请求）读取配置的进程内缓存。
	aigcLabelingCacheTTL      = 60 * time.Second
	aigcLabelingCacheErrorTTL = 5 * time.Second
)

// AIGCLabelingConfig 生成合成内容标识配置（对应 settings.aigc_labeling_config）。
type AIGCLabelingConfig struct {
	// Enabled 是否在交付通道回传标识。**默认 false**（默认关闭，线上零变化）。
	Enabled bool `json:"enabled"`
	// ProviderCode 本平台的服务提供者编码（备案号）。**待下发，当前留空占位**。
	ProviderCode string `json:"provider_code"`
	// ProviderName 本平台的服务提供者名称。名称与编码为「或」的关系，可只填其一。
	ProviderName string `json:"provider_name"`
}

// AIGCDeliveryLabel 交付通道标识（网关中间件回传到响应头）。
//
// 同时满足两个条件才存在：Enabled=true 且编码/名称至少有一个非空。
type AIGCDeliveryLabel struct {
	ProviderCode string
	ProviderName string
}

// cachedAIGCLabelingConfig 进程内缓存项。
type cachedAIGCLabelingConfig struct {
	cfg       AIGCLabelingConfig
	expiresAt int64
}

// defaultAIGCLabelingConfig 返回内置默认值：全空 + 关闭（占位状态）。
//
// **刻意不预设任何默认编码/名称** —— 猜一个填进去比留空更危险：
// 留空是「未配置」这个可被检查的明确状态，猜错则是「配置了错的信息」。
func defaultAIGCLabelingConfig() AIGCLabelingConfig {
	return AIGCLabelingConfig{}
}

// AIGCLabelingConfigView 管理端读取视图。
//
// 当前字段与配置本体一致（均为可公开的服务提供者信息）。保留独立视图是为了
// 将来若加入非公开字段（如内部校验凭据）时，不必改变管理端读取契约。
type AIGCLabelingConfigView struct {
	Enabled      bool   `json:"enabled"`
	ProviderCode string `json:"provider_code"`
	ProviderName string `json:"provider_name"`
	// Configured 是否已配置完成（编码与名称至少有一个非空）。
	Configured bool `json:"configured"`
	// Active 是否真的在交付通道生效（已启用 **且** 已配置）。
	Active bool `json:"active"`
	// FieldMaxLen 前端提示用：各字段允许的最大字符数。
	FieldMaxLen int `json:"field_max_len"`
}

// AIGCLabelingInfo 对外公开的标识信息（免认证可读）。
//
// 用途：协议页 / 页脚等位置公示服务提供者信息。**不含任何敏感内容**。
type AIGCLabelingInfo struct {
	ProviderCode string `json:"provider_code"`
	ProviderName string `json:"provider_name"`
	Configured   bool   `json:"configured"`
}

// AIGCLabelingService 生成合成内容标识配置服务。
type AIGCLabelingService struct {
	settings SettingRepository
	cache    atomic.Value // *cachedAIGCLabelingConfig
	sf       singleflight.Group
}

// NewAIGCLabelingService 构造服务。
func NewAIGCLabelingService(settings SettingRepository) *AIGCLabelingService {
	return &AIGCLabelingService{settings: settings}
}

// normalizeAIGCLabelingConfig 归一化：去首尾空白。
func normalizeAIGCLabelingConfig(cfg *AIGCLabelingConfig) {
	if cfg == nil {
		return
	}
	cfg.ProviderCode = strings.TrimSpace(cfg.ProviderCode)
	cfg.ProviderName = strings.TrimSpace(cfg.ProviderName)
}

// validateAIGCLabelingField 字段安全校验。
//
// **刻意不校验「格式」** —— 服务提供者编码的具体格式由强制性国家标准规定，
// 在取得标准原文之前自行臆断格式（长度、字符集、前缀）会把合法编码挡在门外。
// 这里只做与格式无关的安全约束：长度上限 + 禁止控制字符。
func validateAIGCLabelingField(label, value string) error {
	if len([]rune(value)) > aigcLabelingFieldMaxLen {
		return infraerrors.BadRequest("AIGC_LABELING_FIELD_TOO_LONG",
			label+"长度不得超过 128 个字符")
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return infraerrors.BadRequest("AIGC_LABELING_FIELD_INVALID",
				label+"不得包含控制字符")
		}
	}
	return nil
}

// loadConfig 读取并解析配置。键缺失 / 非法时回退默认；
// 返回 error 仅表示**读库失败**（供热路径缓存据此回落「最近一次已知值」而非默认值）。
func (s *AIGCLabelingService) loadConfig(ctx context.Context) (AIGCLabelingConfig, error) {
	cfg := defaultAIGCLabelingConfig()
	if s == nil || s.settings == nil {
		return cfg, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	raw, err := s.settings.GetValue(ctx, SettingKeyAIGCLabelingConfig)
	if err != nil {
		if errors.Is(err, ErrSettingNotFound) {
			return cfg, nil
		}
		return cfg, err
	}
	if strings.TrimSpace(raw) == "" {
		return cfg, nil
	}
	parsed := defaultAIGCLabelingConfig()
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return cfg, nil
	}
	normalizeAIGCLabelingConfig(&parsed)
	return parsed, nil
}

// GetConfig 读取配置。键缺失 / 非法 / 读库失败时一律回退默认（全空 + 关闭）。
func (s *AIGCLabelingService) GetConfig(ctx context.Context) AIGCLabelingConfig {
	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return defaultAIGCLabelingConfig()
	}
	return cfg
}

func (s *AIGCLabelingService) storeConfigCache(cfg AIGCLabelingConfig, ttl time.Duration) {
	s.cache.Store(&cachedAIGCLabelingConfig{
		cfg:       cfg,
		expiresAt: time.Now().Add(ttl).UnixNano(),
	})
}

// GetConfigCached 热路径读取（60s 进程内缓存 + singleflight + 读库失败回落上次已知值）。
//
// 网关**每个请求**都会调用，绝不能每次打库（与 SettingService 的面板限流缓存同口径）。
func (s *AIGCLabelingService) GetConfigCached(ctx context.Context) AIGCLabelingConfig {
	if s == nil {
		return defaultAIGCLabelingConfig()
	}
	if cached, ok := s.cache.Load().(*cachedAIGCLabelingConfig); ok && cached != nil {
		if time.Now().UnixNano() < cached.expiresAt {
			return cached.cfg
		}
	}

	result, _, _ := s.sf.Do("aigc_labeling_config", func() (any, error) {
		// 二次检查：避免排队的 goroutine 重复查库
		if cached, ok := s.cache.Load().(*cachedAIGCLabelingConfig); ok && cached != nil {
			if time.Now().UnixNano() < cached.expiresAt {
				return cached.cfg, nil
			}
		}
		cfg, err := s.loadConfig(ctx)
		if err != nil {
			logger.LegacyPrintf("service.aigc_labeling",
				"[AIGCLabeling] 读取配置失败，沿用上次已知值: %v", err)
			// 保留最近一次已知值，短 TTL 快速重试
			fallback := defaultAIGCLabelingConfig()
			if prior, ok := s.cache.Load().(*cachedAIGCLabelingConfig); ok && prior != nil {
				fallback = prior.cfg
			}
			s.storeConfigCache(fallback, aigcLabelingCacheErrorTTL)
			return fallback, nil
		}
		s.storeConfigCache(cfg, aigcLabelingCacheTTL)
		return cfg, nil
	})
	if cfg, ok := result.(AIGCLabelingConfig); ok {
		return cfg
	}
	return defaultAIGCLabelingConfig()
}

// DeliveryLabel 返回交付通道应携带的标识。
//
// **未启用或未配置时返回 ok=false** —— 中间件据此一个响应头都不发，保证默认零行为变化。
func (s *AIGCLabelingService) DeliveryLabel(ctx context.Context) (AIGCDeliveryLabel, bool) {
	cfg := s.GetConfigCached(ctx)
	if !cfg.Enabled || !aigcLabelingConfigured(cfg) {
		return AIGCDeliveryLabel{}, false
	}
	return AIGCDeliveryLabel{
		ProviderCode: cfg.ProviderCode,
		ProviderName: cfg.ProviderName,
	}, true
}

// GetConfigView 管理端读取配置。
func (s *AIGCLabelingService) GetConfigView(ctx context.Context) AIGCLabelingConfigView {
	cfg := s.GetConfig(ctx)
	configured := aigcLabelingConfigured(cfg)
	return AIGCLabelingConfigView{
		Enabled:      cfg.Enabled,
		ProviderCode: cfg.ProviderCode,
		ProviderName: cfg.ProviderName,
		Configured:   configured,
		Active:       cfg.Enabled && configured,
		FieldMaxLen:  aigcLabelingFieldMaxLen,
	}
}

// LabelInfo 返回对外公开的标识信息（免认证端点使用）。
func (s *AIGCLabelingService) LabelInfo(ctx context.Context) AIGCLabelingInfo {
	cfg := s.GetConfig(ctx)
	return AIGCLabelingInfo{
		ProviderCode: cfg.ProviderCode,
		ProviderName: cfg.ProviderName,
		Configured:   aigcLabelingConfigured(cfg),
	}
}

// UpdateConfig 管理端写入配置。
//
// 允许两个字段同时为空（即「清空 / 尚未下发」）—— 备案号未下来时这是正常状态。
func (s *AIGCLabelingService) UpdateConfig(ctx context.Context, in AIGCLabelingConfig) (AIGCLabelingConfigView, error) {
	if s == nil || s.settings == nil {
		return AIGCLabelingConfigView{}, errors.New("aigc labeling service not initialized")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	next := in
	normalizeAIGCLabelingConfig(&next)

	if err := validateAIGCLabelingField("服务提供者编码", next.ProviderCode); err != nil {
		return AIGCLabelingConfigView{}, err
	}
	if err := validateAIGCLabelingField("服务提供者名称", next.ProviderName); err != nil {
		return AIGCLabelingConfigView{}, err
	}

	encoded, err := json.Marshal(next)
	if err != nil {
		return AIGCLabelingConfigView{}, fmt.Errorf("marshal aigc labeling config: %w", err)
	}
	if err := s.settings.Set(ctx, SettingKeyAIGCLabelingConfig, string(encoded)); err != nil {
		return AIGCLabelingConfigView{}, fmt.Errorf("persist aigc labeling config: %w", err)
	}
	// 立即刷新热路径缓存：管理端改完即生效，不必等 TTL 过期
	s.storeConfigCache(next, aigcLabelingCacheTTL)

	// 服务提供者信息本就是公开可公示内容，记录配置变更不构成敏感信息泄露。
	logger.LegacyPrintf("service.aigc_labeling",
		"[AIGCLabeling] config updated enabled=%t provider_configured=%t",
		next.Enabled, next.ProviderCode != "")
	return s.GetConfigView(ctx), nil
}

// aigcLabelingConfigured 编码与名称至少有一个非空即视为已配置。
func aigcLabelingConfigured(cfg AIGCLabelingConfig) bool {
	return cfg.ProviderCode != "" || cfg.ProviderName != ""
}
