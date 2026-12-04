package service

import (
	"context"
	"log/slog"
	"strings"
	"time"

	gocache "github.com/patrickmn/go-cache"
	"golang.org/x/sync/singleflight"
)

// PricingSource 定价来源标识
const (
	PricingSourceGroup    = "group"
	PricingSourceChannel  = "channel"
	PricingSourceLiteLLM  = "litellm"
	PricingSourceFallback = "fallback"
)

// ResolvedPricing 统一定价解析结果
type ResolvedPricing struct {
	// Mode 计费模式
	Mode BillingMode

	// Token 模式：基础定价（来自 LiteLLM 或 fallback）
	BasePricing *ModelPricing

	// Token 模式：区间定价列表（如有，覆盖 BasePricing 中的对应字段）
	Intervals []PricingInterval

	// 按次/图片模式：分层定价
	RequestTiers []PricingInterval

	// 按次/图片模式：默认价格（未命中层级时使用）
	DefaultPerRequestPrice float64

	// 来源标识
	Source string // "channel", "litellm", "fallback"

	// 是否支持缓存细分
	SupportsCacheBreakdown bool

	// 渠道定价原始配置（用于区间模式下获取 ImageOutputPrice）
	channelPricing *ChannelModelPricing

	// SaleMultiplier 条目级销售倍率（nil = 未配置）。售价 = 标准价 × 生效销售倍率，
	// 生效倍率 = 本字段 ?? 调用方传入的分组 rate_multiplier（见 BillingService.
	// CalculateCostUnified 与 gateway 的倍率解析处）。仅当定价来自分组/渠道条目时才有值，
	// 内置价（LiteLLM/Fallback）恒为 nil。
	SaleMultiplier *float64

	// AgentSaleMultiplier 条目级**代理商**销售倍率（nil = 未配置，按 1 计）。
	// 代理商分组对客售价的专用杠杆：用户实付 = 代理商成本价 × 本倍率，
	// 与平台侧 SaleMultiplier 链互不影响（2026-10-10 拆分）。仅当定价来自
	// 归属代理商的分组条目时才有值。
	AgentSaleMultiplier *float64

	// CostMultiplier 条目级成本倍率（nil = 未配置，按 1 计）。上面 BasePricing /
	// Intervals / RequestTiers 里的单价是**标准价**，成本价 = 标准价 × 本倍率；
	// 计费侧由 CalculateCostUnified 换算后落到 total_cost（日志「原始」= 成本）。
	// 同样只在条目命中时有值，内置价恒为 nil。
	CostMultiplier *float64

	// AgentCostFactor 代理商倍率（> 0 才生效）。命中「归属某代理商的分组」时由
	// Resolve 从 users.agent_cost_multiplier 带出，语义是：
	//
	//	代理商成本价 = 标准价 × 条目成本倍率 × 代理商倍率
	//	用户实付     = 代理商成本价 × 销售倍率
	//
	// 🔴 与 CostMultiplier 的关键差别：条目成本倍率在实付口径上会被约掉（用户实付
	// 不受成本倍率影响），而代理商倍率**必须影响实付** —— 它是代理商进货价的一部分，
	// 用户按代理商成本价加成付费。因此计费侧据此跳过「售价 ÷ 成本」的换算
	// （见 CalculateCostUnified）。平台直营分组恒为 0，计价链路逐分不变。
	AgentCostFactor float64

	longContextPricingEnabled bool

	// pricingUnavailable 标记「定价条目命中，但一个可用单价都没有」。
	//
	// 触发条件：运营者在分组/渠道定价里写了模型名（或只留了一行空档位），却没填任何
	// 价格，且该模型也不在内置价卡（LiteLLM / fallback）里。此时 BasePricing 是
	// applyTokenOverrides 补出的空结构、DefaultPerRequestPrice 保持零值，所有单价恒为 0。
	//
	// 不拦的话，账单会静默按 0 出账 —— 与运营者「有意配成免费（显式填 0）」在账单上
	// 完全无法区分，事后也无法从日志发现是哪次配置疏漏。计费入口据此 fail-closed 返回
	// ErrModelPricingUnavailable，让上游按既有语义走「零成本 + 告警日志」
	// （见 openai_gateway_usage.go 的 pricing_missing_record_zero_cost），
	// 而不是无声无息地记 0。
	//
	// 注意：显式填 0 不算「无价可用」（价格字段非 nil 即视为运营者已表态），
	// 内置价卡命中的模型也不会被标记。
	pricingUnavailable bool
}

// hasConfiguredTokenPricing 判断定价条目是否提供了任何 token 口径的单价。
//
// 只认「运营者填过值的字段非 nil」：显式填 0 算已配置（免费是有意为之），只有 nil
// 才算未配置。倍率字段（InputMultiplier 等）不计入 —— 它们乘在基础价上，基础价缺失时
// 乘出来仍是 0，不构成「有价可用」。
func hasConfiguredTokenPricing(chPricing *ChannelModelPricing) bool {
	if chPricing == nil {
		return false
	}
	if chPricing.InputPrice != nil || chPricing.OutputPrice != nil ||
		chPricing.CacheWritePrice != nil || chPricing.CacheWrite1hPrice != nil ||
		chPricing.CacheReadPrice != nil ||
		chPricing.ImageInputPrice != nil || chPricing.ImageOutputPrice != nil {
		return true
	}
	for i := range chPricing.Intervals {
		iv := &chPricing.Intervals[i]
		if iv.InputPrice != nil || iv.OutputPrice != nil ||
			iv.CacheWritePrice != nil || iv.CacheWrite1hPrice != nil ||
			iv.CacheReadPrice != nil {
			return true
		}
	}
	return false
}

