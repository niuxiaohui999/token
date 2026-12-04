package service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
)

// PlazaOfficialPricing 模型广场展示用的官方参考价（USD per token），与计费同源：
// LiteLLM → 内置兜底价卡 → 模型策略。字段为 nil 表示该项缺失（0 视为未配置）。
type PlazaOfficialPricing struct {
	InputPrice        *float64
	OutputPrice       *float64
	CacheWritePrice   *float64 // 5m 缓存写入（= LiteLLM cache_creation）
	CacheWrite1hPrice *float64 // 1h 缓存写入，仅计费会区分 5m/1h 时给出
	CacheReadPrice    *float64
	// Intervals 官方长上下文阶梯（多档时给出），不受分组开关影响。
	Intervals []PricingInterval
}

// PlazaModel 模型广场中单个模型条目：按实收口径合成的展示定价 + 官方参考价。
type PlazaModel struct {
	Name            string
	Platform        string
	Pricing         *ChannelModelPricing
	OfficialPricing *PlazaOfficialPricing
	// LongContextBasis 多档时的计价基准（整单 / 仅超出部分），单档为空。
	LongContextBasis ContextPricingBasis
	// TimePricing 计费会生效的分时倍率时段；无分时为 nil。
	TimePricing *TimePricingSchedule
	// VideoTierPricing 为 true 表示 Pricing.Intervals 是按「输出分辨率 × 输入是否含视频」
	// 分档的视频档位价，而不是 token 上下文阶梯。两者量纲与语义都不同（档位价与
	// token 数无关、输入与输出同价），展示侧据此换成单列「档位 → 单价」形态。
	VideoTierPricing bool
	// PricingUnavailable 为 true 表示「定价条目命中但一个可用单价都没有 / 根本没条目
	// 且不在内置价卡」——与计费侧 ResolvedPricing.pricingUnavailable 同源（同一个
	// 解析器、同一份判据，fail-closed 前的同一标记）。此时展示价全是探针 0，前端
	// 应渲染「-」而不是 0.00（后者会被误读成免费）。
	PricingUnavailable bool
	// IsVideo 为 true 表示该模型属视频生成平台（ctyun_video / wujie_video）。
	// 前端据此提供「文本 / 视频」模态筛选标签。判据走真实平台而非分组平台，
	// 因为「全部模型」伪分组（composite）里文本与视频混排。
	IsVideo bool
	// Vendor 模型厂商（按名称前缀推断），前端据此提供厂商筛选。
	Vendor string
	// Discount 折扣（折）：该模型定价条目的销售倍率 × 10，即卡片右上角「官方价 N 折」
	// 角标上的那个数。仅在销售倍率落在 (0,1) 时给值（0 表示不打折 / 未配置，前端不渲染）。
	//
	// 只下发一个折算后的展示数、不下发倍率本身：广场对客的契约是「只有绝对价」，
	// 而折扣是最初就要公开展示的营销信息（角标文案自带「官方价」），不属被收敛的内部倍率。
	Discount float64
	// Maintenance 为 true 表示该模型（「全部模型」伪分组内）当前没有任何可调度账号
	// 在供，仅由「活跃但暂停调度」的账号（手动停调度 / 限流 / 过载 / 临时停调度等）
	// 映射而来。广场保留该模型并让前端灰化 + 标「维护中」，而不是让它从价目里消失；
	// 账号恢复调度后该标记自动消失。计费侧本就无账号可派，请求走既有失败路径。
	Maintenance bool
}

// PlazaGroup 模型广场中以分组为顶层的条目。
//
// 与 AvailableGroupRef 相比多了 Description 与 Models；Models 来自该分组关联渠道的
// 支持模型（普通分组按分组平台隔离，Composite 分组展开关联渠道已配置的
// 具体平台），与「可用渠道」页口径一致。
type PlazaGroup struct {
	ID                 int64
	Name               string
	Description        string
	Platform           string
	SubscriptionType   string
	RateMultiplier     float64
	PeakRateEnabled    bool
	PeakStart          string
	PeakEnd            string
	PeakRateMultiplier float64
	IsExclusive        bool
	// 图片按次实付倍率：ImageRateIndependent 为 true 时，图片计费模型的实付
	// = 档位价 × ImageRateMultiplier，不乘分组/用户专属倍率（与计费口径一致）。
	ImageRateIndependent bool
	ImageRateMultiplier  float64
	// LongContextPricingEnabled 分组是否按上下文长度应用阶梯价；关闭时模型展示的是最低档。
	LongContextPricingEnabled bool
	Models                    []PlazaModel
	// AgentCostFactor 代理商倍率（> 0 = 该分组归属代理商且管理员已设倍率）。
	// 展示价折算用：代理商分组展示的是「代理商成本价 × 销售倍率」
	// （代理商成本价 = 标准价 × 条目成本倍率 × 代理商倍率），与计费侧同源。
	// 平台直营分组恒为 0，展示价逐分不变。
	//
	// 注意：「全部模型」伪分组（ID=0）恒为 0 —— 它展示的是**无分组 Key**的口径，
	// 而计费侧无分组 Key 走合并定价、同样不乘代理商倍率，两者仍然自洽。
	AgentCostFactor float64
}

