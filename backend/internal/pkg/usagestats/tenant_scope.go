package usagestats

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// scopedUserIDsKey 租户可见用户集合在 context 中的键。
//
// 为什么不走函数参数：这些聚合查询（趋势/模型/分组/统计/利润/排行）分散在多个
// repository 文件与多层 service 包装里，逐个加 `userIDs []int64` 参数要改几十处签名；
// 仓库里已有同型先例（mixins.SkipSoftDelete(ctx) 也是用 context 传行为）。
//
// 🔴 隔离语义：**只有在 context 里显式注入了集合才隔离**；未注入 = 平台视角（不隔离）。
// 注入点唯一：server/middleware 的 AgentTenantScopeGuard（白名单端点才注入）。
type scopedUserIDsKey struct{}

// WithScopedUserIDs 把"可见用户集合"放进 context（代理商租户边界）。
func WithScopedUserIDs(ctx context.Context, ids []int64) context.Context {
	cp := make([]int64, len(ids))
	copy(cp, ids)
	return context.WithValue(ctx, scopedUserIDsKey{}, cp)
}

// ScopedUserIDsFromContext 取租户可见用户集合。第二个返回值为 false 表示**未隔离**（平台视角）。
// 注意：已注入但集合为空（代理商无子用户）时返回 (空切片, true) —— 调用方必须按"什么都看不到"处理。
func ScopedUserIDsFromContext(ctx context.Context) ([]int64, bool) {
	if ctx == nil {
		return nil, false
	}
	v := ctx.Value(scopedUserIDsKey{})
	if v == nil {
		return nil, false
	}
	ids, ok := v.([]int64)
	if !ok {
		return nil, false
	}
	return ids, true
}

// ScopeHash 返回集合的稳定指纹（升序去重后 sha256 前 12 位 hex），用于**缓存 key**。
//
// 🔴 承重墙：任何按 filters 组 key 的缓存（仪表盘 snapshot 及其子查询缓存）都必须把本值并入 key，
// 否则不同租户会命中同一份缓存 ⇒ 直接串数据。未隔离时返回 ""（平台键，保持既有行为）。
func ScopeHash(ids []int64) string {
	if ids == nil {
		return ""
	}
	uniq := make([]int64, 0, len(ids))
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		uniq = append(uniq, id)
	}
	sort.Slice(uniq, func(i, j int) bool { return uniq[i] < uniq[j] })
	var b strings.Builder
	for _, id := range uniq {
		b.WriteString(strconv.FormatInt(id, 10))
		b.WriteByte(',')
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:6])
}

// ScopedUserIDsClause 生成 SQL 片段与参数追加器。
//
// 用法（调用方把它拼进 WHERE，并把返回的参数追加到参数切片末尾）：
//
//	cond, args := usagestats.ScopedUserIDsClause(ctx, "l.user_id", existingArgs)
//	// cond 形如 ` AND l.user_id = ANY($7::bigint[])`（未隔离时为空串）
//
// 🔴 占位符编号 = len(existingArgs)+1，所以调用方必须把返回的参数**追加到末尾**，
// 且该条件是 SQL 里编号最大的占位符（拼在 WHERE 末尾即满足）。
// 数组用 `{1,2}` 字面量 + `::bigint[]` 转换（与 repository 既有约定一致，避免驱动差异）。
// 已注入但集合为空 ⇒ 返回恒假条件（` AND FALSE`），保证"什么都看不到"而不是"看到全部"。
func ScopedUserIDsClause(ctx context.Context, column string, existingArgs []any) (string, []any) {
	cond, args := ScopedUserIDsCondition(ctx, column, existingArgs)
	if cond == "" {
		return "", args
	}
	return " AND " + cond, args
}

// ScopedUserIDsCondition 同上，但返回**不带 AND 前缀**的裸条件，
// 供 `conditions []string` + buildWhere 风格（usage_log 列表查询）使用。空串 = 未隔离。
func ScopedUserIDsCondition(ctx context.Context, column string, existingArgs []any) (string, []any) {
	ids, scoped := ScopedUserIDsFromContext(ctx)
	if !scoped {
		return "", existingArgs
	}
	if len(ids) == 0 {
		return "FALSE", existingArgs
	}
	n := len(existingArgs) + 1
	return fmt.Sprintf("%s = ANY($%d::bigint[])", column, n),
		append(existingArgs, bigintArrayLiteral(ids))
}

// BigintArrayLiteral 生成 `{1,2,3}` 形式的 PG 数组字面量（导出给 repository 复用：
// 驱动对 Go 切片参数的数组绑定行为不一致，仓库既有约定是传字面量 + ::bigint[] 转换）。
func BigintArrayLiteral(ids []int64) string { return bigintArrayLiteral(ids) }

// bigintArrayLiteral 生成 `{1,2,3}` 形式的 PG 数组字面量。
func bigintArrayLiteral(ids []int64) string {
	var b strings.Builder
	b.WriteByte('{')
	for i, id := range ids {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatInt(id, 10))
	}
	b.WriteByte('}')
	return b.String()
}

// ScopeHashFromContext 直接从 ctx 取租户指纹（未隔离时返回 ""，即平台视角的 key）。
// 🔴 任何按 filters 组 key 的缓存都必须把它并入 key，否则跨租户串数据。
func ScopeHashFromContext(ctx context.Context) string {
	ids, scoped := ScopedUserIDsFromContext(ctx)
	if !scoped {
		return ""
	}
	return ScopeHash(ids)
}