// hasConfiguredRequestPricing 判断定价条目是否提供了任何按次/图片/视频口径的单价。
//
// 按次/图片/视频没有「基础价」可回落（DefaultPerRequestPrice 零值即 0），所以条目里
// 一个按次价都没配就是恒 0。与 hasConfiguredTokenPricing 一样，nil 才算未配置；
// ImageOutputPrice 计入「有价」，避免把「图片输出价 + 按次」这类混配条目误判为无价。
func hasConfiguredRequestPricing(chPricing *ChannelModelPricing) bool {
	if chPricing == nil {
		return false
	}
	if chPricing.PerRequestPrice != nil || chPricing.ImageOutputPrice != nil {
		return true
	}
	for i := range chPricing.Intervals {
		if chPricing.Intervals[i].PerRequestPrice != nil {
			return true
		}
	}
	return false
}

// ModelPricingResolver 统一模型定价解析器。
// 解析链：Group → Channel → LiteLLM → Fallback。
//
// 无分组 Key（input.Group == nil 且 input.GroupID == nil）额外尝试一条「合并活跃分组
// 手工定价」的伪分组（见 pricing_group_merge.go），使运营者手工配置的单价同样生效，
// 与模型广场展示的实收价保持同源；未命中任何手工条目时仍回落到内置价。
type ModelPricingResolver struct {
	channelService *ChannelService
	billingService *BillingService

	// groupLister 提供活跃分组，用于合成无分组 Key 的定价分组。
	// 为 nil 时无分组 Key 直接走内置价（与历史行为一致）。
	groupLister pricingGroupLister
	// mergedGroups 缓存合成后的伪分组，避免每个请求都全表扫描分组。
	mergedGroups    *gocache.Cache
	mergedGroupsSF  singleflight.Group
	mergedGroupsTTL time.Duration

	// agentMultLister 提供「分组 id → 代理商倍率」映射（迁移 246）。为 nil 时
	// 名单外一律按 1 计（平台侧的计价链路逐分不变）。
	agentMultLister agentCostMultiplierLister
	agentMults      *gocache.Cache
	agentMultsSF    singleflight.Group
	agentMultsTTL   time.Duration
}

// agentCostMultiplierLister 只声明取代理商倍率需要的方法，便于测试注入最小替身。
// 实现方是 repository.AgentRepository（原生 SQL，不动 ent schema）。
type agentCostMultiplierLister interface {
	ListAgentGroupCostMultipliers(ctx context.Context) (map[int64]float64, error)
}

// agentCostMultiplierCacheTTL 代理商倍率的缓存时长。
// 取值权衡与合成分组一致：过短则每请求打 DB，过长则管理员改倍率后账单更新滞后。
const agentCostMultiplierCacheTTL = 30 * time.Second

// agentCostMultiplierCacheKey 映射每次全量读取，故用固定键。
const agentCostMultiplierCacheKey = "agent-group-cost-multipliers"

// WithAgentCostMultiplierLister 注入代理商倍率来源；传 nil 等同于「无代理商分组」。
func (r *ModelPricingResolver) WithAgentCostMultiplierLister(lister agentCostMultiplierLister) *ModelPricingResolver {
	if r == nil {
		return r
	}
	if r.agentMults == nil {
		r.agentMults = gocache.New(agentCostMultiplierCacheTTL, time.Minute)
		r.agentMultsTTL = agentCostMultiplierCacheTTL
	}
	r.agentMultLister = lister
	return r
}

// AgentCostFactor 返回该分组的代理商倍率（非代理商分组 / 未配置一律返回 0）。
//
// 除计费解析外，模型广场也用它把代理商成本价折算进展示价（与计费同源，
// 避免"广场显示一个价、实际扣另一个价"）。
func (r *ModelPricingResolver) AgentCostFactor(ctx context.Context, groupID int64) float64 {
	if r == nil || r.agentMultLister == nil || groupID == 0 {
		return 0
	}
	if r.agentMults != nil {
		if cached, found := r.agentMults.Get(agentCostMultiplierCacheKey); found {
			if m, ok := cached.(map[int64]float64); ok {
				return m[groupID]
			}
		}
	}

	v, _, _ := r.agentMultsSF.Do(agentCostMultiplierCacheKey, func() (any, error) {
		m, err := r.agentMultLister.ListAgentGroupCostMultipliers(ctx)
		if err != nil {
			// 不写缓存：一次瞬时故障不应把"无倍率"这个结论固定住。失败时本次按 1 计
			// （宁可少收一次，也不要因为读不到倍率让请求无法计价）。
			slog.Warn("agent cost multiplier: list failed; treating as unconfigured",
				"error", err)
			return map[int64]float64(nil), nil
		}
		if r.agentMults != nil && r.agentMultsTTL > 0 {
			r.agentMults.Set(agentCostMultiplierCacheKey, m, r.agentMultsTTL)
		}
		return m, nil
	})
	m, _ := v.(map[int64]float64)
	return m[groupID]
}

// pricingGroupLister 只声明定价解析需要的方法，便于测试注入最小替身。
type pricingGroupLister interface {
	ListActive(ctx context.Context) ([]Group, error)
}

// mergedPricingGroupCacheTTL 合成定价分组的缓存时长。
// 取值权衡：过短则每个请求都打 DB，过长则运营者改价后无分组 Key 的账单更新滞后。
const mergedPricingGroupCacheTTL = 30 * time.Second

// mergedPricingGroupCacheKey 合成结果按部署唯一决定，故用固定键。
const mergedPricingGroupCacheKey = "merged-active-groups-pricing"