// ModelPlazaService 聚合模型广场数据。
//
// 模型枚举来自渠道配置；token 模型的展示单价与阶梯由 BillingService 的阶梯表
// 查询给出（与扣费走同一条解析链与计费函数），图片/按次模型沿用渠道/分组档位价。
type ModelPlazaService struct {
	channelRepo    ChannelRepository
	groupRepo      GroupRepository
	accountRepo    AccountRepository
	pricingService *PricingService
	billingService *BillingService
	resolver       *ModelPricingResolver
}

// NewModelPlazaService 创建模型广场服务。
func NewModelPlazaService(
	channelRepo ChannelRepository,
	groupRepo GroupRepository,
	accountRepo AccountRepository,
	pricingService *PricingService,
	billingService *BillingService,
	resolver *ModelPricingResolver,
) *ModelPlazaService {
	return &ModelPlazaService{
		channelRepo:    channelRepo,
		groupRepo:      groupRepo,
		accountRepo:    accountRepo,
		pricingService: pricingService,
		billingService: billingService,
		resolver:       resolver,
	}
}

// agentCostFactor 该分组的代理商倍率（未接解析器 / 平台分组一律 0）。
func (s *ModelPlazaService) agentCostFactor(ctx context.Context, groupID int64) float64 {
	if s == nil || s.resolver == nil || groupID == 0 {
		return 0
	}
	return s.resolver.AgentCostFactor(ctx, groupID)
}

