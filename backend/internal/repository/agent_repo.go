package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/smarttoken-foundry/stf/internal/pkg/usagestats"
)

// AgentRepository 代理商（一级多租户）的读写。
//
// 刻意使用原生 SQL 而不动 ent schema：新增的三列（users.parent_agent_id /
// users.agent_invite_code / groups.owner_agent_id，见迁移 244）对既有 ent 查询完全透明
// （ent 生成的 SELECT 显式列列名，多出的列不影响），这样省掉一次全量 ent 代码生成。
//
// 三个概念（全库口径，别混）：
//   - 代理商 = users.role='agent' 的用户
//   - 子用户 = users.parent_agent_id = 代理商 id 的用户（当前只支持一级）
//   - 白名单分组 = groups.owner_agent_id = 代理商 id 的分组；其模型集合即该代理商可售模型
type AgentRepository struct {
	db *sql.DB
}

// NewAgentRepository 构造代理商仓储。
func NewAgentRepository(db *sql.DB) *AgentRepository {
	return &AgentRepository{db: db}
}

// ErrAgentNotFound 代理商不存在。
var ErrAgentNotFound = errors.New("agent not found")

// AgentSummary 代理商列表/详情行。
type AgentSummary struct {
	UserID       int64     `json:"user_id"`
	Email        string    `json:"email"`
	Username     string    `json:"username"`
	Status       string    `json:"status"`
	Balance      float64   `json:"balance"`
	InviteCode   string    `json:"invite_code"`
	SubUserCount int64     `json:"sub_user_count"`
	GroupCount   int64     `json:"group_count"`
	Tokens       int64     `json:"tokens"`
	SalesAmount  float64   `json:"sales_amount"`
	CreatedAt    time.Time `json:"created_at"`
	// AgentCostMultiplier 代理商倍率（管理员在代理商管理里设，迁移 246）。nil = 未配置（按 1 计）。
	AgentCostMultiplier *float64 `json:"agent_cost_multiplier"`
}

// AgentSubUser 代理商名下的子用户（含区间用量）。
type AgentSubUser struct {
	UserID    int64     `json:"user_id"`
	Email     string    `json:"email"`
	Username  string    `json:"username"`
	Status    string    `json:"status"`
	Balance   float64   `json:"balance"`
	Tokens    int64     `json:"tokens"`
	Cost      float64   `json:"cost"`
	CreatedAt time.Time `json:"created_at"`
}

// AgentGroupRef 代理商名下的分组 —— 代理商的"可售资产"，也是他自己的定价载体。
//
// 🔴 2026-10-10 用户最终定调（第九轮，取代第八轮"标准价即成本"）：
//
//	管理端成本价 = 标准价 × 条目的成本倍率（管理端定价卡里的「成本价」列）；
//	代理商成本价 = 管理端成本价 × **代理商倍率**（管理员在代理商管理里按代理商设一个值）；
//	用户实付（= 模型广场价）= 代理商成本价 × 代理商的销售倍率。
//
// 因此：**成本倍率与成本价都不由代理商编辑**（那是管理端的进货口径），
// 代理商唯一可编辑的是销售倍率。倍率落在 groups.agent_cost_multiplier（迁移 245 建的列，
// 第八轮曾闲置，本轮启用为「代理商倍率」），由计费侧与广场侧折算进价格：
// `total_cost` = 代理商成本价费用、`actual_cost` = 代理商成本价 × 销售倍率的费用。
//
// 模型级白名单：AllowedModels 来自 groups.model_allowlist（{enabled, models}）。
// 该列同时约束 /v1/models 列表与请求准入（middleware/group_model_allowlist.go，
// 拒绝原因 model_not_allowed），随认证快照走、分组变更自动失效缓存。
type AgentGroupRef struct {
	GroupID        int64    `json:"group_id"`
	Name           string   `json:"name"`
	Platform       string   `json:"platform"`
	Status         string   `json:"status"`
	OwnerAgentID   *int64   `json:"owner_agent_id"`
	SaleMultiplier *float64 `json:"sale_multiplier"`
	ModelCount     int64    `json:"model_count"`
	// AgentCostMultiplier 代理商倍率（管理员设，代理商只读）。nil = 未配置，按 1 计。
	AgentCostMultiplier *float64 `json:"agent_cost_multiplier"`
	AllowlistEnabled    bool     `json:"allowlist_enabled"`
	AllowedModels       []string `json:"allowed_models"`
	CandidateModels     []string `json:"candidate_models"`
	// ModelPricing 该分组当前的逐模型定价（原样透传，handler 侧解析成条目数组给前端编辑）
	ModelPricing json.RawMessage `json:"model_pricing"`
}

// agentGroupAllowlistJSON 对应 groups.model_allowlist 的 JSONB 形状。
type agentGroupAllowlistJSON struct {
	Enabled bool     `json:"enabled"`
	Models  []string `json:"models"`
}

// agentGroupPricingEntryJSON 对应 groups.model_pricing 数组元素里我们只关心的键。
type agentGroupPricingEntryJSON struct {
	Models []string `json:"models"`
}

// parseGroupModelColumns 解析 model_allowlist / model_pricing 两列 JSONB。
// 任一解析失败都按「未配置」处理（allowed=nil, enabled=false），不让脏数据打断列表。
func parseGroupModelColumns(allowlistRaw, pricingRaw []byte) (allowed []string, enabled bool, candidates []string) {
	if len(allowlistRaw) > 0 {
		var al agentGroupAllowlistJSON
		if err := json.Unmarshal(allowlistRaw, &al); err == nil {
			enabled = al.Enabled
			allowed = al.Models
		}
	}
	seen := map[string]struct{}{}
	if len(pricingRaw) > 0 {
		var entries []agentGroupPricingEntryJSON
		if err := json.Unmarshal(pricingRaw, &entries); err == nil {
			for _, e := range entries {
				for _, m := range e.Models {
					m = strings.TrimSpace(m)
					if m == "" {
						continue
					}
					if _, dup := seen[m]; dup {
						continue
					}
					seen[m] = struct{}{}
					candidates = append(candidates, m)
				}
			}
		}
	}
	return allowed, enabled, candidates
}

// AgentUserRef 可选用户（用于指派归属/提升代理商的下拉）。
type AgentUserRef struct {
	UserID   int64  `json:"user_id"`
	Email    string `json:"email"`
	Username string `json:"username"`
	Role     string `json:"role"`
	Status   string `json:"status"`
}

const agentUsageAggExpr = `COALESCE(SUM(l.input_tokens + l.output_tokens + l.cache_creation_tokens + l.cache_read_tokens), 0)`

// AgentListFilters 代理商列表的筛选 / 排序 / 分页入参。
//
// 与「用户管理」页对齐的工具栏（搜索 + 状态 + 是否已设倍率 + 列排序）都落成 SQL 条件，
// 避免前端做"只过滤当前页"的假筛选。
type AgentListFilters struct {
	Keyword string
	// Status 账号状态（"" = 不限）；取值与 users.status 一致（active / disabled）。
	Status string
	// MultiplierSet nil = 不限；true = 仅已设代理商倍率；false = 仅未设倍率。
	MultiplierSet *bool
	// Sort / Order 排序（白名单列，见 agentListSortExpr）；空值回落 id desc。
	Sort     string
	Order    string
	Page     int
	PageSize int
}

// agentListSortExpr 可排序列白名单（列名 → SQL 表达式，杜绝注入）。
//
// sub_users / groups / tokens / sales_amount 都是 SELECT 里的输出别名 —— PG 允许 ORDER BY 引用别名，
// 因此这里直接写别名，与 SELECT 保持同步（改 SELECT 别名要同步改这里）。
var agentListSortExpr = map[string]string{
	"id":                    "u.id",
	"email":                 "u.email",
	"created_at":            "u.created_at",
	"balance":               "u.balance",
	"agent_cost_multiplier": "u.agent_cost_multiplier",
	"sub_user_count":        "sub_users",
	"group_count":           "groups",
	"tokens":                "tokens",
	"sales_amount":          "sales_amount",
}