// NewModelPricingResolver 创建定价解析器实例。
// 注意：此处不注入活跃分组来源，无分组 Key 会走内置价。生产装配请用
// ProvideModelPricingResolver，它会在基础解析器之上接入手工定价口径。
func NewModelPricingResolver(channelService *ChannelService, billingService *BillingService) *ModelPricingResolver {
	return &ModelPricingResolver{
		channelService:  channelService,
		billingService:  billingService,
		mergedGroups:    gocache.New(mergedPricingGroupCacheTTL, time.Minute),
		mergedGroupsTTL: mergedPricingGroupCacheTTL,
	}
}

// ProvideModelPricingResolver 是 Wire 装配入口：在基础解析器之上注入活跃分组来源，
// 让无分组 Key 也能命中运营者手工配置的分组单价（与模型广场展示的实收价同源）。
func ProvideModelPricingResolver(
	channelService *ChannelService,
	billingService *BillingService,
	groups GroupRepository,
) *ModelPricingResolver {
	return NewModelPricingResolver(channelService, billingService).WithPricingGroupLister(groups)
}

// WithPricingGroupLister 注入活跃分组来源；传 nil 等同于不启用合成定价分组。
func (r *ModelPricingResolver) WithPricingGroupLister(lister pricingGroupLister) *ModelPricingResolver {
	if r == nil {
		return r
	}
	if r.mergedGroups == nil {
		r.mergedGroups = gocache.New(mergedPricingGroupCacheTTL, time.Minute)
		r.mergedGroupsTTL = mergedPricingGroupCacheTTL
	}
	r.groupLister = lister
	return r
}

// mergedActiveGroupPricing 返回由全部活跃分组手工定价合成的伪分组。
//
// 失败与空结果都返回 nil，调用方据此回落到内置价 —— 计费可用性优先，
// 不能因为一次分组查询失败就让请求无法计价。
//
// 空结果会缓存（避免无手工配置的部署每个请求都打 DB），但查询报错不缓存，
// 以免一次瞬时故障把「无手工定价」这个结论固定住。
func (r *ModelPricingResolver) mergedActiveGroupPricing(ctx context.Context) *Group {
	if r == nil || r.groupLister == nil {
		return nil
	}
	if r.mergedGroups != nil {
		if cached, found := r.mergedGroups.Get(mergedPricingGroupCacheKey); found {
			group, _ := cached.(*Group)
			return group
		}
	}

	v, _, _ := r.mergedGroupsSF.Do(mergedPricingGroupCacheKey, func() (any, error) {
		groups, err := r.groupLister.ListActive(ctx)
		if err != nil {
			// 不写缓存：一次瞬时故障不应把「无手工定价」这个结论固定住。
			slog.Warn("merged pricing group: list active groups failed; falling back to builtin pricing",
				"error", err)
			return (*Group)(nil), nil
		}
		refs := make([]*Group, 0, len(groups))
		for i := range groups {
			refs = append(refs, &groups[i])
		}
		// 2026-10-10 0.2.99 回滚：合并伪分组 = **无分组 Key 的公共视角 = 平台链**
		//（0.2.98 曾烘代理链，导致管理员/普通用户的广场价也变成代理价）。
		// 代理链只在广场 handler 按观看者身份分叉（见 model_plaza_handler.go）。
		merged := BuildMergedPricingGroup(refs)
		if r.mergedGroups != nil && r.mergedGroupsTTL > 0 {
			// 空结果同样缓存（nil 也能命中），避免无手工定价的部署每请求都打 DB。
			r.mergedGroups.Set(mergedPricingGroupCacheKey, merged, r.mergedGroupsTTL)
		}
		return merged, nil
	})
	merged, _ := v.(*Group)
	return merged
}

// PricingInput 定价解析输入
type PricingInput struct {
	Model   string
	GroupID *int64 // nil 表示不检查渠道
	Group   *Group
}

// pricingInputForAPIKey 构造按 Key 定价的解析入参。
//
// 有分组 Key：带上分组对象与分组 ID，解析链为 分组手工价 → 渠道价 → 内置价。
// 无分组 Key：两者都留空，解析器改用「合并全部活跃分组手工定价」的伪分组兜底
// （见 pricing_group_merge.go），使运营者手工配置的单价同样生效，与模型广场
// 展示的实收价同源；未命中任何手工条目时仍回落到内置价。
//
// 计费链路上的定价解析一律走这里，避免各调用点各自判断 apiKey.Group 是否为空：
// 漏判一处，无分组 Key 就会静默丢掉手工价（历史缺陷正是如此）。
func pricingInputForAPIKey(apiKey *APIKey, model string) PricingInput {
	input := PricingInput{Model: model}
	if apiKey != nil && apiKey.Group != nil {
		gid := apiKey.Group.ID
		input.GroupID = &gid
		input.Group = apiKey.Group
	}
	return input
}

// pricingGroupFields 拆出计费输入里的 (GroupID, Group)。
//
// 无分组 Key 时返回两个空值，由定价解析器用合成的活跃分组手工价兜底 ——
// 调用方因此不必再自行判断 apiKey.Group 是否为空，也不会在无分组时误解引用。
func pricingGroupFields(apiKey *APIKey) (*int64, *Group) {
	if apiKey == nil || apiKey.Group == nil {
		return nil, nil
	}
	gid := apiKey.Group.ID
	return &gid, apiKey.Group
}