// ListGroups 返回模型广场数据：每个活跃分组附带其可用模型与定价。
//
// 模型枚举口径与 ListAvailable 一致（Active 渠道、SupportedModels ∪ 全局定价回落、
// 平台隔离），仅把顶层从渠道换成分组：
//   - 渠道按 lower(name) 排序后遍历，保证同名模型去重结果确定；
//   - 同分组同名模型「先见者胜」，仅当已存条目无定价而新条目有定价时升级替换；
//   - token 模型的单价与阶梯按实收口径合成（见 ResolveContextPricingSchedule），
//     图片计费模型的档位价按实收口径合成（见 plazaImageDisplayPricing）；
//   - 每个模型附带官方参考价（查不到为 nil）；
//   - 只返回 Models 非空的分组；分组按 RateMultiplier 升序（同倍率按名称），
//     组内模型按名称排序。
//
// 可见性过滤（专属分组）不在此层做，由 handler 按登录态裁剪。
func (s *ModelPlazaService) ListGroups(ctx context.Context) ([]PlazaGroup, error) {
	channels, err := s.channelRepo.ListAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	groups, err := s.groupRepo.ListActive(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active groups: %w", err)
	}

	sort.SliceStable(channels, func(i, j int) bool {
		return strings.ToLower(channels[i].Name) < strings.ToLower(channels[j].Name)
	})

	byGroup := make(map[int64]*PlazaGroup, len(groups))
	groupEnt := make(map[int64]*Group, len(groups))
	order := make([]int64, 0, len(groups))
	for i := range groups {
		g := &groups[i]
		byGroup[g.ID] = &PlazaGroup{
			ID:                        g.ID,
			Name:                      g.Name,
			Description:               g.Description,
			Platform:                  g.Platform,
			SubscriptionType:          g.SubscriptionType,
			RateMultiplier:            g.RateMultiplier,
			PeakRateEnabled:           g.PeakRateEnabled,
			PeakStart:                 g.PeakStart,
			PeakEnd:                   g.PeakEnd,
			PeakRateMultiplier:        g.PeakRateMultiplier,
			IsExclusive:               g.IsExclusive,
			ImageRateIndependent:      g.ImageRateIndependent,
			ImageRateMultiplier:       g.ImageRateMultiplier,
			LongContextPricingEnabled: g.LongContextPricingEnabled,
			AgentCostFactor:           s.agentCostFactor(ctx, g.ID),
		}
		groupEnt[g.ID] = g
		order = append(order, g.ID)
	}

	type modelKey struct {
		platform string
		name     string
	}
	// modelIdx[groupID][platform+modelName] = index into byGroup[groupID].Models
	modelIdx := make(map[int64]map[modelKey]int, len(groups))
	for i := range channels {
		ch := &channels[i]
		if ch.Status != StatusActive {
			continue
		}
		ch.normalizeBillingModelSource()
		supported := ch.SupportedModels()
		fillGlobalPricingFallback(s.pricingService, supported)

		for _, gid := range ch.GroupIDs {
			pg, ok := byGroup[gid]
			if !ok {
				continue
			}
			idx := modelIdx[gid]
			if idx == nil {
				idx = make(map[modelKey]int, len(supported))
				modelIdx[gid] = idx
			}
			for j := range supported {
				m := supported[j]
				if pg.Platform == PlatformComposite {
					if !isConcreteRequestPlatform(m.Platform) {
						continue
					}
				} else if m.Platform != pg.Platform {
					continue
				}
				key := modelKey{platform: m.Platform, name: m.Name}
				if at, seen := idx[key]; seen {
					// 先见者胜；仅当已存条目无定价而新条目有定价时升级。
					if pg.Models[at].Pricing == nil && m.Pricing != nil {
						pg.Models[at].Pricing = m.Pricing
					}
					continue
				}
				idx[key] = len(pg.Models)
				pg.Models = append(pg.Models, PlazaModel{
					Name:     m.Name,
					Platform: m.Platform,
					Pricing:  m.Pricing,
					IsVideo:  IsVideoPlatform(m.Platform),
					Vendor:   ModelVendor(m.Name),
				})
			}
		}
	}

	officialMemo := make(map[string]*PlazaOfficialPricing)
	out := make([]PlazaGroup, 0, len(order))
	for _, gid := range order {
		pg := byGroup[gid]
		if len(pg.Models) == 0 {
			continue
		}
		sort.SliceStable(pg.Models, func(i, j int) bool {
			return plazaModelLess(pg.Models[i], pg.Models[j])
		})
		g := groupEnt[gid]
		for j := range pg.Models {
			s.fillDisplayPricing(ctx, &pg.Models[j], g)
			pg.Models[j].OfficialPricing = s.lookupOfficialPricing(ctx, pg.Models[j].Name, officialMemo)
		}
		out = append(out, *pg)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].RateMultiplier != out[j].RateMultiplier {
			return out[i].RateMultiplier < out[j].RateMultiplier
		}
		return out[i].Name < out[j].Name
	})

	// 2026-09-12 二开决策（统一路由）：聚合全部可调度账号的 model_mapping 白名单，
	// 生成「全部模型」伪分组置于返回头部。伪分组倍率恒为 1.0（与无分组 key 的
	// 全局默认计费倍率一致），实付定价匹配所有活跃分组的 model_pricing 条目
	// （含通配），未命中条目的模型回退官方参考价。
	//
	// 按 order（ListActive 顺序）展开分组后传入：计费侧读的就是 ListActive 本身，
	// 只有同序才能保证「展示价 = 无分组 key 扣费价」。
	orderedGroups := make([]*Group, 0, len(order))
	for _, gid := range order {
		if g := groupEnt[gid]; g != nil {
			orderedGroups = append(orderedGroups, g)
		}
	}
	if unified := s.buildUnifiedWhitelistGroup(ctx, orderedGroups); unified != nil {
		for j := range unified.Plaza.Models {
			s.fillDisplayPricing(ctx, &unified.Plaza.Models[j], unified.Group)
			unified.Plaza.Models[j].OfficialPricing = s.lookupOfficialPricing(ctx, unified.Plaza.Models[j].Name, officialMemo)
		}
		out = append([]PlazaGroup{*unified.Plaza}, out...)
	}
	return out, nil
}

// plazaUnifiedGroupName 统一路由伪分组的展示名。
const plazaUnifiedGroupName = "全部模型"

// ListGroupsForViewer 同 ListGroups，但伪分组（「全部模型」）按**观看者的代理身份**分叉：
// viewerAgentMults 非空时（观看者是某代理商本人或其子用户，映射 = 该观看者可见代理链的
// 分组 → 代理商倍率），归属这些分组的条目烘**代理链**（成本倍率 × 代理商倍率 ×
// agent_sale_multiplier；asm 空 = 代理商成本价，不混平台销售倍率）。
// per-request 重建、不进缓存 —— 合并缓存（ListGroups / 无分组 Key 计费共用）恒为平台链。
func (s *ModelPlazaService) ListGroupsForViewer(ctx context.Context, viewerAgentMults map[int64]float64) ([]PlazaGroup, error) {
	if len(viewerAgentMults) == 0 {
		return s.ListGroups(ctx)
	}
	groups, err := s.ListGroups(ctx)
	if err != nil {
		return nil, err
	}
	// 重建伪分组头部：模型枚举与 ListGroups 相同（同一批可调度账号），仅定价合并
	// 换成代理链版本（WithAgentMults），展示价按重烘后的伪分组条目重算。
	refs, err := s.groupRepo.ListActive(ctx)
	if err != nil {
		return nil, err
	}
	orderedGroups := make([]*Group, 0, len(refs))
	for i := range refs {
		orderedGroups = append(orderedGroups, &refs[i])
	}
	unified := s.buildUnifiedWhitelistGroupWithAgentMults(ctx, orderedGroups, viewerAgentMults)
	if unified == nil {
		return groups, nil
	}
	officialMemo := make(map[string]*PlazaOfficialPricing)
	for j := range unified.Plaza.Models {
		s.fillDisplayPricing(ctx, &unified.Plaza.Models[j], unified.Group)
		unified.Plaza.Models[j].OfficialPricing = s.lookupOfficialPricing(ctx, unified.Plaza.Models[j].Name, officialMemo)
	}
	// 替换头部伪分组（groups[0] 就是伪分组 —— ListGroups 把它置于返回头部）。
	if len(groups) > 0 && groups[0].ID == 0 {
		groups[0] = *unified.Plaza
	} else {
		groups = append([]PlazaGroup{*unified.Plaza}, groups...)
	}
	return groups, nil
}

