//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/smarttoken-foundry/stf/internal/config"
	"github.com/stretchr/testify/require"
)

// 这些用例锁定「无分组 Key 也走运营者手工配置的分组单价」这一口径。
//
// 回归背景：无分组 Key 计费时 apiKey.Group == nil，此前会跳过全部手工 model_pricing
// 直接落到内置官方价，导致模型广场展示的实收价与实际扣费背离。
// 线上实例：key 27（无分组）请求 deepseek-v4-flash 35/16 token 按内置 1.584e-6/4.752e-6
// 扣费，而分组 2 手工配的是 0.2e-6/0.8e-6；展示价与扣费价不一致即为本缺陷的表征。

// stubPricingGroupLister 是 pricingGroupLister 的最小替身，并统计查询次数以验证缓存。
type stubPricingGroupLister struct {
	groups []Group
	err    error
	calls  int
}

func (s *stubPricingGroupLister) ListActive(_ context.Context) ([]Group, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	return s.groups, nil
}

// llmGroupWithManualPrices 复刻线上分组 2（LLM）的手工定价：glm-5.3-flash 与
// deepseek-v4-flash 都有显式单价。
func llmGroupWithManualPrices() Group {
	return Group{
		ID:             2,
		Name:           "LLM",
		Platform:       "deepseek",
		RateMultiplier: 1.0,
		ModelPricing: []ChannelModelPricing{
			{
				Models:      []string{"glm-5.3-flash"},
				InputPrice:  floatPtr(0.8e-6),
				OutputPrice: floatPtr(2.8e-6),
			},
			{
				Models:      []string{"deepseek-v4-flash"},
				InputPrice:  floatPtr(0.2e-6),
				OutputPrice: floatPtr(0.8e-6),
			},
		},
	}
}

func newResolverWithGroups(lister pricingGroupLister) *ModelPricingResolver {
	return newResolverWithGroupsAndBilling(lister, newTestBillingServiceForResolver())
}

// newResolverWithGroupsAndBilling 让解析器与调用方共用同一个 BillingService，
// 这样「解析出的定价」与「据此算出的金额」在同一口径下可断言。
func newResolverWithGroupsAndBilling(lister pricingGroupLister, bs *BillingService) *ModelPricingResolver {
	return NewModelPricingResolver(&ChannelService{}, bs).WithPricingGroupLister(lister)
}

// builtinCatalogForPricingRegression 目录底价刻意取线上内置官方价，与手工价明显不同，
// 使断言能区分「按手工价出账」与「按内置价出账」。minimax-m2 只存在于目录中，
// 用于验证未配手工价时仍照旧回落内置价。
func builtinCatalogForPricingRegression() *PricingService {
	return newStubPricingServiceFromMap(map[string]*LiteLLMModelPricing{
		"deepseek-v4-flash": {Mode: "chat", InputCostPerToken: 1.584e-6, OutputCostPerToken: 4.752e-6},
		"glm-5.3-flash":     {Mode: "chat", InputCostPerToken: 1.08e-6, OutputCostPerToken: 3.6e-6},
		"minimax-m2":        {Mode: "chat", InputCostPerToken: 2e-6, OutputCostPerToken: 8e-6},
	})
}

// ungroupedBillingEnv 构造完整计费环境：目录内置价 + 一份手工分组定价 + 真实网关服务，
// 让用例可以沿生产同一条链路（网关 → 解析器 → 计费）断言最终金额。
func ungroupedBillingEnv(t *testing.T) (*BillingService, *ModelPricingResolver, *GatewayService) {
	t.Helper()
	bs := NewBillingService(&config.Config{}, builtinCatalogForPricingRegression())
	resolver := newResolverWithGroupsAndBilling(
		&stubPricingGroupLister{groups: []Group{llmGroupWithManualPrices()}}, bs)
	gateway := &GatewayService{billingService: bs, resolver: resolver}
	return bs, resolver, gateway
}

