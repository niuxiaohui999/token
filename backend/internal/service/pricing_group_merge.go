package service

import "context"

// 本文件定义「无分组 key」的定价来源，让展示侧与计费侧共用同一份口径。
//
// # 背景（为什么需要这份合并）
//
// 运营者手工维护的单价配置在**分组的 model_pricing** 里。有分组的 API Key 天然能命中
// 自身分组的定价；但无分组 Key（apiKey.Group == nil）此前会跳过整个手工定价层，
// 直接落到内置官方价，于是出现两种价格的背离：
//
//   - 模型广场（ModelPlazaService.buildUnifiedWhitelistGroup）用「合并全部活跃分组的
//     model_pricing」构成伪分组来展示实收价（API 响应里的 pricing）；
//   - 实际扣费却走内置价（API 响应里另有 official_pricing 作为对照展示）。
//
// 结果是用户看到「实收 0.2 / 0.8」，账单却按 1.584 / 4.752 扣。
//
// # 顺序确定性（重要）
//
// 同一个模型可能被多个分组配置了不同单价，合并结果按**传入切片顺序**取首个命中
// （精确匹配优先于通配，见 matchGroupModelPricing）。
// 因此两侧都必须传 **repository.ListActive 的返回顺序**（该查询为
// ORDER BY sort_order, id），**不得**传 map 迭代结果或另立排序 —— 否则
// 列表页展示的实收价与实际扣费会取到不同分组的价格，重新分叉。
//
// 两个调用方：ModelPlazaService.buildUnifiedWhitelistGroup 用 order 切片
// （ListActive 顺序）构造入参；ModelPricingResolver.mergedActiveGroupPricing
// 直接用 ListActive 的返回切片，天然同序。

// agentGroupChainLister 只声明合并时取「分组 → 代理商倍率」需要的方法，便于测试注入最小替身。
type agentGroupChainLister interface {
	ListAgentGroupCostMultipliers(ctx context.Context) (map[int64]float64, error)
}

// MergeActiveGroupModelPricing 按顺序合并全部活跃分组的 model_pricing 条目。
// 返回 nil 表示没有任何手工定价条目。
//
// 合并时会把**所属分组的销售倍率烘进条目**（见 bakeGroupSaleMultiplier）：
// 无分组 Key 的计费只拿得到这份扁平列表，分组归属在这一步之后就没了，
// 不烘的话分组级销售倍率对无分组 Key 完全失效（历史上正是如此 —— 无分组 Key
// 直接落到系统默认倍率，等于每笔请求都按原价出账）。烘进去后
// entrySaleMultiplier 在无分组 Key 上也能取到倍率，与有分组 Key 的
// 「用户专属 ?? 分组倍率」结果一致（无分组 Key 不存在用户专属倍率这一层）。
//
// 2026-10-10 拆分（用户口径「各设置各的，广场也分开」）：归属**代理商**的分组
// （agentMults 里有该分组且倍率 > 0）贡献的条目，烘入的是**代理链**而非平台链 ——
//   · 条目 agent_sale_multiplier 有值：SaleMultiplier = 成本倍率 × 代理商倍率 × asm
//     （= 代理商销售价 ÷ 标准价的折算系数，伪分组计费与广场「全部模型」都走它）；
//   · asm 未配置：SaleMultiplier = 成本倍率 × 代理商倍率（= 代理商成本价，**不混**平台
//     销售倍率 —— 0.2.97 曾回落平台链，会把管理员的价混进代理商对客价，已删）。
// 平台分组的条目照旧烘平台链（EffectiveSaleMultiplier），行为逐分不变。
//
// agentMults 为 nil / 空 map 时（未注入或全平台无代理商）与历史实现逐分等价。
//
// 入参与返回值都是值切片，调用方不得依赖其内部容量；合并只做浅拷贝（条目本身
// 由 matchGroupModelPricing 在命中时 Clone，不会污染原分组配置）。
func MergeActiveGroupModelPricing(groups []*Group) []ChannelModelPricing {
	return MergeActiveGroupModelPricingWithAgentMults(groups, nil)
}