// unifiedWhitelistGroup 聚合结果：Plaza 为广场条目，Group 为定价解析用的伪分组实体。
type unifiedWhitelistGroup struct {
	Plaza *PlazaGroup
	Group *Group
}

// buildUnifiedWhitelistGroup 把全部可调度账号的 model_mapping 键聚合成一个伪分组。
// 模型平台取提供该模型的账号平台（按账号 ID 升序先见者胜，保证结果确定）；
// 账号不可用或 repo 未注入时返回 nil。
//
// orderedGroups 必须按 ListActive 的返回顺序传入（调用方用 order 切片构造），
// 使伪分组的实收价与无分组 key 的实际扣费取到同一个分组的同一条定价。
func (s *ModelPlazaService) buildUnifiedWhitelistGroup(ctx context.Context, orderedGroups []*Group) *unifiedWhitelistGroup {
	return s.buildUnifiedWhitelistGroupWithAgentMults(ctx, orderedGroups, nil)
}

// buildUnifiedWhitelistGroupWithAgentMults 同上，显式接「观看者可见代理链的分组 → 代理商倍率」
// 映射：非空时伪分组定价合并改走代理链版本（MergeActiveGroupModelPricingWithAgentMults，
// 归属这些分组的条目烘 代理成本倍率 × 代理商倍率 × agent_sale_multiplier），供
// 广场「按观看者分叉」使用（0.2.99）；nil 时与平台链版本逐分等价。
func (s *ModelPlazaService) buildUnifiedWhitelistGroupWithAgentMults(ctx context.Context, orderedGroups []*Group, viewerAgentMults map[int64]float64) *unifiedWhitelistGroup {
	if s.accountRepo == nil {
		return nil
	}
	accounts, err := s.accountRepo.ListSchedulable(ctx)
	if err != nil {
		return nil
	}
	sort.SliceStable(accounts, func(i, j int) bool { return accounts[i].ID < accounts[j].ID })

	type modelKey struct{ platform, name string }
	seen := make(map[modelKey]struct{})
	maintained := make(map[modelKey]struct{})
	names := make([]string, 0)
	platformOf := make(map[string]string)
	// collect 把账号 model_mapping 里的模型并入枚举。maintenance=true 仅用于第二遍
	// （活跃但暂停调度的账号）：只有可调度池内没人供的模型才会带上维护中标记。
	collect := func(acc *Account, maintenance bool) {
		mapping := acc.GetModelMapping()
		for name := range mapping {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			key := modelKey{platform: acc.Platform, name: name}
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			if maintenance {
				maintained[key] = struct{}{}
			}
			if _, ok := platformOf[name]; !ok {
				platformOf[name] = acc.Platform
			}
			names = append(names, name)
		}
	}
	for i := range accounts {
		acc := &accounts[i]
		if !acc.IsActive() || !acc.Schedulable {
			continue
		}
		collect(acc, false)
	}

	// 维护中枚举：active 但不在可调度池（ListSchedulable）里的账号 —— 手动暂停调度、
	// 限流/过载窗口、临时停调度、到期自动暂停等都会落到这里。它们独有的模型保留在
	// 广场并标 Maintenance，上游恢复调度后（重新进可调度池）标记自动消失。
	// ListActive 失败时降级为旧行为（停调度模型照旧从广场消失），不阻塞广场渲染。
	if active, aerr := s.accountRepo.ListActive(ctx); aerr == nil {
		inPool := make(map[int64]struct{}, len(accounts))
		for i := range accounts {
			inPool[accounts[i].ID] = struct{}{}
		}
		for i := range active {
			acc := &active[i]
			if _, ok := inPool[acc.ID]; ok {
				continue
			}
			collect(acc, true)
		}
	}
	if len(names) == 0 {
		return nil
	}
	sort.Strings(names)
	// 同名模型可能由多平台账号提供：主条目取先见平台（names 已按平台先见去重，
	// 排序后同名只保留首个条目），其余平台条目排在同名主条目之后。
	isMaintained := func(k modelKey) bool {
		_, ok := maintained[k]
		return ok
	}
	models := make([]PlazaModel, 0, len(seen))
	emitted := make(map[modelKey]struct{}, len(seen))
	for _, name := range names {
		key := modelKey{platform: platformOf[name], name: name}
		if _, ok := emitted[key]; ok {
			continue
		}
		emitted[key] = struct{}{}
		models = append(models, PlazaModel{Name: name, Platform: key.platform, IsVideo: IsVideoPlatform(key.platform), Vendor: ModelVendor(name), Maintenance: isMaintained(key)})
	}
	for key := range seen {
		if _, ok := emitted[key]; !ok {
			emitted[key] = struct{}{}
			models = append(models, PlazaModel{Name: key.name, Platform: key.platform, IsVideo: IsVideoPlatform(key.platform), Vendor: ModelVendor(key.name), Maintenance: isMaintained(key)})
		}
	}
	sort.SliceStable(models, func(i, j int) bool {
		return plazaModelLess(models[i], models[j])
	})

	// 定价解析上下文：合并全部活跃分组的 model_pricing（fillDisplayPricing 的
	// resolver 会按模型名/通配匹配任一条目），倍率 1.0 与无分组 key 计费口径一致。
	//
	// 合并口径与顺序由 MergeActiveGroupModelPricing 统一提供，计费侧
	// （ModelPricingResolver.mergedActiveGroupPricing）走的是同一份实现——
	// 展示价与无分组 Key 的实际扣费不会再分叉。
	//
	// 顺序即 ListActive 顺序（见入参说明）：同一模型被多个分组配置不同单价时，
	// 命中结果取决于遍历顺序。此前这里直接 range map，顺序随机，展示价随请求漂移，
	// 「展示价 = 计费价」无法成立。
	//
	// 2026-10-10 0.2.99 回滚：伪分组 = **公共视角 = 平台链**（0.2.98 曾烘代理链，
	// 管理员/普通用户的广场价也变成代理价）。代理商/子用户视角由 handler 按观看者
	// 身份调 ListGroupsForViewer 分叉（per-request 重建，不进缓存）。
	var mergedPricing []ChannelModelPricing
	if len(viewerAgentMults) > 0 {
		mergedPricing = MergeActiveGroupModelPricingWithAgentMults(orderedGroups, viewerAgentMults)
	} else {
		mergedPricing = MergeActiveGroupModelPricing(orderedGroups)
	}
	if mergedPricing == nil {
		mergedPricing = make([]ChannelModelPricing, 0)
	}
	pseudo := &Group{
		ID:                        0,
		Name:                      plazaUnifiedGroupName,
		Platform:                  PlatformComposite,
		RateMultiplier:            1.0,
		LongContextPricingEnabled: true,
		ModelPricing:              mergedPricing,
	}
	return &unifiedWhitelistGroup{
		Plaza: &PlazaGroup{
			ID:                        0,
			Name:                      plazaUnifiedGroupName,
			Description:               "统一路由白名单：全部可调度账号对外开放的模型",
			Platform:                  PlatformComposite,
			RateMultiplier:            1.0,
			LongContextPricingEnabled: true,
			Models:                    models,
		},
		Group: pseudo,
	}
}