// 无分组 Key 请求 glm-5.3-flash：应命中手工价 0.8e-6 / 2.8e-6，而不是内置官方价。
func TestResolve_UngroupedKeyUsesManualGroupPricing(t *testing.T) {
	lister := &stubPricingGroupLister{groups: []Group{llmGroupWithManualPrices()}}
	r := newResolverWithGroups(lister)

	resolved := r.Resolve(context.Background(), PricingInput{Model: "glm-5.3-flash"})

	if resolved.Source != PricingSourceGroup {
		t.Fatalf("Source = %q, want %q（无分组 Key 必须命中手工分组定价）", resolved.Source, PricingSourceGroup)
	}
	if resolved.BasePricing == nil {
		t.Fatal("BasePricing 为 nil，手工价未生效")
	}
	if got := resolved.BasePricing.InputPricePerToken; got != 0.8e-6 {
		t.Errorf("InputPricePerToken = %v, want %v", got, 0.8e-6)
	}
	if got := resolved.BasePricing.OutputPricePerToken; got != 2.8e-6 {
		t.Errorf("OutputPricePerToken = %v, want %v", got, 2.8e-6)
	}
}

// deepseek-v4-flash 同理：手工价 0.2e-6 / 0.8e-6。线上曾按内置 1.584e-6 / 4.752e-6 扣费。
func TestResolve_UngroupedKeyDeepSeekFlashUsesManualPrice(t *testing.T) {
	lister := &stubPricingGroupLister{groups: []Group{llmGroupWithManualPrices()}}
	r := newResolverWithGroups(lister)

	resolved := r.Resolve(context.Background(), PricingInput{Model: "deepseek-v4-flash"})

	if resolved.Source != PricingSourceGroup {
		t.Fatalf("Source = %q, want %q", resolved.Source, PricingSourceGroup)
	}
	if got := resolved.BasePricing.InputPricePerToken; got != 0.2e-6 {
		t.Errorf("InputPricePerToken = %v, want %v", got, 0.2e-6)
	}
	if got := resolved.BasePricing.OutputPricePerToken; got != 0.8e-6 {
		t.Errorf("OutputPricePerToken = %v, want %v", got, 0.8e-6)
	}
}

// 手工配置里没有该模型时，仍回落到内置价（不回退成「不计费」）。
func TestResolve_UngroupedKeyFallsBackWhenNoManualEntry(t *testing.T) {
	lister := &stubPricingGroupLister{groups: []Group{llmGroupWithManualPrices()}}
	r := newResolverWithGroups(lister)

	resolved := r.Resolve(context.Background(), PricingInput{Model: "claude-sonnet-4"})

	if resolved.Source == PricingSourceGroup {
		t.Fatalf("Source = %q，不应命中手工定价（该模型未配置）", resolved.Source)
	}
}

// 有分组的 Key 必须只看自己的分组，不能被其它分组的手工价影响（分组隔离不回归）。
func TestResolve_GroupedKeyNeverUsesMergedPricing(t *testing.T) {
	lister := &stubPricingGroupLister{groups: []Group{llmGroupWithManualPrices()}}
	r := newResolverWithGroups(lister)

	ownGroup := &Group{ID: 99, Name: "own", ModelPricing: nil}
	resolved := r.Resolve(context.Background(), PricingInput{
		Model: "glm-5.3-flash",
		Group: ownGroup,
	})

	if resolved.Source == PricingSourceGroup {
		t.Fatal("有分组的 Key 不应命中其它分组的合并定价")
	}
	if lister.calls != 0 {
		t.Errorf("有分组时不应查询活跃分组，calls = %d", lister.calls)
	}
}

// 分组查询失败时 fail-open 到内置价，不能 panic，也不能把请求卡死。
func TestResolve_UngroupedKeySurvivesGroupListFailure(t *testing.T) {
	lister := &stubPricingGroupLister{err: errors.New("db down")}
	r := newResolverWithGroups(lister)

	resolved := r.Resolve(context.Background(), PricingInput{Model: "glm-5.3-flash"})

	if resolved == nil {
		t.Fatal("Resolve 返回 nil，应回落内置价")
	}
	if resolved.Source == PricingSourceGroup {
		t.Fatal("分组查询失败时不应命中手工定价")
	}
}

// 未注入分组来源时保持历史行为：无分组 Key 走内置价。
func TestResolve_UngroupedKeyWithoutListerKeepsBuiltinPricing(t *testing.T) {
	r := NewModelPricingResolver(&ChannelService{}, newTestBillingServiceForResolver())

	resolved := r.Resolve(context.Background(), PricingInput{Model: "glm-5.3-flash"})

	if resolved.Source == PricingSourceGroup {
		t.Fatal("未注入分组来源时不应命中手工定价")
	}
}