// ListAgents 代理商列表（含区间用量汇总）。
//
// 销售额口径（实算，非估算）= Σ 子用户 usage_logs.actual_cost —— 即他下面用户的**实付**，
// 计费侧按「代理商成本价 × 代理商的销售倍率」逐笔记账（代理商成本价 = 管理端成本价 × 代理商倍率，
// 折算在 model_pricing_resolver 里，全部落库真值）。
func (r *AgentRepository) ListAgents(ctx context.Context, filters AgentListFilters, start, end time.Time) ([]AgentSummary, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, errors.New("nil agent repository")
	}
	page, pageSize := filters.Page, filters.PageSize
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}

	where := "u.role = 'agent' AND u.deleted_at IS NULL"
	args := []any{}
	if kw := strings.TrimSpace(filters.Keyword); kw != "" {
		args = append(args, "%"+strings.ToLower(kw)+"%")
		where += fmt.Sprintf(" AND (lower(u.email) LIKE $%d OR lower(u.username) LIKE $%d)", len(args), len(args))
	}
	if st := strings.TrimSpace(filters.Status); st != "" {
		args = append(args, st)
		where += fmt.Sprintf(" AND u.status = $%d", len(args))
	}
	if filters.MultiplierSet != nil {
		if *filters.MultiplierSet {
			where += " AND u.agent_cost_multiplier IS NOT NULL AND u.agent_cost_multiplier > 0"
		} else {
			where += " AND (u.agent_cost_multiplier IS NULL OR u.agent_cost_multiplier <= 0)"
		}
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT count(*) FROM users u WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	orderExpr, ok := agentListSortExpr[filters.Sort]
	if !ok {
		orderExpr = "u.id"
	}
	orderDir := "DESC"
	if strings.EqualFold(filters.Order, "asc") {
		orderDir = "ASC"
	}

	listArgs := append(append([]any{}, args...), start, end, pageSize, (page-1)*pageSize)
	startIdx := len(args) + 1
	q := fmt.Sprintf(`
		SELECT u.id, u.email, coalesce(u.username,''), u.status, u.balance,
		       coalesce(u.agent_invite_code,''), u.created_at, u.agent_cost_multiplier,
		       (SELECT count(*) FROM users s WHERE s.parent_agent_id = u.id AND s.deleted_at IS NULL) AS sub_users,
		       (SELECT count(DISTINCT m.value) FROM groups g
		         LEFT JOIN LATERAL (
		           SELECT CASE WHEN coalesce((g.model_allowlist->>'enabled')::boolean, false)
		                  THEN COALESCE(g.model_allowlist->'models', '[]'::jsonb)
		                  ELSE COALESCE(g.model_pricing, '[]'::jsonb) END AS src
		         ) src ON TRUE,
		         jsonb_array_elements(src.src) m,
		         jsonb_array_elements(COALESCE(g.model_pricing, '[]'::jsonb)) pe
		         WHERE g.owner_agent_id = u.id AND g.deleted_at IS NULL
		           AND m.value = pe.value
		       ) AS groups,
		       coalesce(agg.tokens, 0) AS tokens, coalesce(agg.sales, 0) AS sales_amount
		FROM users u
		LEFT JOIN LATERAL (
			SELECT %s AS tokens,
			       COALESCE(SUM(l.actual_cost), 0) AS sales
			FROM usage_logs_stats l
			JOIN users su ON su.id = l.user_id
			LEFT JOIN groups g ON g.id = l.group_id
			WHERE su.parent_agent_id = u.id
			  AND l.created_at >= $%d AND l.created_at < $%d
		) agg ON TRUE
		WHERE %s
		ORDER BY %s %s, u.id DESC
		LIMIT $%d OFFSET $%d`,
		agentUsageAggExpr, startIdx, startIdx+1, where, orderExpr, orderDir, startIdx+2, startIdx+3)

	rows, err := r.db.QueryContext(ctx, q, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]AgentSummary, 0, pageSize)
	for rows.Next() {
		var a AgentSummary
		if err := rows.Scan(&a.UserID, &a.Email, &a.Username, &a.Status, &a.Balance,
			&a.InviteCode, &a.CreatedAt, &a.AgentCostMultiplier, &a.SubUserCount, &a.GroupCount, &a.Tokens, &a.SalesAmount); err != nil {
			return nil, 0, err
		}
		out = append(out, a)
	}
	return out, total, rows.Err()
}