// fillDisplayPricing 把模型的展示定价换成实收口径：
// 视频分档模型取分组条目里的档位行，token 模型取计费阶梯表
// （单价与档位均由真实计费函数得出），图片/按次模型（或阶梯表不可用时）
// 沿用渠道定价与分组图片档位价。
func (s *ModelPlazaService) fillDisplayPricing(ctx context.Context, m *PlazaModel, g *Group) {
	// 阶梯表即便不用于实付价也要取一次：分时倍率时段只在这里拿得到。
	var sched *ContextPricingSchedule
	if s.billingService != nil && s.resolver != nil {
		got, err := s.billingService.ResolveContextPricingSchedule(ctx, s.resolver, ContextPricingScheduleInput{
			Model:    m.Name,
			Group:    g,
			Platform: m.Platform,
		})
		if err == nil {
			sched = got
		}
	}
	// 「缺价」判据与计费同源：直接走同一个解析器拿同一份标记（见 PlazaModel.PricingUnavailable）。
	// 计费侧对这种模型 fail-closed 报错不记账；展示侧不该再渲染探针 0 冒充 0.00。
	if s.resolver != nil {
		if resolved := s.resolver.Resolve(ctx, PricingInput{Model: m.Name, Group: g}); resolved != nil && resolved.pricingUnavailable {
			m.PricingUnavailable = true
		}
	}
	// 折扣角标（「官方价 N 折」）与下面三段展示价取的是同一个倍率，故角标与实付价
	// 天然同步：改了销售倍率，价格与角标一起变，不会出现「价格打了折、角标还是旧数」。
	m.Discount = plazaDiscountZhe(g, m.Name)
	// 视频档位优先：档位单价与 token 数正交，阶梯表取不到，必须单独合成。
	if video := plazaVideoTierDisplayPricing(g, m.Name); video != nil {
		m.Pricing = withDefaultMaxReasoningEffortMultiplier(video, m.Name)
		m.VideoTierPricing = true
		if len(video.Intervals) > 1 {
			m.LongContextBasis = ContextPricingBasisWholeRequest
		}
		if sched != nil {
			m.TimePricing = sched.TimePricing
		}
		return
	}
	if sched != nil && len(sched.Tiers) > 0 {
		m.Pricing = withDefaultMaxReasoningEffortMultiplier(plazaPricingFromSchedule(m.Pricing, sched), m.Name)
		if len(sched.Tiers) > 1 {
			m.LongContextBasis = sched.Basis
		}
		m.TimePricing = sched.TimePricing
		return
	}
	m.Pricing = withDefaultMaxReasoningEffortMultiplier(plazaImageDisplayPricing(m.Pricing, g), m.Name)
}