// 同一模型被多个分组配置时，按 ListActive 顺序取首个命中 —— 顺序必须稳定可预期。
func TestResolve_MergedPricingOrderIsDeterministic(t *testing.T) {
	first := Group{
		ID: 2, Name: "first",
		ModelPricing: []ChannelModelPricing{
			{Models: []string{"glm-5.3-flash"}, InputPrice: floatPtr(0.8e-6)},
		},
	}
	second := Group{
		ID: 8, Name: "second",
		ModelPricing: []ChannelModelPricing{
			{Models: []string{"glm-5.3-flash"}, InputPrice: floatPtr(9.9e-6)},
		},
	}

	lister := &stubPricingGroupLister{groups: []Group{first, second}}
	r := newResolverWithGroups(lister)

	resolved := r.Resolve(context.Background(), PricingInput{Model: "glm-5.3-flash"})

	if got := resolved.BasePricing.InputPricePerToken; got != 0.8e-6 {
		t.Errorf("InputPricePerToken = %v, want %v（应取列表首个分组）", got, 0.8e-6)
	}
}

// 合并结果按 TTL 缓存，不能每个请求都全表扫描分组。
func TestResolve_MergedPricingIsCached(t *testing.T) {
	lister := &stubPricingGroupLister{groups: []Group{llmGroupWithManualPrices()}}
	r := newResolverWithGroups(lister)

	for i := 0; i < 5; i++ {
		r.Resolve(context.Background(), PricingInput{Model: "glm-5.3-flash"})
	}

	if lister.calls != 1 {
		t.Errorf("ListActive 调用 %d 次，want 1（应命中缓存）", lister.calls)
	}
}

// 缓存为空结果 —— 否则无手工定价的部署每个请求都要打一次 DB。
func TestResolve_EmptyMergedPricingIsCached(t *testing.T) {
	lister := &stubPricingGroupLister{groups: []Group{{ID: 1, Name: "no-pricing"}}}
	r := newResolverWithGroups(lister)

	for i := 0; i < 5; i++ {
		r.Resolve(context.Background(), PricingInput{Model: "glm-5.3-flash"})
	}

	if lister.calls != 1 {
		t.Errorf("ListActive 调用 %d 次，want 1（空结果也应缓存）", lister.calls)
	}
}

// 查询失败不写缓存：一次瞬时故障不该把「无手工定价」固定住。
func TestResolve_GroupListFailureIsNotCached(t *testing.T) {
	lister := &stubPricingGroupLister{err: errors.New("db down")}
	r := newResolverWithGroups(lister)

	r.Resolve(context.Background(), PricingInput{Model: "glm-5.3-flash"})
	r.Resolve(context.Background(), PricingInput{Model: "glm-5.3-flash"})

	if lister.calls != 2 {
		t.Errorf("ListActive 调用 %d 次，want 2（失败不应缓存）", lister.calls)
	}
}

func TestMergeActiveGroupModelPricing_SkipsNilAndEmpty(t *testing.T) {
	if got := MergeActiveGroupModelPricing(nil); got != nil {
		t.Errorf("空输入应返回 nil，got %v", got)
	}
	groups := []*Group{nil, {ID: 1}, nil, {ID: 2, ModelPricing: []ChannelModelPricing{{Models: []string{"m"}}}}}
	got := MergeActiveGroupModelPricing(groups)
	if len(got) != 1 {
		t.Fatalf("合并条目数 = %d, want 1", len(got))
	}
}

func TestBuildMergedPricingGroup_EmptyReturnsNil(t *testing.T) {
	if got := BuildMergedPricingGroup([]*Group{{ID: 1}}); got != nil {
		t.Errorf("无手工定价时应返回 nil，got %+v", got)
	}
}

// 合并必须原样保留入参顺序：展示侧与计费侧都依赖「首个命中即生效」这一顺序契约，
// 任一侧另立排序都会让展示价与扣费价分叉。
func TestMergeActiveGroupModelPricing_PreservesInputOrder(t *testing.T) {
	first := Group{ID: 8, ModelPricing: []ChannelModelPricing{{Models: []string{"m"}, InputPrice: floatPtr(1e-6)}}}
	second := Group{ID: 2, ModelPricing: []ChannelModelPricing{{Models: []string{"m"}, InputPrice: floatPtr(9e-6)}}}

	got := MergeActiveGroupModelPricing([]*Group{&first, &second})
	require.Len(t, got, 2)
	require.Equal(t, 1e-6, *got[0].InputPrice, "合并结果应按入参顺序排列，而不是按分组 ID 重排")
	require.Equal(t, 9e-6, *got[1].InputPrice)
}