// Resolve 解析模型定价。
// 1. 获取基础定价（LiteLLM → Fallback）
// 2. 如果指定了 GroupID，查找渠道定价并覆盖
//
// 无分组 Key（Group 与 GroupID 均为空）会用「合并全部活跃分组手工定价」的伪分组先匹配
// 一次，让运营者手工配置的单价生效（与模型广场展示的实收价同源）；未命中时照旧走内置价。
func (r *ModelPricingResolver) Resolve(ctx context.Context, input PricingInput) *ResolvedPricing {
	// 代理商倍率：命中「归属某代理商的分组」时带出（见 ResolvedPricing.AgentCostFactor）。
	// 平台直营分组恒为 0，故平台侧计价链路逐分不变。
	//
	// 取分组 ID 的两个来源都要看：计费链走 GroupID（见 pricingInputForAPIKey），
	// 而广场等调用点只带 Group 对象。漏判后者的后果是「某些路径静默按平台口径计价」，
	// 所以这里统一回落，避免各调用点各自决定。
	agentFactor := 0.0
	switch {
	case input.GroupID != nil:
		agentFactor = r.AgentCostFactor(ctx, *input.GroupID)
	case input.Group != nil:
		agentFactor = r.AgentCostFactor(ctx, input.Group.ID)
	}

	pricingGroup := input.Group
	if pricingGroup == nil {
		pricingGroup = r.mergedActiveGroupPricing(ctx)
	}
	longContextPricingEnabled := pricingGroup == nil || pricingGroup.LongContextPricingEnabled
	if groupPricing := matchGroupModelPricing(pricingGroup, input.Model); groupPricing != nil {
		// Group token cards only override the first-tier / flat rates.
		// Long-context ladders come from official presets, gated by the checkbox.
		// Video tier rows (480p / 1080p+video …) are the exception: they are the
		// operator-authored entry point for「同一模型按输出分辨率 × 输入是否含视频
		// 收不同 token 单价」, so they must survive the strip. Token-range rows are
		// still dropped — 分组不承载上下文阶梯。
		if groupPricing.BillingMode == "" || groupPricing.BillingMode == BillingModeToken {
			stripped := groupPricing.Clone()
			stripped.Intervals = GroupVideoTierIntervals(groupPricing.Intervals)
			groupPricing = &stripped
		}
		resolved := r.resolveConfiguredPricing(groupPricing, input.Model, PricingSourceGroup)
		resolved.longContextPricingEnabled = longContextPricingEnabled
		resolved.AgentCostFactor = agentFactor
		return resolved
	}

	var chPricing *ChannelModelPricing
	if input.GroupID != nil && r.channelService != nil {
		chPricing = r.lookupChannelPricingNormalized(ctx, *input.GroupID, input.Model)
		if chPricing != nil {
			mode := chPricing.BillingMode
			if mode == "" {
				mode = BillingModeToken
			}
			if mode == BillingModePerRequest || mode == BillingModeImage || mode == BillingModeVideo {
				resolved := &ResolvedPricing{
					Mode:           mode,
					Source:         PricingSourceChannel,
					channelPricing: chPricing,
				}
				resolved.longContextPricingEnabled = longContextPricingEnabled
				r.applyRequestTierOverrides(chPricing, resolved)
				resolved.AgentCostFactor = agentFactor
				return resolved
			}
		}
	}

	// 1. 获取基础定价
	basePricing, source := r.resolveBasePricing(input.Model)

	resolved := &ResolvedPricing{
		Mode:                   BillingModeToken,
		BasePricing:            basePricing,
		Source:                 source,
		SupportsCacheBreakdown: basePricing != nil && basePricing.SupportsCacheBreakdown,
	}
	resolved.longContextPricingEnabled = longContextPricingEnabled

	// 2. 如果有 GroupID，尝试渠道覆盖
	if chPricing != nil {
		resolved.Source = PricingSourceChannel
		resolved.channelPricing = chPricing
		r.applyTokenOverrides(chPricing, resolved)
	} else if input.GroupID != nil && r.channelService != nil {
		r.applyChannelOverrides(ctx, *input.GroupID, input.Model, resolved)
	}

	resolved.AgentCostFactor = agentFactor
	return resolved
}

func (r *ModelPricingResolver) resolveConfiguredPricing(config *ChannelModelPricing, model, source string) *ResolvedPricing {
	mode := config.BillingMode
	if mode == "" {
		mode = BillingModeToken
	}
	resolved := &ResolvedPricing{Mode: mode, Source: source, channelPricing: config}
	if mode == BillingModePerRequest || mode == BillingModeImage || mode == BillingModeVideo {
		r.applyRequestTierOverrides(config, resolved)
		return resolved
	}
	resolved.BasePricing, _ = r.resolveBasePricing(model)
	resolved.SupportsCacheBreakdown = resolved.BasePricing != nil && resolved.BasePricing.SupportsCacheBreakdown
	r.applyTokenOverrides(config, resolved)
	return resolved
}

func matchGroupModelPricing(group *Group, model string) *ChannelModelPricing {
	if group == nil {
		return nil
	}
	model = normalizeChannelPricingModelName(model)
	var wildcard *ChannelModelPricing
	for i := range group.ModelPricing {
		entry := &group.ModelPricing[i]
		for _, pattern := range entry.Models {
			normalized := normalizeChannelPricingModelName(pattern)
			if normalized == model {
				cp := entry.Clone()
				return &cp
			}
			if strings.HasSuffix(normalized, "*") && strings.HasPrefix(model, strings.TrimSuffix(normalized, "*")) && wildcard == nil {
				cp := entry.Clone()
				wildcard = &cp
			}
		}
	}
	return wildcard
}

// resolveBasePricing 从 LiteLLM 或 Fallback 获取基础定价
func (r *ModelPricingResolver) resolveBasePricing(model string) (*ModelPricing, string) {
	pricing, err := r.billingService.GetModelPricing(model)
	if err != nil {
		slog.Debug("failed to get model pricing from LiteLLM, using fallback",
			"model", model, "error", err)
		return nil, PricingSourceFallback
	}
	return pricing, PricingSourceLiteLLM
}