// plazaDiscountZhe 把该模型生效的销售倍率折算成折扣（折）：0.7 → 7，0.85 → 8.5。
//
// 取值顺序与展示价一致：条目级销售倍率 > 分组级销售倍率（含旧 rate_multiplier 兜底）。
// 只读配置、不叠用户专属倍率 —— 角标是公开的营销标示，不该随登录身份变化。
//
// 仅在倍率落在 (0,1) 时返回非 0：倍率 ≥ 1 是加价而非折扣，而角标文案是「官方价 N 折」，
// 在那种情形下没有意义；未配置同理（没折扣就没什么可标）。返回 0 由展示层决定不渲染。
func plazaDiscountZhe(g *Group, model string) float64 {
	if g == nil {
		return 0
	}
	rate := g.EffectiveSaleMultiplier()
	if entry := matchGroupModelPricing(g, model); entry != nil &&
		entry.SaleMultiplier != nil && *entry.SaleMultiplier > 0 {
		rate = *entry.SaleMultiplier
	}
	if rate <= 0 || rate >= 1 {
		return 0
	}
	// 折 = 倍率 × 10，保留两位小数；先乘 1000 再除 100 是为了顺手抹掉浮点噪声
	// （0.7 × 1000 = 699.9999999999999）。
	return math.Round(rate*1000) / 100
}

// plazaVideoTierDisplayPricing 用分组定价条目里的视频档位行合成展示定价。
//
// 视频分档（token 口径）的单价按「输出分辨率 × 输入是否含视频」取，与 token 数正交
// （计费见 GetIntervalPricingByTier）；而 plazaPricingFromSchedule 走的是上下文阶梯
// 探针，按 token 数取价，且 billing_context_schedule.go 会显式剔除档位行。两套口径
// 接不上：只配了档位价的模型在广场上只能看到兜底基础价，运营者在分组定价卡里填的
// 档位单价一个都显示不出来 —— 展示价与分组定价就此长期对不上。
//
// 这里用与计费同一份数据（同一个定价条目、同一批档位、同一个单价）合成展示区间，
// 不引入第二套价格口径：展示价 = 档位单价 × 生效倍率，与扣费算式逐字一致。
//
// 取档判据与 GetIntervalPricingByTier 同款——档位至少要有一个 token 单价。没填价的
// 档位在计费侧直接报「无价可循」（用户拍板 2026-09-15，不再回落基础价），展示出来
// 只会让人以为该档已生效。
// 无可用档位（未配档位、或条目不是 token 计费）时返回 nil，调用方回落既有口径，
// 未启用视频分档的模型展示行为完全不变。
func plazaVideoTierDisplayPricing(g *Group, model string) *ChannelModelPricing {
	entry := matchGroupModelPricing(g, model)
	if entry == nil {
		return nil
	}
	// 档位标签只在 token 口径下表示「分辨率单价」。按次/图片/按秒条目的档位另行
	// 承载 per_request_price，语义不同，不能混用。
	if entry.BillingMode != "" && entry.BillingMode != BillingModeToken {
		return nil
	}
	tiers := make([]PricingInterval, 0, len(entry.Intervals))
	for _, iv := range GroupVideoTierIntervals(entry.Intervals) {
		switch {
		case iv.InputPrice == nil && iv.OutputPrice == nil:
			// 与 GetIntervalPricingByTier 同款判据：没填价的档位在计费侧直接报错，
			// 展示出来只会让人以为该档已生效。
			continue
		case iv.InputPrice == nil:
			// 档位行只承载「一个档位的成本单价」（表单就是一个输入框，落库两侧同值）。
			// 历史或手改数据只填了一侧时在这里补齐 —— 否则前端 resolveIntervalPrices
			// 会把缺的那侧回落到兜底基础价，展示出一个不属于该档的数字。
			v := *iv.OutputPrice
			iv.InputPrice = &v
		case iv.OutputPrice == nil:
			v := *iv.InputPrice
			iv.OutputPrice = &v
		}
		iv.SortOrder = len(tiers)
		tiers = append(tiers, iv)
	}
	if len(tiers) == 0 {
		return nil
	}
	return &ChannelModelPricing{
		BillingMode: BillingModeToken,
		// 档位未命中时的兜底成本价：与计费回落的目标同值。有多档时前端不展示它，
		// 但读 InputPrice 的消费方拿到的仍是真实兜底价，而不是第一档单价。
		InputPrice:  entry.InputPrice,
		OutputPrice: entry.OutputPrice,
		// 条目级销售倍率与档位单价同源：售价 = 档位单价 × 生效倍率。漏带会让前端
		// 错误地回落到分组倍率，展示价与扣费价从这一刻起分叉。
		SaleMultiplier:               entry.SaleMultiplier,
		MaxReasoningEffortMultiplier: entry.MaxReasoningEffortMultiplier,
		// 故意不带缓存价：视频档位没有缓存口径，带上平价的缓存价会让每一档都
		// 渲染出同样的缓存单价（前端按 base 回落填充），等于凭空造价。
		Intervals: tiers,
	}
}

