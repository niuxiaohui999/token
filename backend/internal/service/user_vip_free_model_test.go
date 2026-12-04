package service

import (
	"context"
	"errors"
	"testing"

	"github.com/smarttoken-foundry/stf/internal/pkg/ctxkey"
)

// fakeVipFreeModelRepo 是用于单测的内存实现：可注入读取错误，并统计读库次数。
type fakeVipFreeModelRepo struct {
	models     []string
	candidates []string
	listErr    error
	reads      int
}

func (r *fakeVipFreeModelRepo) ListByUserID(_ context.Context, _ int64) ([]string, error) {
	r.reads++
	if r.listErr != nil {
		return nil, r.listErr
	}
	return r.models, nil
}

func (r *fakeVipFreeModelRepo) ReplaceForUser(_ context.Context, _ int64, models []string) error {
	r.models = models
	return nil
}

func (r *fakeVipFreeModelRepo) DeleteByUserID(_ context.Context, _ int64) error {
	r.models = nil
	return nil
}

func (r *fakeVipFreeModelRepo) ListCandidateModels(_ context.Context) ([]string, error) {
	if r.listErr != nil {
		return nil, r.listErr
	}
	return r.candidates, nil
}

// TestVipFreeModelServiceListCandidates 候选清单是管理端勾选的数据源：
// 必须原样透传仓储结果，空结果归一为 JSON 空数组而不是 null。
func TestVipFreeModelServiceListCandidates(t *testing.T) {
	repo := &fakeVipFreeModelRepo{candidates: []string{"claude-sonnet-4-5", "glm-5.3"}}
	svc := NewVipFreeModelService(repo)

	got, err := svc.ListCandidates(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 || got[0] != "claude-sonnet-4-5" || got[1] != "glm-5.3" {
		t.Fatalf("候选清单应原样透传, got %v", got)
	}

	empty, err := NewVipFreeModelService(&fakeVipFreeModelRepo{}).ListCandidates(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("空候选应返回空切片（避免序列化成 null）, got %#v", empty)
	}

	var nilSvc *VipFreeModelService
	if _, err := nilSvc.ListCandidates(context.Background()); err == nil {
		t.Fatal("nil service 应返回错误")
	}
}

func TestCompileVipFreeModelsMatching(t *testing.T) {
	set := compileVipFreeModels([]string{
		"glm-5.3",
		"Claude-Sonnet-4-5", // 大小写混合：存储前已小写，这里再验证一遍归一化
		"gpt-5.1*",
		"  ",
	})

	cases := []struct {
		model string
		want  bool
		why   string
	}{
		{"glm-5.3", true, "精确命中"},
		{"GLM-5.3", true, "大小写不敏感"},
		{" glm-5.3 ", true, "忽略首尾空格"},
		{"claude-sonnet-4-5", true, "精确命中（小写）"},
		{"gpt-5.1", true, "前缀通配命中自身"},
		{"gpt-5.1-mini", true, "前缀通配命中同族"},
		{"gpt-5.1pro", true, "前缀匹配按字符，不要求分隔符"},
		{"gpt-5.2", false, "非前缀"},
		{"glm-5", false, "不做隐式前缀匹配"},
		{"", false, "空模型名不免单"},
	}
	for _, c := range cases {
		if got := set.matches(c.model); got != c.want {
			t.Errorf("matches(%q) = %v, want %v (%s)", c.model, got, c.want, c.why)
		}
	}

	var nilSet *vipFreeModelSet
	if nilSet.matches("glm-5.3") {
		t.Error("nil set 不应命中任何模型")
	}
	if got := compileVipFreeModels([]string{"*"}).matches("any-model-at-all"); !got {
		t.Error("单独的 * 应命中全部模型")
	}
}

func TestNormalizeVipFreeModelList(t *testing.T) {
	got, err := normalizeVipFreeModelList([]string{"GLM-5.3", " glm-5.3 ", "", "GPT-5.1*"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"glm-5.3", "gpt-5.1*"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}

	long := make([]byte, vipFreeModelMaxNameBytes+1)
	for i := range long {
		long[i] = 'a'
	}
	if _, err := normalizeVipFreeModelList([]string{string(long)}); !errors.Is(err, ErrVipFreeModelInvalid) {
		t.Errorf("超长模型名应返回 ErrVipFreeModelInvalid, got %v", err)
	}

	many := make([]string, vipFreeModelMaxEntries+1)
	for i := range many {
		many[i] = "m" + string(rune('a'+i%26)) + "-" + string(rune('0'+i/26))
	}
	if _, err := normalizeVipFreeModelList(many); !errors.Is(err, ErrVipFreeModelInvalid) {
		t.Errorf("超量清单应返回 ErrVipFreeModelInvalid, got %v", err)
	}
}

func TestVipFreeModelServiceIsFree(t *testing.T) {
	repo := &fakeVipFreeModelRepo{models: []string{"glm-5.3", "gpt-5.1*"}}
	svc := NewVipFreeModelService(repo)
	ctx := context.Background()

	if !svc.IsFree(ctx, 1, "glm-5.3") {
		t.Fatal("命中的模型应免单")
	}
	// 三个候选里任一命中即免单：计费模型可能被渠道映射，原始模型名也要认。
	if !svc.IsFree(ctx, 1, "mapped-upstream-name", "gpt-5.1-mini", "") {
		t.Fatal("候选集中任一命中即应免单")
	}
	if svc.IsFree(ctx, 1, "qwen3-32b") {
		t.Fatal("未命中的模型不应免单")
	}

	// 缓存生效：上面三次调用只触库一次。
	if repo.reads != 1 {
		t.Fatalf("缓存在 60s 内应只读库一次, reads=%d", repo.reads)
	}

	// 保存后主动失效：立刻读到新清单。
	repo.models = []string{"qwen3-32b"}
	svc.Invalidate(1)
	if !svc.IsFree(ctx, 1, "qwen3-32b") {
		t.Fatal("失效后应读到新配置")
	}
	if svc.IsFree(ctx, 1, "glm-5.3") {
		t.Fatal("旧配置应已失效")
	}

	// 未配置免单的用户：缓存空集合，同样只读一次。
	empty := &fakeVipFreeModelRepo{}
	emptySvc := NewVipFreeModelService(empty)
	for i := 0; i < 3; i++ {
		if emptySvc.IsFree(ctx, 2, "glm-5.3") {
			t.Fatal("未配置的用户不应免单")
		}
	}
	if empty.reads != 1 {
		t.Fatalf("空清单也应缓存, reads=%d", empty.reads)
	}
}

func TestVipFreeModelServiceFailsClosed(t *testing.T) {
	svc := NewVipFreeModelService(&fakeVipFreeModelRepo{listErr: errors.New("db down")})
	if svc.IsFree(context.Background(), 1, "glm-5.3") {
		t.Fatal("仓储不可用时应按不免单处理（宁可少送，不能白送）")
	}

	// 未注入服务时（装配缺失）同样不免单，保持既有拦截行为。
	var nilSvc *VipFreeModelService
	if nilSvc.IsFree(context.Background(), 1, "glm-5.3") {
		t.Fatal("nil service 不应免单")
	}

	var cacheSvc *BillingCacheService
	if cacheSvc.IsVipFreeModel(context.Background(), 1, "glm-5.3") {
		t.Fatal("nil BillingCacheService 不应免单")
	}
}

// TestBillingCacheServiceIsVipFreeModelViaContext 覆盖请求前预检的取数口径：
// 只能用 ctxkey.Model，取不到就按不免单处理。
func TestBillingCacheServiceIsVipFreeModelViaContext(t *testing.T) {
	repo := &fakeVipFreeModelRepo{models: []string{"glm-5.3"}}
	svc := NewVipFreeModelService(repo)
	billing := &BillingCacheService{}
	billing.SetVipFreeModelService(svc)

	ctx := context.WithValue(context.Background(), ctxkey.Model, "glm-5.3")
	if !billing.isVipFreeRequestModel(ctx, 1) {
		t.Fatal("ctx 中带模型名时应命中免单")
	}
	if billing.isVipFreeRequestModel(context.Background(), 1) {
		t.Fatal("ctx 无模型名时按不免单处理")
	}
}