// lookupChannelPricingNormalized 查找渠道定价：先用字面模型名做精确/通配匹配，
// 未命中时用与官方兜底价一致的归一化模型名再查一次。
//
// 官方兜底价对 OpenAI/Codex 族会把 gpt-5.6-luna-high 这类变体名归一化到基名
// （billing_service.go 的 normalizeKnownOpenAICodexModel 分支），而渠道定价此前
// 只认字面名。两者不对称导致：管理员只配基名、请求模型带 effort 后缀时，渠道定价
// 未命中而官方兜底命中，计费候选循环首个成功即返回，渠道定价永远轮不到（issue #5256）。
//
// 字面名优先，保证管理员对具体变体的显式配价不被基名覆盖；非 OpenAI 模型
// normalizeKnownOpenAICodexModel 返回空串，此处天然 no-op。
func (r *ModelPricingResolver) lookupChannelPricingNormalized(ctx context.Context, groupID int64, model string) *ChannelModelPricing {
	if r.channelService == nil {
		return nil
	}
	if pricing := r.channelService.GetChannelModelPricing(ctx, groupID, model); pricing != nil {
		return pricing
	}
	normalized := normalizeKnownOpenAICodexModel(model)
	if normalized == "" || strings.EqualFold(normalized, strings.TrimSpace(model)) {
		return nil
	}
	return r.channelService.GetChannelModelPricing(ctx, groupID, normalized)
}

// applyChannelOverrides 应用渠道定价覆盖
func (r *ModelPricingResolver) applyChannelOverrides(ctx context.Context, groupID int64, model string, resolved *ResolvedPricing) {
	chPricing := r.lookupChannelPricingNormalized(ctx, groupID, model)
	if chPricing == nil {
		return
	}

	resolved.Source = PricingSourceChannel
	resolved.channelPricing = chPricing
	resolved.Mode = chPricing.BillingMode
	if resolved.Mode == "" {
		resolved.Mode = BillingModeToken
	}

	switch resolved.Mode {
	case BillingModeToken:
		r.applyTokenOverrides(chPricing, resolved)
	case BillingModePerRequest, BillingModeImage, BillingModeVideo:
		r.applyRequestTierOverrides(chPricing, resolved)
	}
}

// applyTokenOverrides 应用 token 模式的渠道覆盖
func (r *ModelPricingResolver) applyTokenOverrides(chPricing *ChannelModelPricing, resolved *ResolvedPricing) {
	// 条目级销售倍率：与 token 单价同源，随条目一起带出（nil 表示未配置，回落分组倍率）。
	resolved.SaleMultiplier = chPricing.SaleMultiplier
	// 条目级代理商销售倍率：与 token 单价同源，随条目一起带出（nil = 未配置按 1 计）。
	resolved.AgentSaleMultiplier = chPricing.AgentSaleMultiplier
	// 条目级成本倍率：单价字段是标准价，计费侧据此推出成本价（nil 表示按 1 计）。
	resolved.CostMultiplier = chPricing.CostMultiplier
	if resolved.BasePricing == nil {
		// 模型不在内置价卡。补一个空结构承接条目覆盖，同时如实记录「条目里也一个价
		// 都没配」——两者同时成立时所有单价恒为 0，必须让计费入口报错而非静默记 0。
		resolved.BasePricing = &ModelPricing{}
		if !hasConfiguredTokenPricing(chPricing) {
			resolved.pricingUnavailable = true
		}
	} else {
		// 防止修改 fallbackPrices 中的共享指针
		cloned := *resolved.BasePricing
		resolved.BasePricing = &cloned
	}

	applyChannelTokenPriceOverrides(resolved.BasePricing, chPricing)
	if chPricing.CacheWrite1hPrice != nil {
		resolved.SupportsCacheBreakdown = true
		resolved.BasePricing.SupportsCacheBreakdown = true
	}
	for i := range chPricing.Intervals {
		if chPricing.Intervals[i].CacheWrite1hPrice != nil {
			resolved.SupportsCacheBreakdown = true
			resolved.BasePricing.SupportsCacheBreakdown = true
			break
		}
	}
	resolved.BasePricing.FastMultiplier = chPricing.FastMultiplier
	resolved.BasePricing.FlexMultiplier = chPricing.FlexMultiplier
	if chPricing.MaxReasoningEffortMultiplier != nil {
		resolved.BasePricing.MaxReasoningEffortMultiplier = chPricing.MaxReasoningEffortMultiplier
	}
	// 渠道定价覆盖一切：显式配置则用配置值，未配置则归零（不回退到 LiteLLM）
	if chPricing.ImageOutputPrice != nil {
		resolved.BasePricing.ImageOutputPricePerToken = *chPricing.ImageOutputPrice
	} else {
		resolved.BasePricing.ImageOutputPricePerToken = 0
	}
	resolved.BasePricing.ImageOutputPriceExplicit = true
	applyChannelImageInputPrice(chPricing, resolved.BasePricing)

	// 区间未命中时回退到上面已经应用渠道覆盖的基础价。
	resolved.Intervals = filterValidIntervals(chPricing.Intervals)
}

// applyChannelImageInputPrice 应用渠道图片输入价：显式配置则用配置值；
// 未配置时归零，使 computeTokenBreakdown 回退到文本输入价（向后兼容，
// 避免 commit 引入的 LiteLLM 图片输入价泄漏进渠道自定义定价）。
// 与 image_output 不同，此处不设 Explicit 标志——图片输入未配置应回退文本价，
// 而非硬置 0。
func applyChannelImageInputPrice(chPricing *ChannelModelPricing, pricing *ModelPricing) {
	if chPricing != nil && chPricing.ImageInputPrice != nil {
		pricing.ImageInputPricePerToken = *chPricing.ImageInputPrice
	} else {
		pricing.ImageInputPricePerToken = 0
	}
}