func withDefaultMaxReasoningEffortMultiplier(pricing *ChannelModelPricing, model string) *ChannelModelPricing {
	if pricing == nil || pricing.MaxReasoningEffortMultiplier != nil {
		return pricing
	}
	multiplier := defaultMaxReasoningEffortMultiplier(model)
	if multiplier == nil {
		return pricing
	}
	cloned := pricing.Clone()
	cloned.MaxReasoningEffortMultiplier = multiplier
	return &cloned
}

// plazaPricingFromSchedule 把阶梯表压成展示用的 ChannelModelPricing：
// 平价取首档单价，多档时 Intervals 逐档给出绝对单价；图片/按次字段沿用原始定价。
func plazaPricingFromSchedule(raw *ChannelModelPricing, sched *ContextPricingSchedule) *ChannelModelPricing {
	out := &ChannelModelPricing{BillingMode: BillingModeToken}
	if raw != nil {
		out.ImageInputPrice = raw.ImageInputPrice
		out.ImageOutputPrice = raw.ImageOutputPrice
		out.PerRequestPrice = raw.PerRequestPrice
		out.MaxReasoningEffortMultiplier = raw.MaxReasoningEffortMultiplier
	}
	first := sched.Tiers[0]
	out.InputPrice = first.Input
	out.OutputPrice = first.Output
	out.CacheWritePrice = first.CacheWrite
	out.CacheWrite1hPrice = first.CacheWrite1h
	out.CacheReadPrice = first.CacheRead
	if len(sched.Tiers) > 1 {
		out.Intervals = plazaIntervalsFromTiers(sched.Tiers)
	}
	return out
}

func plazaIntervalsFromTiers(tiers []ContextPricingTier) []PricingInterval {
	intervals := make([]PricingInterval, 0, len(tiers))
	for i, t := range tiers {
		intervals = append(intervals, PricingInterval{
			MinTokens:         t.MinTokens,
			MaxTokens:         t.MaxTokens,
			TierLabel:         t.Label,
			InputPrice:        t.Input,
			OutputPrice:       t.Output,
			CacheWritePrice:   t.CacheWrite,
			CacheWrite1hPrice: t.CacheWrite1h,
			CacheReadPrice:    t.CacheRead,
			SortOrder:         i,
		})
	}
	return intervals
}