// GetAgent 单个代理商详情行。
func (r *AgentRepository) GetAgent(ctx context.Context, agentID int64, start, end time.Time) (*AgentSummary, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	var a AgentSummary
	err := r.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT u.id, u.email, coalesce(u.username,''), u.status, u.balance,
		       coalesce(u.agent_invite_code,''), u.created_at, u.agent_cost_multiplier,
		       (SELECT count(*) FROM users s WHERE s.parent_agent_id = u.id AND s.deleted_at IS NULL),
		       (SELECT count(DISTINCT m.value) FROM groups g
		         LEFT JOIN LATERAL (
		           SELECT CASE WHEN coalesce((g.model_allowlist->>'enabled')::boolean, false)
		                  THEN COALESCE(g.model_allowlist->'models', '[]'::jsonb)
		                  ELSE COALESCE(g.model_pricing, '[]'::jsonb) END AS src
		         ) src ON TRUE,
		         jsonb_array_elements(src.src) m,
		         jsonb_array_elements(COALESCE(g.model_pricing, '[]'::jsonb)) pe
		         WHERE g.owner_agent_id = u.id AND g.deleted_at IS NULL
		           AND m.value = pe.value
		       ) AS groups,
		       coalesce(agg.tokens, 0), coalesce(agg.sales, 0)
		FROM users u
		LEFT JOIN LATERAL (
			SELECT %s AS tokens,
			       COALESCE(SUM(l.actual_cost), 0) AS sales
			FROM usage_logs_stats l
			JOIN users su ON su.id = l.user_id
			LEFT JOIN groups g ON g.id = l.group_id
			WHERE su.parent_agent_id = u.id AND l.created_at >= $2 AND l.created_at < $3
		) agg ON TRUE
		WHERE u.id = $1 AND u.role = 'agent' AND u.deleted_at IS NULL`, agentUsageAggExpr),
		agentID, start, end).Scan(&a.UserID, &a.Email, &a.Username, &a.Status, &a.Balance,
		&a.InviteCode, &a.CreatedAt, &a.AgentCostMultiplier, &a.SubUserCount, &a.GroupCount, &a.Tokens, &a.SalesAmount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAgentNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// PromoteToAgent 把既有用户提升为代理商（幂等：已是代理商则只保证邀请码存在）。
// 返回最终生效的邀请码。
func (r *AgentRepository) PromoteToAgent(ctx context.Context, userID int64, inviteCode string) (string, error) {
	if r == nil || r.db == nil {
		return "", errors.New("nil agent repository")
	}
	var current sql.NullString
	err := r.db.QueryRowContext(ctx,
		"SELECT agent_invite_code FROM users WHERE id = $1 AND deleted_at IS NULL", userID).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrAgentNotFound
	}
	if err != nil {
		return "", err
	}
	code := current.String
	if code == "" {
		code = inviteCode
	}
	// 代理商编号（迁移 248）：DL01、DL02… 顺延发号；已是代理商但没编号的（历史行 / 回填遗漏）补一个。
	// COALESCE 是惰性的：已有编号时不会消耗序列值。
	if _, err = r.db.ExecContext(ctx, `
		UPDATE users SET
			role = 'agent',
			agent_invite_code = $2,
			agent_code = COALESCE(agent_code, 'DL' || lpad(nextval('agent_code_seq')::text, 2, '0')),
			updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL`, userID, code); err != nil {
		return "", err
	}
	return code, nil
}

// ListSubUserAgentCodes 批量取「子用户 id → 其所属代理商的编号」。
//
// 供管理端使用记录在用一页数据里补 `#DLxx` 标记（一次查询覆盖整页，避免逐行取）。
// 无归属的用户、代理商没有编号的，都不会出现在返回 map 里（调用方按缺省不显示）。
func (r *AgentRepository) ListSubUserAgentCodes(ctx context.Context, userIDs []int64) (map[int64]string, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	out := make(map[int64]string, len(userIDs))
	if len(userIDs) == 0 {
		return out, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT u.id, a.agent_code
		FROM users u
		JOIN users a ON a.id = u.parent_agent_id
		WHERE u.id = ANY($1)
		  AND a.agent_code IS NOT NULL
		  AND a.role = 'agent'
		  AND a.deleted_at IS NULL`, pq.Array(userIDs))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			uid  int64
			code string
		)
		if err := rows.Scan(&uid, &code); err != nil {
			return nil, err
		}
		out[uid] = code
	}
	return out, rows.Err()
}

// DemoteAgent 取消代理商身份：降回普通用户，并解除其分组归属与子用户归属。
// 事务内完成，避免出现「用户已不是代理商、但分组还挂在它名下」的悬挂状态。
func (r *AgentRepository) DemoteAgent(ctx context.Context, agentID int64) error {
	if r == nil || r.db == nil {
		return errors.New("nil agent repository")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"UPDATE groups SET owner_agent_id = NULL, updated_at = NOW() WHERE owner_agent_id = $1", agentID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		"UPDATE users SET parent_agent_id = NULL, updated_at = NOW() WHERE parent_agent_id = $1", agentID); err != nil {
		return err
	}
	// 撤销即清号：与 agent_invite_code 同一语义（编号是"代理商身份"的标识）。
	// 号码**不回收**（序列只增），所以历史记录里的 #DLxx 不会指到别人身上。
	res, err := tx.ExecContext(ctx,
		`UPDATE users SET role = 'user', agent_invite_code = NULL, agent_code = NULL, updated_at = NOW()
		 WHERE id = $1 AND role = 'agent' AND deleted_at IS NULL`, agentID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrAgentNotFound
	}
	return tx.Commit()
}

// ListSubUsers 代理商名下子用户（含区间用量）。
func (r *AgentRepository) ListSubUsers(ctx context.Context, agentID int64, start, end time.Time) ([]AgentSubUser, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT u.id, u.email, coalesce(u.username,''), u.status, u.balance, u.created_at,
		       coalesce(agg.tokens, 0), coalesce(agg.cost, 0)
		FROM users u
		LEFT JOIN LATERAL (
			SELECT %s AS tokens, COALESCE(SUM(l.actual_cost), 0) AS cost
			FROM usage_logs_stats l
			WHERE l.user_id = u.id AND l.created_at >= $2 AND l.created_at < $3
		) agg ON TRUE
		WHERE u.parent_agent_id = $1 AND u.deleted_at IS NULL
		ORDER BY u.id DESC`, agentUsageAggExpr), agentID, start, end)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]AgentSubUser, 0, 16)
	for rows.Next() {
		var s AgentSubUser
		if err := rows.Scan(&s.UserID, &s.Email, &s.Username, &s.Status, &s.Balance, &s.CreatedAt,
			&s.Tokens, &s.Cost); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SearchUsers 按关键词检索用户（供管理员指派归属 / 提升代理商时选人）。
// scope: "all" 全部非管理员用户；"unassigned" 仅平台直属（parent_agent_id IS NULL）。
// ListSubUserIDs 代理商名下子用户的 ID 集合 —— **租户隔离的可见用户集**。
//
// admin 白名单端点（用户列表/详情/批量用量…）对代理商做隔离时，统一以这个集合为边界：
// 过滤走 `users.id IN (...)`，集合为空 ⇒ 一律返回空，绝不回落到全量。
func (r *AgentRepository) ListSubUserIDs(ctx context.Context, agentID int64) ([]int64, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id FROM users
		WHERE parent_agent_id = $1 AND deleted_at IS NULL
		ORDER BY id`, agentID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]int64, 0, 16)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ViewerAgentGroups 返回该**观看者**可见代理链的「分组 → 代理商倍率」映射。
// 可见 = 观看者是分组 owner（代理商本人），或 owner 的子用户（parent_agent_id 指向 owner）。
// 模型广场按观看者身份分叉伪分组价格时用（0.2.99）；观看者与任何代理分组无关时返回空 map。
func (r *AgentRepository) ViewerAgentGroups(ctx context.Context, userID int64) (map[int64]float64, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT g.id, u.agent_cost_multiplier
		FROM groups g
		JOIN users u ON u.id = g.owner_agent_id
		LEFT JOIN users viewer ON viewer.id = $1
		WHERE g.deleted_at IS NULL
		  AND u.deleted_at IS NULL
		  AND u.role = 'agent'
		  AND u.agent_cost_multiplier IS NOT NULL
		  AND u.agent_cost_multiplier > 0
		  AND (g.owner_agent_id = $1
		       OR (viewer.parent_agent_id = g.owner_agent_id))`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make(map[int64]float64, 8)
	for rows.Next() {
		var gid int64
		var mult float64
		if err := rows.Scan(&gid, &mult); err != nil {
			return nil, err
		}
		out[gid] = mult
	}
	return out, rows.Err()
}

// IsSubUser 判断目标用户是否归属该代理商（归属 = parent_agent_id = agentID）。
// 用于 admin 白名单写操作的属主校验（改状态/删除等，只能动自己的子用户）。
func (r *AgentRepository) IsSubUser(ctx context.Context, agentID, userID int64) (bool, error) {
	if r == nil || r.db == nil {
		return false, errors.New("nil agent repository")
	}
	var n int
	if err := r.db.QueryRowContext(ctx, `
		SELECT count(*) FROM users
		WHERE id = $2 AND parent_agent_id = $1 AND deleted_at IS NULL`,
		agentID, userID).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// BindAgentToUser 创建子用户后立即归属到代理商（与 adminService.CreateUser 的 ent 写入解耦：
// parent_agent_id 是迁移 244 加的原生列，ent schema 未收录，故用原生 SQL 一次性写入）。
func (r *AgentRepository) BindAgentToUser(ctx context.Context, agentID, userID int64) error {
	if r == nil || r.db == nil {
		return errors.New("nil agent repository")
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE users SET parent_agent_id = $2, updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL AND parent_agent_id IS NULL`,
		userID, agentID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("user %d not found or already attributed", userID)
	}
	return nil
}

func (r *AgentRepository) SearchUsers(ctx context.Context, keyword, scope string, limit int) ([]AgentUserRef, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	if limit < 1 || limit > 100 {
		limit = 30
	}
	where := "u.deleted_at IS NULL AND u.role IN ('user','agent')"
	args := []any{}
	if scope == "unassigned" {
		where += " AND u.parent_agent_id IS NULL AND u.role = 'user'"
	}
	if kw := strings.TrimSpace(keyword); kw != "" {
		args = append(args, "%"+strings.ToLower(kw)+"%")
		where += fmt.Sprintf(" AND (lower(u.email) LIKE $%d OR lower(u.username) LIKE $%d)", len(args), len(args))
	}
	args = append(args, limit)
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(
		"SELECT u.id, u.email, coalesce(u.username,''), u.role, u.status FROM users u WHERE %s ORDER BY u.id DESC LIMIT $%d",
		where, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]AgentUserRef, 0, limit)
	for rows.Next() {
		var u AgentUserRef
		if err := rows.Scan(&u.UserID, &u.Email, &u.Username, &u.Role, &u.Status); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// SetUserAgent 设置用户的归属代理商（agentID 为 nil 表示回到平台直属）。
// 只允许把普通用户挂到代理商名下；不允许把代理商自己挂到别的代理商（当前仅支持一级）。
func (r *AgentRepository) SetUserAgent(ctx context.Context, userID int64, agentID *int64) error {
	if r == nil || r.db == nil {
		return errors.New("nil agent repository")
	}
	if agentID != nil {
		var role string
		err := r.db.QueryRowContext(ctx,
			"SELECT role FROM users WHERE id = $1 AND deleted_at IS NULL", *agentID).Scan(&role)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrAgentNotFound
		}
		if err != nil {
			return err
		}
		if role != "agent" {
			return fmt.Errorf("target user %d is not an agent", *agentID)
		}
	}
	res, err := r.db.ExecContext(ctx,
		`UPDATE users SET parent_agent_id = $2, updated_at = NOW()
		 WHERE id = $1 AND role = 'user' AND deleted_at IS NULL`, userID, agentID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("user %d not found or not assignable (only role=user can be assigned)", userID)
	}
	return nil
}

// ListAgentGroups 代理商名下的白名单分组。
func (r *AgentRepository) ListAgentGroups(ctx context.Context, agentID int64) ([]AgentGroupRef, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT g.id, g.name, coalesce(g.platform,''), g.status, g.owner_agent_id,
		       g.sale_multiplier, u.agent_cost_multiplier,
		       COALESCE(jsonb_array_length(g.model_pricing), 0),
		       COALESCE(g.model_allowlist, '{}'::jsonb), COALESCE(g.model_pricing, '[]'::jsonb)
		FROM groups g
		LEFT JOIN users u ON u.id = g.owner_agent_id
		WHERE g.owner_agent_id = $1 AND g.deleted_at IS NULL
		ORDER BY g.sort_order, g.id`, agentID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]AgentGroupRef, 0, 8)
	for rows.Next() {
		var g AgentGroupRef
		var allowRaw, pricingRaw []byte
		if err := rows.Scan(&g.GroupID, &g.Name, &g.Platform, &g.Status, &g.OwnerAgentID,
			&g.SaleMultiplier, &g.AgentCostMultiplier, &g.ModelCount,
			&allowRaw, &pricingRaw); err != nil {
			return nil, err
		}
		g.AllowedModels, g.AllowlistEnabled, g.CandidateModels = parseGroupModelColumns(allowRaw, pricingRaw)
		g.ModelPricing = json.RawMessage(pricingRaw)
		out = append(out, g)
	}
	return out, rows.Err()
}

// ListAssignableGroups 可用于指派给代理商的分组（活跃、未被其他代理商占用、未软删）。
func (r *AgentRepository) ListAssignableGroups(ctx context.Context, agentID int64) ([]AgentGroupRef, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT g.id, g.name, coalesce(g.platform,''), g.status, g.owner_agent_id,
		       g.sale_multiplier, u.agent_cost_multiplier,
		       COALESCE(jsonb_array_length(g.model_pricing), 0),
		       COALESCE(g.model_allowlist, '{}'::jsonb), COALESCE(g.model_pricing, '[]'::jsonb)
		FROM groups g
		LEFT JOIN users u ON u.id = g.owner_agent_id
		WHERE g.deleted_at IS NULL
		  AND g.status = 'active'
		  AND (g.owner_agent_id IS NULL OR g.owner_agent_id = $1)
		ORDER BY g.sort_order, g.id`, agentID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]AgentGroupRef, 0, 16)
	for rows.Next() {
		var g AgentGroupRef
		var allowRaw, pricingRaw []byte
		if err := rows.Scan(&g.GroupID, &g.Name, &g.Platform, &g.Status, &g.OwnerAgentID,
			&g.SaleMultiplier, &g.AgentCostMultiplier, &g.ModelCount,
			&allowRaw, &pricingRaw); err != nil {
			return nil, err
		}
		g.AllowedModels, g.AllowlistEnabled, g.CandidateModels = parseGroupModelColumns(allowRaw, pricingRaw)
		g.ModelPricing = json.RawMessage(pricingRaw)
		out = append(out, g)
	}
	return out, rows.Err()
}

// SetAgentGroupAllowlist 设置某个代理商名下分组的**模型级白名单**。
//
// 🔴 安全校验在 SQL 里：`owner_agent_id = $1` —— 本入口永远改不到平台分组的白名单
// （否则会把平台直营用户的可用模型一起收窄）。
// 写入 shape 与既有消费方一致：{"enabled": true, "models": [...]}；models 为空 = 关闭白名单。
// 分组变更会经迁移 184 的触发器自动失效鉴权缓存，无需手工 DEL。
func (r *AgentRepository) SetAgentGroupAllowlist(ctx context.Context, agentID, groupID int64, models []string) error {
	if r == nil || r.db == nil {
		return errors.New("nil agent repository")
	}
	cleaned := make([]string, 0, len(models))
	seen := map[string]struct{}{}
	for _, m := range models {
		m = strings.TrimSpace(m)
		if m == "" {
			continue
		}
		if _, dup := seen[m]; dup {
			continue
		}
		seen[m] = struct{}{}
		cleaned = append(cleaned, m)
	}
	enabled := len(cleaned) > 0
	payload, err := json.Marshal(agentGroupAllowlistJSON{Enabled: enabled, Models: cleaned})
	if err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE groups SET model_allowlist = $3, updated_at = NOW()
		WHERE id = $2 AND owner_agent_id = $1 AND deleted_at IS NULL`,
		agentID, groupID, payload)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("group %d not found or not owned by agent %d", groupID, agentID)
	}
	return nil
}