// applyRequestTierOverrides 应用按次/图片模式的渠道覆盖
func (r *ModelPricingResolver) applyRequestTierOverrides(chPricing *ChannelModelPricing, resolved *ResolvedPricing) {
	// 条目级销售倍率：按次/图片/视频条目同样带出（「一个模型一个倍率」不分计量口径）。
	resolved.SaleMultiplier = chPricing.SaleMultiplier
	// 条目级代理商销售倍率：按次/图片/视频条目同样带出。
	resolved.AgentSaleMultiplier = chPricing.AgentSaleMultiplier
	// 条目级成本倍率同理：按次/图片价也是标准价，成本价 = 标准价 × 本倍率。
	resolved.CostMultiplier = chPricing.CostMultiplier
	resolved.RequestTiers = filterValidIntervals(chPricing.Intervals)
	if chPricing.PerRequestPrice != nil {
		resolved.DefaultPerRequestPrice = *chPricing.PerRequestPrice
	}
	// 按次/图片/视频口径没有基础价可回落：条目一个价都没配就是恒 0，同样要让计费
	// 入口报错而不是静默记 0。
	if !hasConfiguredRequestPricing(chPricing) {
		resolved.pricingUnavailable = true
	}
}

// resolvedSaleMultiplier 返回定价条目上生效的**平台**销售倍率（≤ 0 视为未配置，返回 nil）。
//
// 约定「未配置」包含 ≤ 0：倍率 0 在条目上等同缺省，避免与「未配」在账单上无法区分
// （真要免费，把成本价配成 0 即可）。返回值可直接解引用。
func resolvedSaleMultiplier(resolved *ResolvedPricing) *float64 {
	if resolved == nil || resolved.SaleMultiplier == nil || *resolved.SaleMultiplier <= 0 {
		return nil
	}
	sm := *resolved.SaleMultiplier
	return &sm
}

// resolvedAgentSaleMultiplier 返回定价条目上生效的**代理商**销售倍率（≤ 0 视为未配置，返回 nil）。
//
// 2026-10-10 拆分：与平台销售倍率（resolvedSaleMultiplier）各走各的链 —— 代理商
// 在「定价管理」页填的是本字段，管理员在「定价管理」里配的是 SaleMultiplier，
// 互不覆盖。判据与 resolvedSaleMultiplier 一致。返回值可直接解引用。
func resolvedAgentSaleMultiplier(resolved *ResolvedPricing) *float64 {
	if resolved == nil || resolved.AgentSaleMultiplier == nil || *resolved.AgentSaleMultiplier <= 0 {
		return nil
	}
	asm := *resolved.AgentSaleMultiplier
	return &asm
}

// resolvedEntryCostMultiplier 条目级成本倍率（管理端定价卡里的「成本倍率」；未配置 / ≤ 0 按 1 计）。
//
// 返回 float64 而非指针：调用方总是要做乘算，「未配置」的自然取值就是 1（不折算）。
// 与 resolvedSaleMultiplier 的 ≤ 0 判据保持一致 —— 真要免费请在标准价上填 0。
func resolvedEntryCostMultiplier(resolved *ResolvedPricing) float64 {
	if resolved == nil || resolved.CostMultiplier == nil || *resolved.CostMultiplier <= 0 {
		return 1
	}
	return *resolved.CostMultiplier
}

// resolvedCostMultiplier 生效成本倍率 = 条目成本倍率 × 代理商倍率。
//
// total_cost（日志「原始」）= 标准价费用 × 本值 —— 对代理商分组即「代理商成本价」：
//
//	代理商成本价 = 标准价 × 条目成本倍率 × 代理商倍率 = 管理端成本价 × 代理商倍率
//
// 平台直营分组 AgentCostFactor 恒为 0 ⇒ 本函数与历史实现逐分等价。
func resolvedCostMultiplier(resolved *ResolvedPricing) float64 {
	entry := resolvedEntryCostMultiplier(resolved)
	if resolved == nil || resolved.AgentCostFactor <= 0 {
		return entry
	}
	return entry * resolved.AgentCostFactor
}

// entrySaleMultiplier 返回「按 Key + 模型」查到的定价条目上的销售倍率（未配置返回 nil）。
//
// 与计费解析共用同一条定价链（分组手工价 → 渠道价 → 内置价），取值口径与
// CalculateCostUnified 内部一致：条目没配就返回 nil，调用方保留原有的
// 分组/图片/视频倍率。gateway 在解析出最终计费模型后调用一次，使
// usage_logs.rate_multiplier 记录的就是本次实际生效的销售倍率
// （账单「用户计费 = 原始 × 倍率」因此可自校验）。
// entryEffectiveSaleMultiplier 返回「按 Key + 模型」解析出的**生效**对客销售倍率：
// 代理商分组（AgentCostFactor > 0）只取条目级代理商销售倍率（未配置返回 nil ⇒ 计费按
// 代理商成本价）；平台分组只看平台销售倍率。与 CalculateCostUnified 的取值口径一致，
// gateway 用它喂 usage_logs.rate_multiplier（账单「用户计费 = 原始 × 倍率」可自校验）。
func entryEffectiveSaleMultiplier(ctx context.Context, resolver *ModelPricingResolver, apiKey *APIKey, model string) *float64 {
	if resolver == nil || apiKey == nil || strings.TrimSpace(model) == "" {
		return nil
	}
	gid, group := pricingGroupFields(apiKey)
	resolved := resolver.Resolve(ctx, PricingInput{Model: model, GroupID: gid, Group: group})
	if resolved.AgentCostFactor > 0 {
		return resolvedAgentSaleMultiplier(resolved)
	}
	return resolvedSaleMultiplier(resolved)
}