// plazaImageDisplayPricing 为图片计费模型合成展示定价，使档位价与实收口径一致：
// 每档（1K/2K/4K）单价 = 分组图片价 > 渠道同档位价 > 渠道默认按次价，无价的档不展示。
// 分组未配任何图片价、或定价非图片模式时原样返回。返回克隆，不修改入参
// （渠道定价指针指向缓存共享数据）。
func plazaImageDisplayPricing(p *ChannelModelPricing, g *Group) *ChannelModelPricing {
	if p == nil || g == nil || p.BillingMode != BillingModeImage {
		return p
	}
	if g.ImagePrice1K == nil && g.ImagePrice2K == nil && g.ImagePrice4K == nil {
		return p
	}
	channelTierPrice := func(label string) *float64 {
		for i := range p.Intervals {
			if p.Intervals[i].TierLabel == label && p.Intervals[i].PerRequestPrice != nil {
				return p.Intervals[i].PerRequestPrice
			}
		}
		return p.PerRequestPrice
	}
	tiers := []struct {
		label      string
		groupPrice *float64
	}{
		{"1K", g.ImagePrice1K},
		{"2K", g.ImagePrice2K},
		{"4K", g.ImagePrice4K},
	}
	clone := *p
	clone.Intervals = make([]PricingInterval, 0, len(tiers))
	for i, t := range tiers {
		price := t.groupPrice
		if price == nil {
			price = channelTierPrice(t.label)
		}
		if price == nil {
			continue
		}
		v := *price
		clone.Intervals = append(clone.Intervals, PricingInterval{
			TierLabel:       t.label,
			PerRequestPrice: &v,
			SortOrder:       i,
		})
	}
	return &clone
}

// lookupOfficialPricing 查询模型的官方参考价（与计费同源：LiteLLM → 内置兜底 → 模型策略），
// 带 memo 避免同名模型重复解析。官方阶梯按无分组、无渠道的口径查阶梯表。
// billingService 为 nil（测试场景）或查不到时返回 nil。
func (s *ModelPlazaService) lookupOfficialPricing(ctx context.Context, modelName string, memo map[string]*PlazaOfficialPricing) *PlazaOfficialPricing {
	if s.billingService == nil {
		return nil
	}
	if cached, ok := memo[modelName]; ok {
		return cached
	}
	var result *PlazaOfficialPricing
	if mp, err := s.billingService.GetModelPricing(modelName); err == nil && mp != nil {
		result = &PlazaOfficialPricing{
			InputPrice:      nonZeroPtr(mp.InputPricePerToken),
			OutputPrice:     nonZeroPtr(mp.OutputPricePerToken),
			CacheWritePrice: nonZeroPtr(mp.CacheCreationPricePerToken),
			CacheReadPrice:  nonZeroPtr(mp.CacheReadPricePerToken),
		}
		// 计费只在支持 5m/1h 分档时使用 1h 价，其余情况 1h 价对用户无意义。
		if mp.SupportsCacheBreakdown {
			result.CacheWrite1hPrice = nonZeroPtr(mp.CacheCreation1hPrice)
		}
		if s.resolver != nil {
			sched, schedErr := s.billingService.ResolveContextPricingSchedule(ctx, s.resolver, ContextPricingScheduleInput{Model: modelName})
			if schedErr == nil && sched != nil && len(sched.Tiers) > 1 {
				result.Intervals = plazaIntervalsFromTiers(sched.Tiers)
			}
		}
		if result.InputPrice == nil && result.OutputPrice == nil && result.CacheWritePrice == nil &&
			result.CacheWrite1hPrice == nil && result.CacheReadPrice == nil && len(result.Intervals) == 0 {
			result = nil
		}
	}
	memo[modelName] = result
	return result
}

// plazaModelLess 模型广场组内排序：
//   - 视频模型排最后（文本在前），视频内部按名称字典序；
//   - 文本模型：置顶表（plazaPinnedOrder）优先，序号小的在前；
//   - 非置顶文本模型按发布日期倒序（最新在前），无日期的排在有日期者之后；
//   - 同日期 / 同为无日期时按名称字典序保证稳定性。
func plazaModelLess(a, b PlazaModel) bool {
	// 视频模型排最后（文本在前），各自内部按名称。
	if a.IsVideo != b.IsVideo {
		return !a.IsVideo // 文本排前
	}
	if a.IsVideo {
		// 视频组：纯名称字典序
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Platform < b.Platform
	}
	// 文本组：置顶优先
	ra, rb := plazaPinnedRank(a.Name), plazaPinnedRank(b.Name)
	if ra != rb {
		if ra == 0 {
			return false // b 有置顶，a 没有 → b 在前
		}
		if rb == 0 {
			return true // a 有置顶，b 没有 → a 在前
		}
		return ra < rb // 都有置顶，序号小的在前
	}
	if ra != 0 {
		// 同为置顶且序号相同（不会发生，但防御）
		return a.Name < b.Name
	}
	// 非置顶：发布日期倒序
	da, db := modelReleaseDate(a.Name), modelReleaseDate(b.Name)
	if da != db {
		if da == "" {
			return false // 无日期排后
		}
		if db == "" {
			return true // 有日期排前
		}
		return da > db // 倒序：最新在前
	}
	// 同日期（含同为空）：名称字典序
	if a.Name != b.Name {
		return a.Name < b.Name
	}
	return a.Platform < b.Platform
}