// 代理商批量操作的动作（与「用户管理」页的批量编辑对齐）。
const (
	AgentBatchSetCostMultiplier = "cost_multiplier"
	AgentBatchSetStatus         = "status"
	AgentBatchDemote            = "demote"
)

// 代理商账号状态（与 users.status / domain.Status* 取值一致；本包不复用 domain 常量以免加依赖）。
const (
	AgentStatusActive   = "active"
	AgentStatusDisabled = "disabled"
)

// AgentBatchMaxIDs 单次批量操作的条数上限（防止一次误点改掉全表）。
const AgentBatchMaxIDs = 200

// BatchAgents 批量操作代理商。返回实际生效的条数。
//
//	action = "cost_multiplier" → multiplier（nil / <=0 = 清除，按 1 计）
//	action = "status"          → status（users.status，仅 active / disabled）
//	action = "demote"          → 逐个复用 DemoteAgent（解绑分组 + 子用户改回平台直属 + 降为 user），
//	                             三者语义重且各带独立事务，故不合成一条 SQL。
//
// 🔴 全部动作都带 `role = 'agent'` 守卫 —— 即便误传了普通用户 id 也改不动。
func (r *AgentRepository) BatchAgents(ctx context.Context, ids []int64, action string, multiplier *float64, status string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("nil agent repository")
	}
	if len(ids) == 0 {
		return 0, errors.New("no agent selected")
	}
	if len(ids) > AgentBatchMaxIDs {
		return 0, fmt.Errorf("too many agents selected (max %d)", AgentBatchMaxIDs)
	}

	switch action {
	case AgentBatchSetCostMultiplier:
		if multiplier != nil && *multiplier < 0 {
			return 0, errors.New("cost_multiplier must be >= 0")
		}
		var value any
		if multiplier != nil && *multiplier > 0 {
			value = *multiplier
		}
		res, err := r.db.ExecContext(ctx, `
			UPDATE users SET agent_cost_multiplier = $2, updated_at = NOW()
			WHERE id = ANY($1::bigint[]) AND role = 'agent' AND deleted_at IS NULL`,
			int64Array(ids), value)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		return n, nil

	case AgentBatchSetStatus:
		if status != AgentStatusActive && status != AgentStatusDisabled {
			return 0, fmt.Errorf("invalid status %q", status)
		}
		res, err := r.db.ExecContext(ctx, `
			UPDATE users SET status = $2, updated_at = NOW()
			WHERE id = ANY($1::bigint[]) AND role = 'agent' AND deleted_at IS NULL`,
			int64Array(ids), status)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		return n, nil

	case AgentBatchDemote:
		var n int64
		for _, id := range ids {
			if err := r.DemoteAgent(ctx, id); err != nil {
				return n, err
			}
			n++
		}
		return n, nil

	default:
		return 0, fmt.Errorf("unknown batch action %q", action)
	}
}