// MergeActiveGroupModelPricingWithAgentMults 同上，显式接「分组 → 代理商倍率」映射。
// resolver 的合并缓存与广场的伪分组构造都传同一份映射，保证两侧同源。
func MergeActiveGroupModelPricingWithAgentMults(groups []*Group, agentMults map[int64]float64) []ChannelModelPricing {
	total := 0
	for _, g := range groups {
		if g != nil {
			total += len(g.ModelPricing)
		}
	}
	if total == 0 {
		return nil
	}
	merged := make([]ChannelModelPricing, 0, total)
	for _, g := range groups {
		if g == nil {
			continue
		}
		if agentMult, isAgent := agentMults[g.ID]; isAgent && agentMult > 0 {
			// 归属代理商的分组：烘代理链（成本倍率 × 代理商倍率 × 代理商销售倍率）。
			for i := range g.ModelPricing {
				merged = append(merged, bakeAgentChainMultiplier(g.ModelPricing[i], agentMult))
			}
			continue
		}
		groupMultiplier := g.EffectiveSaleMultiplier()
		for i := range g.ModelPricing {
			merged = append(merged, bakeGroupSaleMultiplier(g.ModelPricing[i], groupMultiplier))
		}
	}
	return merged
}

// bakeAgentChainMultiplier 把**代理链**的售价折算烘进条目（归属代理商的分组专用）。
//
// SaleMultiplier（平台销售倍率字段）承载伪分组/无分组 Key 计费与广场展示共用的
// 「生效售价 ÷ 标准价」系数：
//
//	条目 agent_sale_multiplier 有值 ⇒ 成本倍率 × 代理商倍率 × asm（= 代理商销售价）
//	未配置                          ⇒ 成本倍率 × 代理商倍率（= 代理商成本价，不混平台链）
//
// 条目级 sale_multiplier（平台销售倍率）在代理链里**不参与** —— 各设置各的。
// 条目的 CostMultiplier / AgentSaleMultiplier 等字段原样保留；AgentSaleMultiplier
// 保留在条目上，使有分组 Key 的代理商计费（CalculateCostUnified 优先取它）同源。
func bakeAgentChainMultiplier(entry ChannelModelPricing, agentMult float64) ChannelModelPricing {
	out := entry
	entryCost := 1.0
	if entry.CostMultiplier != nil && *entry.CostMultiplier > 0 {
		entryCost = *entry.CostMultiplier
	}
	effective := entryCost * agentMult
	if entry.AgentSaleMultiplier != nil && *entry.AgentSaleMultiplier > 0 {
		effective *= *entry.AgentSaleMultiplier
	}
	value := effective
	out.SaleMultiplier = &value
	return out
}

// bakeGroupSaleMultiplier 把分组销售倍率烘进条目，仅在该条目自身未配置销售倍率时写入。
//
// 条目级优先于分组级（「一个模型一个倍率」），因此条目已配值时原样返回，
// 不做任何叠乘 —— 烘倍率是**填充**而非**相乘**。
//
// 即使分组倍率恰为 1.0 也会写入：值为 1 时乘算结果不变，但能让
// entrySaleMultiplier 返回非 nil，从而不再回落系统默认倍率（口径统一）。
// 返回值是值拷贝，只替换 SaleMultiplier 指针，不触碰共享的 Intervals/Models 底层数组。
func bakeGroupSaleMultiplier(entry ChannelModelPricing, groupMultiplier float64) ChannelModelPricing {
	if entry.SaleMultiplier != nil && *entry.SaleMultiplier > 0 {
		return entry
	}
	if groupMultiplier <= 0 {
		return entry
	}
	out := entry
	value := groupMultiplier
	out.SaleMultiplier = &value
	return out
}

// BuildMergedPricingGroup 用合并后的手工定价构造伪分组，供无分组 Key 的计费解析使用。
// 返回 nil 表示没有任何手工定价条目（调用方应回落到内置价，行为与历史一致）。
//
// 倍率固定 1.0、LongContextPricingEnabled 为 true：与模型广场统一白名单分组口径一致，
// 也与无分组 Key 此前的长上下文计费行为一致（原先 input.Group == nil 即视为启用）。
func BuildMergedPricingGroup(groups []*Group) *Group {
	return BuildMergedPricingGroupWithAgentMults(groups, nil)
}

// BuildMergedPricingGroupWithAgentMults 同上，显式接「分组 → 代理商倍率」映射：
// 归属代理商的分组条目烘代理链（见 MergeActiveGroupModelPricingWithAgentMults）。
func BuildMergedPricingGroupWithAgentMults(groups []*Group, agentMults map[int64]float64) *Group {
	merged := MergeActiveGroupModelPricingWithAgentMults(groups, agentMults)
	if len(merged) == 0 {
		return nil
	}
	return &Group{
		ID:                        0,
		Name:                      plazaUnifiedGroupName,
		Platform:                  PlatformComposite,
		RateMultiplier:            1.0,
		LongContextPricingEnabled: true,
		ModelPricing:              merged,
	}
}