// 伪分组的倍率固定 1.0、长上下文计费开启 —— 与模型广场统一白名单分组口径一致。
func TestBuildMergedPricingGroup_Shape(t *testing.T) {
	group := llmGroupWithManualPrices()
	got := BuildMergedPricingGroup([]*Group{&group})
	if got == nil {
		t.Fatal("应构造出伪分组")
	}
	if got.ID != 0 {
		t.Errorf("ID = %d, want 0", got.ID)
	}
	if got.RateMultiplier != 1.0 {
		t.Errorf("RateMultiplier = %v, want 1.0", got.RateMultiplier)
	}
	if !got.LongContextPricingEnabled {
		t.Error("LongContextPricingEnabled 应为 true")
	}
	if len(got.ModelPricing) != 2 {
		t.Errorf("ModelPricing 条目数 = %d, want 2", len(got.ModelPricing))
	}
}

// ---------------------------------------------------------------------------
// 计费链路穿透：金额级断言
// ---------------------------------------------------------------------------

// 端到端：无分组 Key 的 token 扣费必须按手工分组单价出账。
// 覆盖生产同一条链路：GatewayService.calculateTokenCost → resolveChannelPricing
// （无分组不再短路）→ resolveChannelPricing 命中手工价 → CalculateTokenCostForRequest。
func TestGatewayCalculateTokenCost_UngroupedKeyBillsManualGroupPrice(t *testing.T) {
	_, _, gateway := ungroupedBillingEnv(t)
	apiKey := &APIKey{ID: 27} // 无分组 Key：Group 与 GroupID 均为空

	cost := gateway.calculateTokenCost(
		context.Background(),
		&ForwardResult{Usage: ClaudeUsage{InputTokens: 35, OutputTokens: 16}},
		apiKey, "deepseek-v4-flash", 1, time.Time{},
	)

	require.InDelta(t, 35*0.2e-6, cost.InputCost, 1e-12, "输入应按手工价 0.2e-6 出账")
	require.InDelta(t, 16*0.8e-6, cost.OutputCost, 1e-12, "输出应按手工价 0.8e-6 出账")
}

// 同上，覆盖线上另一条记录所用的 glm-5.3-flash（手工价 0.8e-6 / 2.8e-6）。
func TestGatewayCalculateTokenCost_UngroupedKeyGLMFlashBillsManualPrice(t *testing.T) {
	_, _, gateway := ungroupedBillingEnv(t)

	cost := gateway.calculateTokenCost(
		context.Background(),
		&ForwardResult{Usage: ClaudeUsage{InputTokens: 17, OutputTokens: 16}},
		&APIKey{ID: 27}, "glm-5.3-flash", 1, time.Time{},
	)

	require.InDelta(t, 17*0.8e-6, cost.InputCost, 1e-12)
	require.InDelta(t, 16*2.8e-6, cost.OutputCost, 1e-12)
}

// 未配手工价的模型仍应照旧回落内置目录价 —— 修复不能把无手工条目的模型算成 0。
func TestGatewayCalculateTokenCost_UngroupedKeyFallsBackToBuiltin(t *testing.T) {
	_, _, gateway := ungroupedBillingEnv(t)

	cost := gateway.calculateTokenCost(
		context.Background(),
		&ForwardResult{Usage: ClaudeUsage{InputTokens: 1000, OutputTokens: 100}},
		&APIKey{ID: 27}, "minimax-m2", 1, time.Time{},
	)

	require.InDelta(t, 1000*2e-6, cost.InputCost, 1e-12, "应回落目录内置价")
	require.InDelta(t, 100*8e-6, cost.OutputCost, 1e-12)
}