// SetAgentCostMultiplier 管理员设置**代理商倍率**（迁移 246，按代理商一个值）。
//
//   - multiplier 传 nil 或 <= 0 = 清除配置（回到按 1 计）。
//   - 只允许作用在 role='agent' 的用户上（否则返回 error，不让本入口改到普通用户）。
func (r *AgentRepository) SetAgentCostMultiplier(ctx context.Context, agentID int64, multiplier *float64) error {
	if r == nil || r.db == nil {
		return errors.New("nil agent repository")
	}
	var value any
	if multiplier != nil && *multiplier > 0 {
		value = *multiplier
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE users SET agent_cost_multiplier = $2, updated_at = NOW()
		WHERE id = $1 AND role = 'agent' AND deleted_at IS NULL`, agentID, value)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("agent %d not found", agentID)
	}
	return nil
}

// GetAgentCostMultiplier 读代理商倍率（未配置 / 非法值一律返回 1）。
func (r *AgentRepository) GetAgentCostMultiplier(ctx context.Context, agentID int64) (float64, error) {
	if r == nil || r.db == nil {
		return 1, errors.New("nil agent repository")
	}
	var m sql.NullFloat64
	if err := r.db.QueryRowContext(ctx, `
		SELECT agent_cost_multiplier FROM users
		WHERE id = $1 AND role = 'agent' AND deleted_at IS NULL`, agentID).Scan(&m); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 1, fmt.Errorf("agent %d not found", agentID)
		}
		return 1, err
	}
	if !m.Valid || m.Float64 <= 0 {
		return 1, nil
	}
	return m.Float64, nil
}

// ListAgentGroupCostMultipliers 返回「分组 id → 代理商倍率」映射。
//
// 计费（model_pricing_resolver）与模型广场按分组折算代理商成本价时用；只含
// 「归属某代理商 + 倍率已配置（>0）」的分组 —— 平台直营分组不在结果里，
// 因此平台侧的计价链路逐分不变。
func (r *AgentRepository) ListAgentGroupCostMultipliers(ctx context.Context) (map[int64]float64, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT g.id, u.agent_cost_multiplier
		FROM groups g
		JOIN users u ON u.id = g.owner_agent_id
		WHERE g.owner_agent_id IS NOT NULL
		  AND g.deleted_at IS NULL
		  AND u.deleted_at IS NULL
		  AND u.role = 'agent'
		  AND u.agent_cost_multiplier IS NOT NULL
		  AND u.agent_cost_multiplier > 0`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make(map[int64]float64, 16)
	for rows.Next() {
		var groupID int64
		var m float64
		if err := rows.Scan(&groupID, &m); err != nil {
			return nil, err
		}
		out[groupID] = m
	}
	return out, rows.Err()
}

// SetAgentGroups 整体设置代理商的白名单分组（幂等：先解绑不在列表里的，再绑定列表内的）。
//
// 🔴 2026-10-10 用户定调：**管理员不再设任何倍率**（供货倍率整套废弃，计价先不管）。
// 本函数只做"归属关系"的绑/解绑；定价完全归代理商（他编辑自己分组的 model_pricing）。
func (r *AgentRepository) SetAgentGroups(ctx context.Context, agentID int64, groupIDs []int64) error {
	if r == nil || r.db == nil {
		return errors.New("nil agent repository")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// 先解绑：本代理商名下、但不在新列表里的分组
	if _, err := tx.ExecContext(ctx, `
		UPDATE groups SET owner_agent_id = NULL, updated_at = NOW()
		WHERE owner_agent_id = $1 AND NOT (id = ANY($2::bigint[]))`,
		agentID, int64Array(groupIDs)); err != nil {
		return err
	}

	if len(groupIDs) > 0 {
		if _, err := tx.ExecContext(ctx, `
			UPDATE groups SET owner_agent_id = $1, updated_at = NOW()
			WHERE id = ANY($2::bigint[]) AND deleted_at IS NULL
			  AND (owner_agent_id IS NULL OR owner_agent_id = $1)`,
			agentID, int64Array(groupIDs)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UpdateAgentGroupModelPricing 代理商设置**自己**分组的逐模型定价（成本倍率 + 销售倍率）。
//
// 🔴 安全校验在 SQL 里：`owner_agent_id = $1` —— 代理商永远改不到平台分组的定价。
// pricing 为 model_pricing 数组的 JSON（条目 shape 与管理员侧一致：models / billing_mode /
// input_price / output_price / cost_multiplier / sale_multiplier ...）。
// 分组变更经迁移 184 的触发器自动失效鉴权缓存，无需手工 DEL。
// GetAgentGroupModelPricing 读**代理商自己分组**的逐模型定价原文（owner 护栏）。
//
// 用途：代理商只能改销售倍率，其余字段（标准价等）必须以库里管理员配置的为准 ⇒
// handler 先读原文、只覆盖 sale_multiplier、再整体写回。
func (r *AgentRepository) GetAgentGroupModelPricing(ctx context.Context, agentID, groupID int64) (json.RawMessage, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	var raw []byte
	if err := r.db.QueryRowContext(ctx, `
		SELECT COALESCE(model_pricing, '[]'::jsonb)
		FROM groups
		WHERE id = $2 AND owner_agent_id = $1 AND deleted_at IS NULL`,
		agentID, groupID).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("group %d not found or not owned by agent %d", groupID, agentID)
		}
		return nil, err
	}
	return json.RawMessage(raw), nil
}

func (r *AgentRepository) UpdateAgentGroupModelPricing(ctx context.Context, agentID, groupID int64, pricing json.RawMessage) error {
	if r == nil || r.db == nil {
		return errors.New("nil agent repository")
	}
	if len(pricing) == 0 {
		return errors.New("empty model pricing")
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE groups SET model_pricing = $3, updated_at = NOW()
		WHERE id = $2 AND owner_agent_id = $1 AND deleted_at IS NULL`,
		agentID, groupID, []byte(pricing))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("group %d not found or not owned by agent %d", groupID, agentID)
	}
	return nil
}

// Overview 代理商自身控制台的概览数字。
type AgentOverview struct {
	AgentID      int64   `json:"agent_id"`
	Email        string  `json:"email"`
	InviteCode   string  `json:"invite_code"`
	SubUserCount int64   `json:"sub_user_count"`
	GroupCount   int64   `json:"group_count"`
	Tokens       int64   `json:"tokens"`
	SalesAmount  float64 `json:"sales_amount"`
	RequestCount int64   `json:"request_count"`
}

// GetOverview 代理商概览（区间用量）。
func (r *AgentRepository) GetOverview(ctx context.Context, agentID int64, start, end time.Time) (*AgentOverview, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	var o AgentOverview
	err := r.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT u.id, u.email, coalesce(u.agent_invite_code,''),
		       (SELECT count(*) FROM users s WHERE s.parent_agent_id = u.id AND s.deleted_at IS NULL),
		       (SELECT count(*) FROM groups g WHERE g.owner_agent_id = u.id AND g.deleted_at IS NULL),
		       coalesce(agg.tokens,0), coalesce(agg.sales,0), coalesce(agg.reqs,0)
		FROM users u
		LEFT JOIN LATERAL (
			SELECT %s AS tokens,
			       COALESCE(SUM(l.actual_cost), 0) AS sales,
			       count(*) AS reqs
			FROM usage_logs_stats l
			JOIN users su ON su.id = l.user_id
			LEFT JOIN groups g ON g.id = l.group_id
			WHERE su.parent_agent_id = u.id AND l.created_at >= $2 AND l.created_at < $3
		) agg ON TRUE
		WHERE u.id = $1 AND u.role = 'agent' AND u.deleted_at IS NULL`, agentUsageAggExpr),
		agentID, start, end).Scan(&o.AgentID, &o.Email, &o.InviteCode,
		&o.SubUserCount, &o.GroupCount, &o.Tokens, &o.SalesAmount, &o.RequestCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAgentNotFound
	}
	if err != nil {
		return nil, err
	}
	return &o, nil
}

// AttachByInviteCode 按邀请码把用户归入代理商。
// 一次性写入语义：仅当该用户 parent_agent_id 仍为 NULL 时才生效（与邀请返利同款保护，
// 防止被反复改写归属）。返回归属到的代理商 id；码无效或已有归属时返回 0。
func (r *AgentRepository) AttachByInviteCode(ctx context.Context, userID int64, code string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("nil agent repository")
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return 0, nil
	}
	var agentID int64
	err := r.db.QueryRowContext(ctx,
		"SELECT id FROM users WHERE agent_invite_code = $1 AND role = 'agent' AND deleted_at IS NULL",
		code).Scan(&agentID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE users SET parent_agent_id = $2, updated_at = NOW()
		WHERE id = $1 AND parent_agent_id IS NULL AND role = 'user' AND deleted_at IS NULL`,
		userID, agentID)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, nil
	}
	return agentID, nil
}

// AgentInvitePreview 邀请码对应的代理商公开信息（注册落地页展示用，不含敏感字段）。
type AgentInvitePreview struct {
	AgentID  int64  `json:"agent_id"`
	Email    string `json:"email"`
	Username string `json:"username"`
}

// GetInvitePreview 按邀请码取代理商公开信息。
func (r *AgentRepository) GetInvitePreview(ctx context.Context, code string) (*AgentInvitePreview, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, ErrAgentNotFound
	}
	var p AgentInvitePreview
	err := r.db.QueryRowContext(ctx,
		"SELECT id, email, coalesce(username,'') FROM users WHERE agent_invite_code = $1 AND role = 'agent' AND deleted_at IS NULL",
		code).Scan(&p.AgentID, &p.Email, &p.Username)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAgentNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// ---------------------------------------------------------------------------
// 代理商后台（租户内）数据：使用记录 / 利润 / 趋势 / 模型分布 / 订单
//
// 全部以 `users.parent_agent_id = <agentID>` 为租户边界，绝不跨租户。
// ---------------------------------------------------------------------------

// AgentUsageRow 代理商后台「使用记录」一行（子用户的请求明细）。
type AgentUsageRow struct {
	ID             int64     `json:"id"`
	CreatedAt      time.Time `json:"created_at"`
	UserID         int64     `json:"user_id"`
	UserEmail      string    `json:"user_email"`
	Model          string    `json:"model"`
	RequestedModel string    `json:"requested_model"`
	InputTokens    int64     `json:"input_tokens"`
	OutputTokens   int64     `json:"output_tokens"`
	CacheCreation  int64     `json:"cache_creation_tokens"`
	CacheRead      int64     `json:"cache_read_tokens"`
	TotalTokens    int64     `json:"total_tokens"`
	TotalCost      float64   `json:"total_cost"`
	ActualCost     float64   `json:"actual_cost"`
	DurationMs     int64     `json:"duration_ms"`
}

// ListAgentUsage 代理商的用户使用记录（分页）。
func (r *AgentRepository) ListAgentUsage(ctx context.Context, agentID int64, start, end time.Time, page, pageSize int) ([]AgentUsageRow, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, errors.New("nil agent repository")
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, `
		SELECT count(*)
		FROM usage_logs_stats l JOIN users u ON u.id = l.user_id
		WHERE u.parent_agent_id = $1 AND l.created_at >= $2 AND l.created_at < $3`,
		agentID, start, end).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT l.id, l.created_at, l.user_id, coalesce(u.email,''), coalesce(l.model,''), coalesce(l.requested_model,''),
		       coalesce(l.input_tokens,0), coalesce(l.output_tokens,0),
		       coalesce(l.cache_creation_tokens,0), coalesce(l.cache_read_tokens,0),
		       coalesce(l.total_cost,0), coalesce(l.actual_cost,0), coalesce(l.duration_ms,0)
		FROM usage_logs_stats l JOIN users u ON u.id = l.user_id
		WHERE u.parent_agent_id = $1 AND l.created_at >= $2 AND l.created_at < $3
		ORDER BY l.created_at DESC
		LIMIT $4 OFFSET $5`, agentID, start, end, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]AgentUsageRow, 0, pageSize)
	for rows.Next() {
		var u AgentUsageRow
		if err := rows.Scan(&u.ID, &u.CreatedAt, &u.UserID, &u.UserEmail, &u.Model, &u.RequestedModel,
			&u.InputTokens, &u.OutputTokens, &u.CacheCreation, &u.CacheRead,
			&u.TotalCost, &u.ActualCost, &u.DurationMs); err != nil {
			return nil, 0, err
		}
		u.TotalTokens = u.InputTokens + u.OutputTokens + u.CacheCreation + u.CacheRead
		out = append(out, u)
	}
	return out, total, rows.Err()
}