// entrySaleMultiplier 历史入口：返回条目上的平台销售倍率。
//
// 拆分后仅剩行为差异：代理商分组且条目配了 agent_sale_multiplier 时，账单倍率由
// entryEffectiveSaleMultiplier 决定；调用方若仍在用本函数，取到的是平台销售倍率。
// 保留以兼容外部引用（pricing_group_merge 注释所指）。
func entrySaleMultiplier(ctx context.Context, resolver *ModelPricingResolver, apiKey *APIKey, model string) *float64 {
	if resolver == nil || apiKey == nil || strings.TrimSpace(model) == "" {
		return nil
	}
	gid, group := pricingGroupFields(apiKey)
	return resolvedSaleMultiplier(resolver.Resolve(ctx, PricingInput{Model: model, GroupID: gid, Group: group}))
}

// filterValidIntervals 过滤掉所有价格字段都为空的无效 interval。
// 前端可能创建了只有 min/max 但无价格的空 interval。
func filterValidIntervals(intervals []PricingInterval) []PricingInterval {
	var valid []PricingInterval
	for _, iv := range intervals {
		if iv.InputPrice != nil || iv.OutputPrice != nil ||
			iv.CacheWritePrice != nil || iv.CacheWrite1hPrice != nil || iv.CacheReadPrice != nil ||
			iv.PerRequestPrice != nil || iv.InputMultiplier != nil ||
			iv.OutputMultiplier != nil || iv.CacheWriteMultiplier != nil ||
			iv.CacheReadMultiplier != nil {
			valid = append(valid, iv)
		}
	}
	return valid
}

// GroupVideoTierIntervals 从分组 intervals 中挑出视频档位区间（分辨率 / 分辨率+video）。
//
// 分组「按 token 计费」卡片同时承载两类行：上下文阶梯（运营者在分组页不可见，只由
// 官方预设驱动）与视频档位（运营者显式填的 token 单价）。前者必须在分组命中时丢弃，
// 后者必须保留 —— 否则 GetIntervalPricingByTier 永远取不到档位价，分档定价无从配置。
// 与 TokenPricingIntervals 互为补集：本函数只留档位行，那个函数只留非档位行。
func GroupVideoTierIntervals(intervals []PricingInterval) []PricingInterval {
	var tiers []PricingInterval
	for _, iv := range intervals {
		if IsVideoBillingTierLabel(iv.TierLabel) {
			tiers = append(tiers, iv)
		}
	}
	return tiers
}

// TokenPricingIntervals 返回仅用于 token 区间定价的区间：剔除视频档位区间。
//
// 视频档位与 token 区间共用 groups.model_pricing[].intervals 一个数组，档位区间
// 通常由前端按 min_tokens=0 / max_tokens=null 生成。若不隔离，FindMatchingInterval
// 会把任意 token 数都命中第一个档位区间，让 token 区间定价取到档位价。
// 无档位区间时原样返回入参切片，避免每个请求都重建切片。
func TokenPricingIntervals(intervals []PricingInterval) []PricingInterval {
	for i := range intervals {
		if IsVideoBillingTierLabel(intervals[i].TierLabel) {
			filtered := make([]PricingInterval, 0, len(intervals))
			for j := range intervals {
				if !IsVideoBillingTierLabel(intervals[j].TierLabel) {
					filtered = append(filtered, intervals[j])
				}
			}
			return filtered
		}
	}
	return intervals
}

// GetIntervalPricing 根据 context token 数获取区间定价。
// 如果有区间列表，找到匹配区间并构造 ModelPricing；否则直接返回 BasePricing。
func (r *ModelPricingResolver) GetIntervalPricing(resolved *ResolvedPricing, totalContextTokens int) *ModelPricing {
	intervals := TokenPricingIntervals(resolved.Intervals)
	if len(intervals) == 0 {
		return resolved.BasePricing
	}

	iv := FindMatchingInterval(intervals, totalContextTokens)
	if iv == nil {
		return resolved.BasePricing
	}

	pricing := intervalToModelPricing(iv, resolved.BasePricing, resolved.channelPricing)
	// BasePricing 为 nil（仅配置区间）时拷贝不到该标志，从 resolved 回填，
	// 保证 computeCacheCreationCost 的 5m/1h 分档判断不被区间路径吞掉。
	pricing.SupportsCacheBreakdown = resolved.SupportsCacheBreakdown
	return pricing
}

// GetIntervalPricingByTier 按档位标签取 token 单价定价，未命中返回 nil。
//
// 与 GetRequestTierPrice 的分工：那个取 PerRequestPrice（按次 / 视频按秒口径），
// 本函数取 InputPrice / OutputPrice，用于「同一个模型按档位收不同 token 单价」——
// 即上游豆包 Seedance「输出分辨率 × 输入是否含视频」的分档口径。计费单位仍是
// token，因此 token 用量（已含时长与分辨率）无需二次估算，金额不会偏离上游口径。
//
// 命中要求标签精确相等（忽略大小写与首尾空白）且该档至少配了输入或输出单价；
// 只配了 PerRequestPrice 的按秒档位不会被这里命中，仍走按次/按秒路径。
func (r *ModelPricingResolver) GetIntervalPricingByTier(resolved *ResolvedPricing, tierLabel string) *ModelPricing {
	if resolved == nil {
		return nil
	}
	tierLabel = strings.TrimSpace(tierLabel)
	if tierLabel == "" {
		return nil
	}
	for i := range resolved.Intervals {
		iv := &resolved.Intervals[i]
		if !strings.EqualFold(strings.TrimSpace(iv.TierLabel), tierLabel) {
			continue
		}
		if iv.InputPrice == nil && iv.OutputPrice == nil {
			continue
		}
		pricing := intervalToModelPricing(iv, resolved.BasePricing, resolved.channelPricing)
		pricing.SupportsCacheBreakdown = resolved.SupportsCacheBreakdown
		return pricing
	}
	return nil
}

