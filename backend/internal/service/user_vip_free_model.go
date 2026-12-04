package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/smarttoken-foundry/stf/internal/pkg/logger"
	gocache "github.com/patrickmn/go-cache"
	"golang.org/x/sync/singleflight"
)

// ErrVipFreeModelInvalid 管理端提交的免单模型清单不合法（条数/长度超限）。
// handler 据此返回 400，其余错误按 500 处理。
var ErrVipFreeModelInvalid = errors.New("invalid vip free model list")

const (
	// vipFreeModelCacheTTL 每用户免单清单的内存缓存时长。
	//
	// 管理端保存时会主动失效（同进程），TTL 只是兜底：多副本部署时另一副本最多滞后这么久。
	vipFreeModelCacheTTL = 60 * time.Second

	// 单用户免单模型条数与单条长度上限：白名单是人工维护的小清单，
	// 设上限避免误粘贴整份价格表把热路径缓存撑大。
	vipFreeModelMaxEntries   = 100
	vipFreeModelMaxNameBytes = 128
)

// UserVipFreeModelRepository 用户 VIP 免单模型白名单仓储。
type UserVipFreeModelRepository interface {
	// ListByUserID 返回该用户配置的免单模型（存储口径：小写、去空格）。
	ListByUserID(ctx context.Context, userID int64) ([]string, error)
	// ReplaceForUser 用给定清单整份覆盖该用户的免单模型。
	ReplaceForUser(ctx context.Context, userID int64, models []string) error
	// DeleteByUserID 删除该用户的全部免单模型。
	DeleteByUserID(ctx context.Context, userID int64) error
	// ListCandidateModels 返回平台在架的全部模型名（管理端勾选候选）。
	ListCandidateModels(ctx context.Context) ([]string, error)
}

// vipFreeModelSet 编译后的匹配器：精确名集合 + 前缀（`xxx*`）列表。
type vipFreeModelSet struct {
	exact    map[string]struct{}
	prefixes []string
}

func (s *vipFreeModelSet) matches(model string) bool {
	if s == nil {
		return false
	}
	model = normalizeVipFreeModelName(model)
	if model == "" {
		return false
	}
	if _, ok := s.exact[model]; ok {
		return true
	}
	for _, prefix := range s.prefixes {
		if strings.HasPrefix(model, prefix) {
			return true
		}
	}
	return false
}

// normalizeVipFreeModelName 统一匹配口径：去空白 + 转小写。
//
// 模型名在链路里可能来自客户端原始请求、渠道映射后、上游响应自报，大小写与空格并不稳定；
// 免单是"给谁的哪个模型"的人工约定，按大小写敏感匹配会变成难排查的"配了不免"。
func normalizeVipFreeModelName(model string) string {
	return strings.ToLower(strings.TrimSpace(model))
}

// compileVipFreeModels 把存储的原始条目编译成匹配器。
//
// 规则：以 `*` 结尾 → 前缀通配（如 `glm-5.3*` 命中 glm-5.3 / glm-5.3-flash）；
// 其余 → 精确匹配。`*` 单独一条等价于「该用户全部模型免单」，由 IsFree 处理。
func compileVipFreeModels(models []string) *vipFreeModelSet {
	set := &vipFreeModelSet{exact: make(map[string]struct{}, len(models))}
	for _, raw := range models {
		name := normalizeVipFreeModelName(raw)
		if name == "" {
			continue
		}
		if name == "*" {
			set.prefixes = append(set.prefixes, "")
			continue
		}
		if strings.HasSuffix(name, "*") {
			prefix := strings.TrimSuffix(name, "*")
			prefix = strings.TrimSpace(prefix)
			if prefix == "" {
				set.prefixes = append(set.prefixes, "")
				continue
			}
			set.prefixes = append(set.prefixes, prefix)
			continue
		}
		set.exact[name] = struct{}{}
	}
	return set
}

// VipFreeModelService 用户 VIP 免单模型的运行时判定与管理端读写。
//
// 判定在计费热路径上（每请求一次），因此按用户缓存编译后的匹配器：
// 未配置免单的用户只多一次内存 map 查询，不触库。
type VipFreeModelService struct {
	repo  UserVipFreeModelRepository
	cache *gocache.Cache
	sf    singleflight.Group
	ttl   time.Duration
}

// NewVipFreeModelService 创建 VIP 免单模型服务
func NewVipFreeModelService(repo UserVipFreeModelRepository) *VipFreeModelService {
	return &VipFreeModelService{
		repo:  repo,
		cache: gocache.New(vipFreeModelCacheTTL, time.Minute),
		ttl:   vipFreeModelCacheTTL,
	}
}