// AgentProfitGroup 单个分组的收入/成本/毛利。
//
// 口径（2026-10-10 用户定调：代理商自定模型的成本价与销售价，实算非估算）：
//   - Revenue（收入）= Σ usage_logs.actual_cost —— 销售价费用（用户实付），落库真值；
//   - Cost（成本）= Σ usage_logs.total_cost —— 成本价费用，落库真值；
//     两者都来自代理商自己配的 model_pricing（成本倍率/销售倍率），由计费引擎逐笔记账，
//     毛利 = 两列相减 —— 与管理员利润看板同一条口径，零估算。
type AgentProfitGroup struct {
	GroupID      int64   `json:"group_id"`
	GroupName    string  `json:"group_name"`
	Revenue      float64 `json:"revenue"`
	Cost         float64 `json:"cost"`
	Profit       float64 `json:"profit"`
	Tokens       int64   `json:"tokens"`
	RequestCount int64   `json:"request_count"`
}

// AgentProfit 代理商利润看板。
type AgentProfit struct {
	Revenue      float64            `json:"revenue"`
	Cost         float64            `json:"cost"`
	Profit       float64            `json:"profit"`
	Margin       float64            `json:"margin"`
	Tokens       int64              `json:"tokens"`
	RequestCount int64              `json:"request_count"`
	Groups       []AgentProfitGroup `json:"groups"`
}

// GetAgentProfit 代理商区间利润（按分组拆解）。
func (r *AgentRepository) GetAgentProfit(ctx context.Context, agentID int64, start, end time.Time) (*AgentProfit, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT l.group_id, coalesce(g.name,''),
		       COALESCE(SUM(l.actual_cost),0) AS revenue,
		       COALESCE(SUM(l.total_cost),0) AS cost,
		       %s AS tokens,
		       count(*) AS reqs
		FROM usage_logs_stats l
		JOIN users u ON u.id = l.user_id
		LEFT JOIN groups g ON g.id = l.group_id
		WHERE u.parent_agent_id = $1 AND l.created_at >= $2 AND l.created_at < $3
		GROUP BY 1,2
		ORDER BY revenue DESC`, agentUsageAggExpr), agentID, start, end)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	res := &AgentProfit{Groups: make([]AgentProfitGroup, 0, 8)}
	for rows.Next() {
		var g AgentProfitGroup
		if err := rows.Scan(&g.GroupID, &g.GroupName,
			&g.Revenue, &g.Cost, &g.Tokens, &g.RequestCount); err != nil {
			return nil, err
		}
		g.Revenue = round2(g.Revenue)
		g.Cost = round2(g.Cost)
		g.Profit = round2(g.Revenue - g.Cost)
		res.Revenue += g.Revenue
		res.Cost += g.Cost
		res.Tokens += g.Tokens
		res.RequestCount += g.RequestCount
		res.Groups = append(res.Groups, g)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	res.Revenue = round2(res.Revenue)
	res.Cost = round2(res.Cost)
	res.Profit = round2(res.Revenue - res.Cost)
	if res.Revenue > 0 {
		res.Margin = round4(res.Profit / res.Revenue)
	}
	return res, nil
}

// AgentTrendPoint 代理商仪表盘的按天趋势点。
type AgentTrendPoint struct {
	Date         string  `json:"date"`
	Tokens       int64   `json:"tokens"`
	Revenue      float64 `json:"revenue"`
	RequestCount int64   `json:"request_count"`
}

// GetAgentTrend 代理商按天趋势（用于仪表盘，不引入新的图表依赖，前端用简单折线/柱）。
func (r *AgentRepository) GetAgentTrend(ctx context.Context, agentID int64, start, end time.Time) ([]AgentTrendPoint, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT to_char(date_trunc('day', l.created_at), 'YYYY-MM-DD') AS d,
		       %s AS tokens,
		       COALESCE(SUM(l.actual_cost),0) AS revenue,
		       count(*) AS reqs
		FROM usage_logs_stats l JOIN users u ON u.id = l.user_id
		WHERE u.parent_agent_id = $1 AND l.created_at >= $2 AND l.created_at < $3
		GROUP BY 1 ORDER BY 1`, agentUsageAggExpr), agentID, start, end)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]AgentTrendPoint, 0, 32)
	for rows.Next() {
		var p AgentTrendPoint
		if err := rows.Scan(&p.Date, &p.Tokens, &p.Revenue, &p.RequestCount); err != nil {
			return nil, err
		}
		p.Revenue = round2(p.Revenue)
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// 空桶补全：区间内无数据的自然日也要出现在序列里（图表 x 轴不跳日）。
	// 与 usagestats.FillTrendGaps 同一套口径（Asia/Shanghai、左闭右开）。
	labels := usagestats.DayBucketLabels(start, end)
	if len(labels) > 0 {
		byDate := make(map[string]AgentTrendPoint, len(out))
		for _, p := range out {
			byDate[p.Date] = p
		}
		filled := make([]AgentTrendPoint, 0, len(labels))
		for _, d := range labels {
			if p, ok := byDate[d]; ok {
				filled = append(filled, p)
			} else {
				filled = append(filled, AgentTrendPoint{Date: d})
			}
		}
		out = filled
	}
	return out, nil
}

// AgentModelStatRow 代理商按模型的用量分布。
type AgentModelStatRow struct {
	Model        string  `json:"model"`
	Tokens       int64   `json:"tokens"`
	Revenue      float64 `json:"revenue"`
	RequestCount int64   `json:"request_count"`
}