// 有分组 Key 仍然只认自己分组的手工价，合并定价不得串味（分组隔离）。
func TestGatewayCalculateTokenCost_GroupedKeyKeepsOwnPrice(t *testing.T) {
	_, _, gateway := ungroupedBillingEnv(t)

	own := &Group{
		ID: 12, Name: "own", Platform: "deepseek", RateMultiplier: 1,
		ModelPricing: []ChannelModelPricing{{
			Models: []string{"deepseek-v4-flash"}, InputPrice: floatPtr(0.5e-6), OutputPrice: floatPtr(2e-6),
		}},
	}
	gid := own.ID
	apiKey := &APIKey{ID: 12, Group: own, GroupID: &gid}

	cost := gateway.calculateTokenCost(
		context.Background(),
		&ForwardResult{Usage: ClaudeUsage{InputTokens: 100, OutputTokens: 10}},
		apiKey, "deepseek-v4-flash", 1, time.Time{},
	)

	require.InDelta(t, 100*0.5e-6, cost.InputCost, 1e-12, "分组 Key 应用自己分组的价")
	require.InDelta(t, 10*2e-6, cost.OutputCost, 1e-12)
}

// resolveChannelPricing 不再对无分组 Key 短路：命中手工价时返回非 nil，
// 未命中或 apiKey 为空时仍返回 nil（保持原语义）。
func TestResolveChannelPricing_UngroupedKeySeesManualPricing(t *testing.T) {
	_, _, gateway := ungroupedBillingEnv(t)
	ctx := context.Background()

	require.NotNil(t, gateway.resolveChannelPricing(ctx, "deepseek-v4-flash", &APIKey{ID: 27}),
		"无分组 Key 命中手工价时必须返回定价，而不是被 apiKey.Group == nil 短路")
	require.Nil(t, gateway.resolveChannelPricing(ctx, "minimax-m2", &APIKey{ID: 27}),
		"未配手工价的模型不应被视为有显式定价")
	require.Nil(t, gateway.resolveChannelPricing(ctx, "deepseek-v4-flash", nil))
}

// OpenAI 网关的 token 路径同样穿透：无分组 Key 命中手工价时按手工价出账。
func TestOpenAICalculateTokenCost_UngroupedKeyBillsManualGroupPrice(t *testing.T) {
	bs, resolver, _ := ungroupedBillingEnv(t)
	svc := &OpenAIGatewayService{billingService: bs, resolver: resolver}

	cost, err := svc.calculateOpenAIRecordUsageTokenCost(
		context.Background(),
		&APIKey{ID: 27},
		"glm-5.3-flash",
		1,
		time.Time{},
		UsageTokens{InputTokens: 17, OutputTokens: 16},
		"", "", nil, "",
	)

	require.NoError(t, err)
	require.InDelta(t, 17*0.8e-6, cost.InputCost, 1e-12)
	require.InDelta(t, 16*2.8e-6, cost.OutputCost, 1e-12)
}

// ---------------------------------------------------------------------------
// 入参构造器
// ---------------------------------------------------------------------------

// pricingGroupFields 对无分组 Key 必须返回两个空值，调用方据此不会误解引用。
func TestPricingGroupFields_HandlesUngroupedKey(t *testing.T) {
	gid, group := pricingGroupFields(nil)
	require.Nil(t, gid)
	require.Nil(t, group)

	gid, group = pricingGroupFields(&APIKey{ID: 27})
	require.Nil(t, gid, "无分组 Key 不应带出 GroupID")
	require.Nil(t, group)

	own := &Group{ID: 5}
	gid, group = pricingGroupFields(&APIKey{ID: 5, Group: own})
	require.NotNil(t, gid)
	require.Equal(t, int64(5), *gid)
	require.Same(t, own, group)
}

// pricingInputForAPIKey：有分组带 GroupID + Group，无分组两者皆空（交给合并手工价兜底）。
func TestPricingInputForAPIKey_GroupedAndUngrouped(t *testing.T) {
	own := &Group{ID: 7}
	input := pricingInputForAPIKey(&APIKey{ID: 7, Group: own}, "m")
	require.Equal(t, "m", input.Model)
	require.NotNil(t, input.GroupID)
	require.Equal(t, int64(7), *input.GroupID)
	require.Same(t, own, input.Group)

	ungrouped := pricingInputForAPIKey(&APIKey{ID: 27}, "m")
	require.Nil(t, ungrouped.GroupID, "无分组 Key 的 GroupID 必须为空，否则会去查不存在的渠道定价")
	require.Nil(t, ungrouped.Group)
}