// IsFree 判断给定模型对某用户是否免单（任一模型命中即免单）。
//
// 失败口径：仓储不可用时返回 false —— 宁可少送（用户照常付费）也不能白送。
// 这种情况下会打一条 warn，管理端保存后 60 秒内自愈。
func (s *VipFreeModelService) IsFree(ctx context.Context, userID int64, models ...string) bool {
	if s == nil || s.repo == nil || userID <= 0 || len(models) == 0 {
		return false
	}

	set := s.loadSet(ctx, userID)
	if set == nil {
		return false
	}
	for _, model := range models {
		if set.matches(model) {
			return true
		}
	}
	return false
}

func (s *VipFreeModelService) loadSet(ctx context.Context, userID int64) *vipFreeModelSet {
	key := fmt.Sprintf("vipfree:%d", userID)
	if cached, ok := s.cache.Get(key); ok {
		if set, castOK := cached.(*vipFreeModelSet); castOK {
			return set
		}
	}

	value, err, _ := s.sf.Do(key, func() (any, error) {
		if cached, ok := s.cache.Get(key); ok {
			if set, castOK := cached.(*vipFreeModelSet); castOK {
				return set, nil
			}
		}
		models, repoErr := s.repo.ListByUserID(ctx, userID)
		if repoErr != nil {
			return nil, repoErr
		}
		set := compileVipFreeModels(models)
		s.cache.Set(key, set, s.ttl)
		return set, nil
	})
	if err != nil {
		logger.LegacyPrintf("service.billing_cache", "load user vip free models failed, treat as not free: user=%d err=%v", userID, err)
		return nil
	}
	set, ok := value.(*vipFreeModelSet)
	if !ok {
		return nil
	}
	return set
}

// List 返回该用户配置的免单模型（管理端读取，直接读库，保证保存后立刻可见）。
func (s *VipFreeModelService) List(ctx context.Context, userID int64) ([]string, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("vip free model repository is not configured")
	}
	models, err := s.repo.ListByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if models == nil {
		models = []string{}
	}
	return models, nil
}

// ListCandidates 返回平台在架模型名，供管理端弹窗勾选。
//
// 不走缓存：管理端刚在渠道/分组里加完模型就想勾上，读库最直觉；
// 该接口只在打开配置弹窗时调用一次，四表并集在几十~几百行量级，代价可忽略。
func (s *VipFreeModelService) ListCandidates(ctx context.Context) ([]string, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("vip free model repository is not configured")
	}
	models, err := s.repo.ListCandidateModels(ctx)
	if err != nil {
		return nil, err
	}
	if models == nil {
		models = []string{}
	}
	return models, nil
}

// Replace 整份覆盖某用户的免单模型，并失效其运行时缓存。
func (s *VipFreeModelService) Replace(ctx context.Context, userID int64, models []string) ([]string, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("vip free model repository is not configured")
	}
	normalized, err := normalizeVipFreeModelList(models)
	if err != nil {
		return nil, err
	}
	if err := s.repo.ReplaceForUser(ctx, userID, normalized); err != nil {
		return nil, err
	}
	s.Invalidate(userID)
	return normalized, nil
}

// Invalidate 失效某用户的免单缓存（保存后调用；多副本部署时其他副本等 TTL 自然过期）。
func (s *VipFreeModelService) Invalidate(userID int64) {
	if s == nil || s.cache == nil || userID <= 0 {
		return
	}
	s.cache.Delete(fmt.Sprintf("vipfree:%d", userID))
}

// normalizeVipFreeModelList 校验并规整管理端提交的清单：去空白、转小写、去重、限条数与长度。
func normalizeVipFreeModelList(models []string) ([]string, error) {
	seen := make(map[string]struct{}, len(models))
	out := make([]string, 0, len(models))
	for _, raw := range models {
		name := normalizeVipFreeModelName(raw)
		if name == "" {
			continue
		}
		if len(name) > vipFreeModelMaxNameBytes {
			return nil, fmt.Errorf("%w: model name too long (max %d bytes): %s", ErrVipFreeModelInvalid, vipFreeModelMaxNameBytes, name)
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	if len(out) > vipFreeModelMaxEntries {
		return nil, fmt.Errorf("%w: too many models (max %d)", ErrVipFreeModelInvalid, vipFreeModelMaxEntries)
	}
	return out, nil
}