// intervalToModelPricing 将区间定价转换为 ModelPricing
func intervalToModelPricing(iv *PricingInterval, base *ModelPricing, chPricing *ChannelModelPricing) *ModelPricing {
	pricing := &ModelPricing{}
	if base != nil {
		*pricing = *base
	}
	applyMultiplier := func(value float64, multiplier *float64) float64 {
		if multiplier == nil {
			return value
		}
		return value * *multiplier
	}
	if iv.InputPrice != nil {
		pricing.InputPricePerTokenPriority = channelTierOverridePrice(pricing.InputPricePerToken, pricing.InputPricePerTokenPriority, *iv.InputPrice)
		pricing.InputPricePerToken = *iv.InputPrice
	} else if iv.InputMultiplier != nil {
		pricing.InputPricePerToken = applyMultiplier(pricing.InputPricePerToken, iv.InputMultiplier)
		pricing.InputPricePerTokenPriority = applyMultiplier(pricing.InputPricePerTokenPriority, iv.InputMultiplier)
	}
	if iv.OutputPrice != nil {
		pricing.OutputPricePerTokenPriority = channelTierOverridePrice(pricing.OutputPricePerToken, pricing.OutputPricePerTokenPriority, *iv.OutputPrice)
		pricing.OutputPricePerToken = *iv.OutputPrice
	} else if iv.OutputMultiplier != nil {
		pricing.OutputPricePerToken = applyMultiplier(pricing.OutputPricePerToken, iv.OutputMultiplier)
		pricing.OutputPricePerTokenPriority = applyMultiplier(pricing.OutputPricePerTokenPriority, iv.OutputMultiplier)
	}
	if iv.CacheWritePrice != nil {
		pricing.CacheCreationPricePerTokenPriority = channelTierOverridePrice(pricing.CacheCreationPricePerToken, pricing.CacheCreationPricePerTokenPriority, *iv.CacheWritePrice)
		pricing.CacheCreationPricePerToken = *iv.CacheWritePrice
		pricing.CacheCreationPriceExplicit = true
		pricing.CacheCreation5mPrice = *iv.CacheWritePrice
		if iv.CacheWrite1hPrice == nil {
			pricing.CacheCreation1hPrice = *iv.CacheWritePrice
		}
	} else if iv.CacheWriteMultiplier != nil {
		pricing.CacheCreationPricePerToken = applyMultiplier(pricing.CacheCreationPricePerToken, iv.CacheWriteMultiplier)
		pricing.CacheCreationPricePerTokenPriority = applyMultiplier(pricing.CacheCreationPricePerTokenPriority, iv.CacheWriteMultiplier)
		pricing.CacheCreation5mPrice = applyMultiplier(pricing.CacheCreation5mPrice, iv.CacheWriteMultiplier)
		pricing.CacheCreation1hPrice = applyMultiplier(pricing.CacheCreation1hPrice, iv.CacheWriteMultiplier)
	}
	if iv.CacheWrite1hPrice != nil {
		pricing.CacheCreation1hPrice = *iv.CacheWrite1hPrice
		pricing.SupportsCacheBreakdown = true
	}
	if iv.CacheReadPrice != nil {
		pricing.CacheReadPricePerTokenPriority = channelTierOverridePrice(pricing.CacheReadPricePerToken, pricing.CacheReadPricePerTokenPriority, *iv.CacheReadPrice)
		pricing.CacheReadPricePerToken = *iv.CacheReadPrice
	} else if iv.CacheReadMultiplier != nil {
		pricing.CacheReadPricePerToken = applyMultiplier(pricing.CacheReadPricePerToken, iv.CacheReadMultiplier)
		pricing.CacheReadPricePerTokenPriority = applyMultiplier(pricing.CacheReadPricePerTokenPriority, iv.CacheReadMultiplier)
	}
	// 渠道定价存在时，ImageOutputPrice 显式覆盖；图片输入价用渠道级配置
	// （区间不携带图片输入价，与 image_output 一致）。
	if chPricing != nil {
		pricing.ImageOutputPriceExplicit = true
		if chPricing.ImageOutputPrice != nil {
			pricing.ImageOutputPricePerToken = *chPricing.ImageOutputPrice
		}
		applyChannelImageInputPrice(chPricing, pricing)
	}
	return pricing
}

// GetRequestTierPrice 根据层级标签获取按次价格
func (r *ModelPricingResolver) GetRequestTierPrice(resolved *ResolvedPricing, tierLabel string) float64 {
	for _, tier := range resolved.RequestTiers {
		if tier.TierLabel == tierLabel && tier.PerRequestPrice != nil {
			return *tier.PerRequestPrice
		}
	}
	return 0
}

// GetRequestTierPriceByContext 根据 context token 数获取按次价格
func (r *ModelPricingResolver) GetRequestTierPriceByContext(resolved *ResolvedPricing, totalContextTokens int) float64 {
	iv := FindMatchingInterval(resolved.RequestTiers, totalContextTokens)
	if iv != nil && iv.PerRequestPrice != nil {
		return *iv.PerRequestPrice
	}
	return 0
}