// GetAgentModelStats 代理商按模型聚合（用于仪表盘「模型分布」）。
func (r *AgentRepository) GetAgentModelStats(ctx context.Context, agentID int64, start, end time.Time, limit int) ([]AgentModelStatRow, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT coalesce(l.model,'') AS m, %s AS tokens,
		       COALESCE(SUM(l.actual_cost),0) AS revenue, count(*) AS reqs
		FROM usage_logs_stats l JOIN users u ON u.id = l.user_id
		WHERE u.parent_agent_id = $1 AND l.created_at >= $2 AND l.created_at < $3
		GROUP BY 1 ORDER BY tokens DESC LIMIT $4`, agentUsageAggExpr), agentID, start, end, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]AgentModelStatRow, 0, limit)
	for rows.Next() {
		var s AgentModelStatRow
		if err := rows.Scan(&s.Model, &s.Tokens, &s.Revenue, &s.RequestCount); err != nil {
			return nil, err
		}
		s.Revenue = round2(s.Revenue)
		out = append(out, s)
	}
	return out, rows.Err()
}

// AgentOrderRow 代理商后台「订单管理」一行（其子用户的支付订单）。
type AgentOrderRow struct {
	ID          int64     `json:"id"`
	CreatedAt   time.Time `json:"created_at"`
	UserID      int64     `json:"user_id"`
	UserEmail   string    `json:"user_email"`
	Amount      float64   `json:"amount"`
	PayAmount   float64   `json:"pay_amount"`
	Status      string    `json:"status"`
	PaymentType string    `json:"payment_type"`
	OutTradeNo  string    `json:"out_trade_no"`
}

// ListAgentOrders 代理商的子用户订单（分页）。
//
// ⚠️ 当前口径：只是**其子用户在平台侧的订单**。代理商自己的收款通道（钱直接进他账户）
// 尚未接入（见 STF待办清单 A14-4），所以这张表在多数情况下是空的。
func (r *AgentRepository) ListAgentOrders(ctx context.Context, agentID int64, page, pageSize int) ([]AgentOrderRow, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, errors.New("nil agent repository")
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, `
		SELECT count(*) FROM payment_orders o
		JOIN users u ON u.id = o.user_id
		WHERE u.parent_agent_id = $1`, agentID).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT o.id, o.created_at, o.user_id, coalesce(o.user_email,''),
		       coalesce(o.amount,0), coalesce(o.pay_amount,0),
		       coalesce(o.status,''), coalesce(o.payment_type,''), coalesce(o.out_trade_no,'')
		FROM payment_orders o JOIN users u ON u.id = o.user_id
		WHERE u.parent_agent_id = $1
		ORDER BY o.created_at DESC
		LIMIT $2 OFFSET $3`, agentID, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]AgentOrderRow, 0, pageSize)
	for rows.Next() {
		var o AgentOrderRow
		if err := rows.Scan(&o.ID, &o.CreatedAt, &o.UserID, &o.UserEmail, &o.Amount, &o.PayAmount,
			&o.Status, &o.PaymentType, &o.OutTradeNo); err != nil {
			return nil, 0, err
		}
		out = append(out, o)
	}
	return out, total, rows.Err()
}

// ─────────────────────────────────────────────────────────────────────────────
// 管理端「代理商维度分析」（0.2.108）
//
// 把单代理商口径（GetAgentProfit）推广到「全部代理商」，供三处复用：
//  ① 管理端仪表盘 —— 「代理商及旗下用户」板块（Summary + 按收入降序的 Agents 做 Top 排行）
//  ② 管理端利润看板 —— 「代理商利润细节」图（Agents 明细做柱状/堆叠）
//  ③ 代理商详情概览 —— 取 Agents 里对应那一行（趋势另用已有的 GetAgentTrend）
//
// 🔴 口径与 GetAgentProfit 逐字一致：revenue = Σ usage_logs.actual_cost（用户实付）、
//    cost = Σ usage_logs.total_cost（平台成本），profit = revenue − cost。
//    这样「代理商端利润看板 / 管理员利润看板 / 本接口」三处可互相对账，零估算。
// 🔴 只统计 parent_agent_id IS NOT NULL 的用量 —— 平台直客不进代理商体系口径。
// ─────────────────────────────────────────────────────────────────────────────

// AgentAnalyticsRow 单个代理商在区间内的经营指标。
type AgentAnalyticsRow struct {
	AgentID      int64   `json:"agent_id"`
	AgentCode    string  `json:"agent_code"`
	Email        string  `json:"email"`
	Username     string  `json:"username"`
	SubUserCount int64   `json:"sub_user_count"`
	ActiveUsers  int64   `json:"active_users"`
	RequestCount int64   `json:"request_count"`
	Tokens       int64   `json:"tokens"`
	Revenue      float64 `json:"revenue"`
	Cost         float64 `json:"cost"`
	Profit       float64 `json:"profit"`
	Margin       float64 `json:"margin"`
}

// AgentAnalytics 全部代理商的汇总 + 逐代理商明细。
type AgentAnalytics struct {
	AgentCount   int64               `json:"agent_count"`
	SubUserCount int64               `json:"sub_user_count"`
	ActiveUsers  int64               `json:"active_users"`
	RequestCount int64               `json:"request_count"`
	Tokens       int64               `json:"tokens"`
	Revenue      float64             `json:"revenue"`
	Cost         float64             `json:"cost"`
	Profit       float64             `json:"profit"`
	Margin       float64             `json:"margin"`
	Agents       []AgentAnalyticsRow `json:"agents"`
}

// GetAgentAnalytics 区间内所有代理商的经营汇总与明细（按收入降序）。
//
// 规模（代理商数 / 子用户数）与用量分两条查询：**零用量的代理商也必须出现在结果里**
// （否则「有多少代理商」会随用量变化而漏报），所以不能只靠 usage_logs 单表 JOIN 得出。
func (r *AgentRepository) GetAgentAnalytics(ctx context.Context, start, end time.Time) (*AgentAnalytics, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}

	byID := map[int64]*AgentAnalyticsRow{}
	order := make([]int64, 0, 8)

	// ① 规模：全部代理商 + 各自名下子用户数（含零用量代理商）
	rows, err := r.db.QueryContext(ctx, `
		SELECT a.id, COALESCE(a.agent_code,''), a.email, COALESCE(a.username,''),
		       (SELECT count(*) FROM users s WHERE s.parent_agent_id = a.id) AS sub_users
		FROM users a
		WHERE a.role = 'agent' AND a.deleted_at IS NULL
		ORDER BY a.id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var row AgentAnalyticsRow
		if err := rows.Scan(&row.AgentID, &row.AgentCode, &row.Email, &row.Username, &row.SubUserCount); err != nil {
			_ = rows.Close()
			return nil, err
		}
		byID[row.AgentID] = &row
		order = append(order, row.AgentID)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	// ② 用量 / 收入 / 成本：按所属代理商分组（只含代理商子用户的用量）
	urows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT u.parent_agent_id,
		       %s AS tokens,
		       COALESCE(SUM(l.actual_cost),0) AS revenue,
		       COALESCE(SUM(l.total_cost),0) AS cost,
		       count(*) AS reqs,
		       count(DISTINCT l.user_id) AS active_users
		FROM usage_logs_stats l
		JOIN users u ON u.id = l.user_id
		WHERE u.parent_agent_id IS NOT NULL AND l.created_at >= $1 AND l.created_at < $2
		GROUP BY 1`, agentUsageAggExpr), start, end)
	if err != nil {
		return nil, err
	}
	defer func() { _ = urows.Close() }()
	for urows.Next() {
		var agentID, tokens, reqs, active int64
		var revenue, cost float64
		if err := urows.Scan(&agentID, &tokens, &revenue, &cost, &reqs, &active); err != nil {
			return nil, err
		}
		row, ok := byID[agentID]
		if !ok {
			// 理论上不会发生（parent_agent_id 指向的账号必是 role='agent'）；
			// 真出现（例如中间态）就跳过，绝不凭用量凭空造一个代理商行。
			continue
		}
		row.Tokens = tokens
		row.Revenue = round2(revenue)
		row.Cost = round2(cost)
		row.Profit = round2(row.Revenue - row.Cost)
		if row.Revenue > 0 {
			row.Margin = round4(row.Profit / row.Revenue)
		}
		row.RequestCount = reqs
		row.ActiveUsers = active
	}
	if err := urows.Err(); err != nil {
		return nil, err
	}

	out := &AgentAnalytics{Agents: make([]AgentAnalyticsRow, 0, len(order))}
	for _, id := range order {
		row := *byID[id]
		out.Agents = append(out.Agents, row)
		out.SubUserCount += row.SubUserCount
		out.ActiveUsers += row.ActiveUsers
		out.RequestCount += row.RequestCount
		out.Tokens += row.Tokens
		out.Revenue += row.Revenue
		out.Cost += row.Cost
	}
	out.AgentCount = int64(len(order))
	out.Revenue = round2(out.Revenue)
	out.Cost = round2(out.Cost)
	out.Profit = round2(out.Revenue - out.Cost)
	if out.Revenue > 0 {
		out.Margin = round4(out.Profit / out.Revenue)
	}
	// 按收入降序（前端 Top 排行直接用前 N 条；零收入的按 id 顺序跟在后面）
	sort.SliceStable(out.Agents, func(i, j int) bool {
		return out.Agents[i].Revenue > out.Agents[j].Revenue
	})
	return out, nil
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }

// int64Array 把 Go 切片转成 lib/pq 可用的数组参数。
// 空切片也要是合法数组（否则 `= ANY(NULL)` 语义会变成全不匹配，与预期不符）。
func int64Array(ids []int64) string {
	if len(ids) == 0 {
		return "{}"
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, fmt.Sprintf("%d", id))
	}
	return "{" + strings.Join(parts, ",") + "}"
}


// ---------------------------------------------------------------------------
// 代理商账单汇总（管理员：代理商管理 → 详情 →「账单汇总」）
// ---------------------------------------------------------------------------

// TenantBillingUserRow 账单汇总的用户行；代理商本人行的 IsAgent=true。
type TenantBillingUserRow struct {
	UserID   int64   `json:"user_id"`
	Email    string  `json:"email"`
	Username string  `json:"username"`
	Role     string  `json:"role"`
	Status   string  `json:"status"`
	IsAgent  bool    `json:"is_agent"`
	Balance  float64 `json:"balance"`
	Consume  float64 `json:"consume"` // 区间内实付（actual_cost）
	Tokens   int64   `json:"tokens"`
	Requests int64   `json:"requests"`
}

// TenantBillingModelRow 账单汇总的模型行（租户 = 本人 + 名下子用户，区间内）。
type TenantBillingModelRow struct {
	Model    string  `json:"model"`
	Tokens   int64   `json:"tokens"`
	Requests int64   `json:"requests"`
	Consume  float64 `json:"consume"`
}

// TenantBillingSummary 代理商租户的汇总账单。
type TenantBillingSummary struct {
	Users         []TenantBillingUserRow  `json:"users"`
	ByModel       []TenantBillingModelRow `json:"by_model"`
	UserCount     int                     `json:"user_count"`
	TotalBalance  float64                 `json:"total_balance"`
	TotalConsume  float64                 `json:"total_consume"`
	TotalTokens   int64                   `json:"total_tokens"`
	TotalRequests int64                   `json:"total_requests"`
	// 区间账务流水（category 求和）：入账/出账/消费/冻结净额
	LedgerIncome    float64 `json:"ledger_income"`
	LedgerExpense   float64 `json:"ledger_expense"`
	LedgerConsume   float64 `json:"ledger_consume"`
	LedgerFrozenNet float64 `json:"ledger_frozen_net"`
}

// GetTenantBillingSummary 聚合「代理商本人 + 名下子用户」的账单。
//
// 口径与用户端账单一致：金额只取实付（actual_cost）；区间左闭右开
// （由调用方按北京时间自然月解析出 start/end）。代理商本人若无任何数据也保证出现在
// Users 第一行（余额兜底），便于前端稳定渲染"本人"行；用户行本人置顶、其余按消费降序。
func (r *AgentRepository) GetTenantBillingSummary(ctx context.Context, agentID int64, start, end time.Time) (*TenantBillingSummary, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}

	summary := &TenantBillingSummary{Users: make([]TenantBillingUserRow, 0, 16), ByModel: make([]TenantBillingModelRow, 0, 16)}
	userIndex := make(map[int64]int, 16) // user_id -> summary.Users 下标

	// 1) 租户用户名单（本人 + 子用户）：余额取 users.balance 现值
	rows, err := r.db.QueryContext(ctx, `
		SELECT u.id, u.email, coalesce(u.username,''), u.role, u.status, u.balance
		FROM users u
		WHERE (u.id = $1 OR u.parent_agent_id = $1) AND u.deleted_at IS NULL
		ORDER BY (u.id = $1) DESC, u.id DESC`, agentID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, 16)
	for rows.Next() {
		var u TenantBillingUserRow
		if err := rows.Scan(&u.UserID, &u.Email, &u.Username, &u.Role, &u.Status, &u.Balance); err != nil {
			_ = rows.Close()
			return nil, err
		}
		u.IsAgent = u.UserID == agentID
		userIndex[u.UserID] = len(summary.Users)
		summary.Users = append(summary.Users, u)
		ids = append(ids, u.UserID)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		// 连代理商本人都不存在（或已软删）——交给调用方按 404 处理
		return nil, nil
	}

	// 2) 区间用量：按 user × model 聚合，一次查询滚出「按用户」与「按模型」两个维度
	usageRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT l.user_id, coalesce(l.model,''), count(*), %s, COALESCE(SUM(l.actual_cost),0)
		FROM usage_logs_stats l
		WHERE l.user_id = ANY($1) AND l.created_at >= $2 AND l.created_at < $3
		GROUP BY 1, 2`, agentUsageAggExpr), pq.Array(ids), start, end)
	if err != nil {
		return nil, err
	}
	modelIndex := make(map[string]int, 16)
	for usageRows.Next() {
		var (
			userID   int64
			model    string
			requests int64
			tokens   int64
			consume  float64
		)
		if err := usageRows.Scan(&userID, &model, &requests, &tokens, &consume); err != nil {
			_ = usageRows.Close()
			return nil, err
		}
		if idx, ok := userIndex[userID]; ok {
			summary.Users[idx].Requests += requests
			summary.Users[idx].Tokens += tokens
			summary.Users[idx].Consume += consume
		}
		if mi, ok := modelIndex[model]; ok {
			summary.ByModel[mi].Requests += requests
			summary.ByModel[mi].Tokens += tokens
			summary.ByModel[mi].Consume += consume
		} else {
			modelIndex[model] = len(summary.ByModel)
			summary.ByModel = append(summary.ByModel, TenantBillingModelRow{
				Model: model, Requests: requests, Tokens: tokens, Consume: consume,
			})
		}
	}
	if err := usageRows.Close(); err != nil {
		return nil, err
	}

	// 3) 区间账务流水（入账/出账/消费/冻结净额），供汇总卡展示
	ledgerRows, err := r.db.QueryContext(ctx, `
		SELECT l.category, COALESCE(SUM(l.amount), 0)
		FROM user_balance_ledger l
		WHERE l.user_id = ANY($1) AND l.created_at >= $2 AND l.created_at < $3
		GROUP BY l.category`, pq.Array(ids), start, end)
	if err != nil {
		return nil, err
	}
	for ledgerRows.Next() {
		var (
			category string
			amount   float64
		)
		if err := ledgerRows.Scan(&category, &amount); err != nil {
			_ = ledgerRows.Close()
			return nil, err
		}
		switch category {
		case "income":
			summary.LedgerIncome = amount
		case "expense":
			summary.LedgerExpense = amount
		case "consume":
			summary.LedgerConsume = amount
		case "frozen":
			summary.LedgerFrozenNet = amount
		}
	}
	if err := ledgerRows.Close(); err != nil {
		return nil, err
	}

	// 汇总 + 排序（本人第一位保持不动；其余按消费降序、再按 id 降序）。
	// 金额保留全精度、不做 round2：与账本/用量订单口径一致，避免 0.0414 被舍成 0.04 造成
	// 「Σ用户消费 ≠ total_consume」的对账错觉；展示层（前端）自行格式化。
	summary.UserCount = len(summary.Users)
	for i := range summary.Users {
		summary.TotalBalance += summary.Users[i].Balance
		summary.TotalConsume += summary.Users[i].Consume
		summary.TotalTokens += summary.Users[i].Tokens
		summary.TotalRequests += summary.Users[i].Requests
	}
	sort.SliceStable(summary.Users, func(i, j int) bool {
		if summary.Users[i].IsAgent != summary.Users[j].IsAgent {
			return summary.Users[i].IsAgent
		}
		if summary.Users[i].Consume != summary.Users[j].Consume {
			return summary.Users[i].Consume > summary.Users[j].Consume
		}
		return summary.Users[i].UserID > summary.Users[j].UserID
	})
	sort.SliceStable(summary.ByModel, func(i, j int) bool {
		if summary.ByModel[i].Consume != summary.ByModel[j].Consume {
			return summary.ByModel[i].Consume > summary.ByModel[j].Consume
		}
		return summary.ByModel[i].Model < summary.ByModel[j].Model
	})
	return summary, nil
}
