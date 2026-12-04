package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbent "github.com/smarttoken-foundry/stf/ent"
	"github.com/smarttoken-foundry/stf/internal/service"
)

// userBalanceLedgerRepository 是用户余额流水的原生 SQL 实现。
//
// 为什么用原生 SQL 而不是 ent：见 agent_wallet_repo.go 的说明——新增表不进 ent schema
// 可以省掉一次全量代码生成，而且这里的查询全是聚合/多表 JOIN，ent 反而更绕。
//
// 为什么写操作走 clientFromContext 而不是 r.sql：余额变更发生在调用方的事务里
// （卡密兑换、促销码、计费扣费都在 tx 中），流水必须跟着同一个事务提交，
// 否则会出现「余额改了、流水没落」或「流水落了、余额回滚」的错账。
// clientFromContext 会把 context 上的 ent 事务取出来，因此 Record 天然是 tx-aware 的。
type userBalanceLedgerRepository struct {
	client *dbent.Client
	sql    *sql.DB
}

// NewUserBalanceLedgerRepository 构造余额流水仓储。
func NewUserBalanceLedgerRepository(client *dbent.Client, sqlDB *sql.DB) service.BalanceLedgerRepository {
	return &userBalanceLedgerRepository{client: client, sql: sqlDB}
}

const balanceLedgerInsertSQL = `
	INSERT INTO user_balance_ledger
		(user_id, kind, category, amount, balance_before, balance_after, frozen_after,
		 ref_type, ref_id, ref_no, note, operator_id, created_at)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, COALESCE($13::timestamptz, NOW()))
	ON CONFLICT DO NOTHING
`

// Record 写入一条余额流水。
//
// 幂等：唯一索引 (kind, ref_type, ref_id) 保证同一张单据的同一类变动只落一条，
// 重复履约/重试不会产生重复流水。
func (r *userBalanceLedgerRepository) Record(ctx context.Context, entry *service.BalanceLedgerEntry) error {
	if r == nil || r.client == nil {
		return errors.New("nil user balance ledger repository")
	}
	return insertBalanceLedgerWithExecutor(ctx, clientFromContext(ctx, r.client), entry)
}

// insertBalanceLedgerWithExecutor 用给定的 ent 执行器（可能是裸 client，也可能是
// 绑定了事务的 client）写入一条余额流水。
//
// 单独抽出来是为了让「已经持有事务执行器」的仓库（user_repo / affiliate_repo）把流水
// 写进**同一个事务**，而不必绕一层服务依赖。
func insertBalanceLedgerWithExecutor(ctx context.Context, client *dbent.Client, entry *service.BalanceLedgerEntry) error {
	if entry == nil {
		return nil
	}
	if client == nil {
		return errors.New("nil ent client for balance ledger insert")
	}
	args, ok := balanceLedgerInsertArgs(entry)
	if !ok {
		return nil
	}
	if _, err := client.ExecContext(ctx, balanceLedgerInsertSQL, args...); err != nil {
		return fmt.Errorf("insert user balance ledger: %w", err)
	}
	return nil
}

// RecordBalanceLedgerWithTx 供同包仓库在**自己的原生 SQL 事务**内写流水。
// usage_billing_repo / agent_wallet_repo 持有的是 *sql.Tx 而不是 ent 事务，
// 走这个入口才能保证「余额与流水同事务」。
func RecordBalanceLedgerWithTx(ctx context.Context, tx *sql.Tx, entry *service.BalanceLedgerEntry) error {
	if entry == nil {
		return nil
	}
	if tx == nil {
		return errors.New("nil sql tx for balance ledger insert")
	}
	args, ok := balanceLedgerInsertArgs(entry)
	if !ok {
		return nil
	}
	if _, err := tx.ExecContext(ctx, balanceLedgerInsertSQL, args...); err != nil {
		return fmt.Errorf("insert user balance ledger (tx): %w", err)
	}
	return nil
}

// balanceLedgerInsertArgs 组装 INSERT 参数；条目不合法时返回 ok=false（静默跳过）。
func balanceLedgerInsertArgs(entry *service.BalanceLedgerEntry) ([]any, bool) {
	if entry.UserID <= 0 || strings.TrimSpace(entry.Kind) == "" {
		return nil, false
	}
	var refID any
	if trimmed := strings.TrimSpace(entry.RefID); trimmed != "" {
		refID = trimmed
	}
	var createdAt any
	if entry.CreatedAt != nil {
		createdAt = *entry.CreatedAt
	}
	return []any{
		entry.UserID,
		entry.Kind,
		service.NormalizeBalanceLedgerCategory(entry.Category, entry.Amount),
		entry.Amount,
		entry.BalanceBefore,
		entry.BalanceAfter,
		entry.FrozenAfter,
		nullableString(entry.RefType),
		refID,
		nullableString(entry.RefNo),
		nullableString(entry.Note),
		entry.OperatorID,
		createdAt,
	}, true
}

func nullableString(v string) any {
	trimmed := strings.TrimSpace(v)
	if trimmed == "" {
		return nil
	}
	return trimmed
}

const balanceLedgerSelectColumns = `
	id, user_id, kind, category, amount, balance_before, balance_after, frozen_after,
	COALESCE(ref_type, ''), COALESCE(ref_id, ''), COALESCE(ref_no, ''), COALESCE(note, ''),
	operator_id, created_at
`

func buildBalanceLedgerWhere(userID int64, filter service.BalanceLedgerFilter) (string, []any) {
	conditions := []string{"user_id = $1"}
	args := []any{userID}

	if len(filter.Kinds) > 0 {
		placeholders := make([]string, 0, len(filter.Kinds))
		for _, kind := range filter.Kinds {
			if strings.TrimSpace(kind) == "" {
				continue
			}
			args = append(args, kind)
			placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
		}
		if len(placeholders) > 0 {
			conditions = append(conditions, "kind IN ("+strings.Join(placeholders, ", ")+")")
		}
	}
	if filter.Category != "" {
		args = append(args, filter.Category)
		conditions = append(conditions, fmt.Sprintf("category = $%d", len(args)))
	}
	if filter.StartTime != nil {
		args = append(args, *filter.StartTime)
		conditions = append(conditions, fmt.Sprintf("created_at >= $%d", len(args)))
	}
	if filter.EndTime != nil {
		args = append(args, *filter.EndTime)
		conditions = append(conditions, fmt.Sprintf("created_at < $%d", len(args)))
	}
	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		args = append(args, "%"+kw+"%")
		conditions = append(conditions, fmt.Sprintf("(ref_no ILIKE $%d OR note ILIKE $%d)", len(args), len(args)))
	}

	return " WHERE " + strings.Join(conditions, " AND "), args
}

// List 按条件分页返回明细账。
func (r *userBalanceLedgerRepository) List(ctx context.Context, userID int64, filter service.BalanceLedgerFilter, page, pageSize int) ([]service.BalanceLedgerRow, int64, error) {
	if r == nil || r.sql == nil {
		return nil, 0, errors.New("nil user balance ledger repository")
	}
	if userID <= 0 {
		return []service.BalanceLedgerRow{}, 0, nil
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 500 {
		pageSize = 500
	}

	where, args := buildBalanceLedgerWhere(userID, filter)

	var total int64
	if err := r.sql.QueryRowContext(ctx, "SELECT COUNT(*) FROM user_balance_ledger"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count user balance ledger: %w", err)
	}

	query := "SELECT " + balanceLedgerSelectColumns + " FROM user_balance_ledger" + where +
		fmt.Sprintf(" ORDER BY id DESC LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
	args = append(args, pageSize, (page-1)*pageSize)

	rows, err := r.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("query user balance ledger: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out, err := scanBalanceLedgerRows(rows, pageSize)
	if err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// ListAll 返回符合条件的全部明细（导出用）。
func (r *userBalanceLedgerRepository) ListAll(ctx context.Context, userID int64, filter service.BalanceLedgerFilter, limit int) ([]service.BalanceLedgerRow, error) {
	if r == nil || r.sql == nil {
		return nil, errors.New("nil user balance ledger repository")
	}
	if userID <= 0 {
		return []service.BalanceLedgerRow{}, nil
	}
	if limit <= 0 {
		limit = 50000
	}

	where, args := buildBalanceLedgerWhere(userID, filter)
	query := "SELECT " + balanceLedgerSelectColumns + " FROM user_balance_ledger" + where +
		fmt.Sprintf(" ORDER BY id DESC LIMIT $%d", len(args)+1)
	args = append(args, limit)

	rows, err := r.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query user balance ledger export: %w", err)
	}
	defer func() { _ = rows.Close() }()

	return scanBalanceLedgerRows(rows, limit)
}

func scanBalanceLedgerRows(rows *sql.Rows, capacity int) ([]service.BalanceLedgerRow, error) {
	if capacity <= 0 {
		capacity = 16
	}
	out := make([]service.BalanceLedgerRow, 0, capacity)
	for rows.Next() {
		var item service.BalanceLedgerRow
		if err := rows.Scan(
			&item.ID, &item.UserID, &item.Kind, &item.Category, &item.Amount,
			&item.BalanceBefore, &item.BalanceAfter, &item.FrozenAfter,
			&item.RefType, &item.RefID, &item.RefNo, &item.Note,
			&item.OperatorID, &item.CreatedAt,
		); err != nil {
			return nil, err
		}
		item.KindLabel = service.BalanceLedgerKindLabel(item.Kind)
		out = append(out, item)
	}
	return out, rows.Err()
}

// SumAmountFrom 汇总 from（含）之后的全部余额变动量，用于推算期初余额。
func (r *userBalanceLedgerRepository) SumAmountFrom(ctx context.Context, userID int64, from time.Time) (float64, error) {
	if r == nil || r.sql == nil {
		return 0, errors.New("nil user balance ledger repository")
	}
	var sum float64
	if err := r.sql.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(amount), 0)
		FROM user_balance_ledger
		WHERE user_id = $1 AND created_at >= $2
	`, userID, from).Scan(&sum); err != nil {
		return 0, fmt.Errorf("sum balance ledger amount: %w", err)
	}
	return sum, nil
}

func (r *userBalanceLedgerRepository) SumByCategory(ctx context.Context, userID int64, start, end time.Time) ([]service.BalanceCategorySum, error) {
	if r == nil || r.sql == nil {
		return nil, errors.New("nil user balance ledger repository")
	}
	rows, err := r.sql.QueryContext(ctx, `
		SELECT category, COALESCE(SUM(amount), 0), COUNT(*)
		FROM user_balance_ledger
		WHERE user_id = $1 AND created_at >= $2 AND created_at < $3
		GROUP BY category
	`, userID, start, end)
	if err != nil {
		return nil, fmt.Errorf("sum balance ledger by category: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.BalanceCategorySum, 0, 4)
	for rows.Next() {
		var item service.BalanceCategorySum
		if err := rows.Scan(&item.Category, &item.Amount, &item.Count); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *userBalanceLedgerRepository) SumByKind(ctx context.Context, userID int64, start, end time.Time) ([]service.BalanceKindSum, error) {
	if r == nil || r.sql == nil {
		return nil, errors.New("nil user balance ledger repository")
	}
	rows, err := r.sql.QueryContext(ctx, `
		SELECT kind, category, COALESCE(SUM(amount), 0), COUNT(*)
		FROM user_balance_ledger
		WHERE user_id = $1 AND created_at >= $2 AND created_at < $3
		GROUP BY kind, category
		ORDER BY kind
	`, userID, start, end)
	if err != nil {
		return nil, fmt.Errorf("sum balance ledger by kind: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.BalanceKindSum, 0, 8)
	for rows.Next() {
		var item service.BalanceKindSum
		if err := rows.Scan(&item.Kind, &item.Category, &item.Amount, &item.Count); err != nil {
			return nil, err
		}
		item.KindLabel = service.BalanceLedgerKindLabel(item.Kind)
		out = append(out, item)
	}
	return out, rows.Err()
}

// EarliestRecordedAt 返回该用户最早一条流水的时间（用于判断账期覆盖是否完整）。
func (r *userBalanceLedgerRepository) EarliestRecordedAt(ctx context.Context, userID int64) (*time.Time, error) {
	return r.earliestRecordedAt(ctx, userID, "")
}

// EarliestConsumeRecordedAt 返回该用户最早一条消费类流水的时间。
//
// 单独查一次，是因为「消费流水」的覆盖起点和「余额流水」根本不是一回事：
// 余额变动有历史回填（迁移 250 从 redeem_codes 回填），
// 消费流水只能从本功能上线那一刻才开始记。
// 不区分这两者就会向用户谎报「本期消费已完整覆盖」。
func (r *userBalanceLedgerRepository) EarliestConsumeRecordedAt(ctx context.Context, userID int64) (*time.Time, error) {
	return r.earliestRecordedAt(ctx, userID, service.BalanceLedgerCategoryConsume)
}

func (r *userBalanceLedgerRepository) earliestRecordedAt(ctx context.Context, userID int64, category string) (*time.Time, error) {
	if r == nil || r.sql == nil {
		return nil, errors.New("nil user balance ledger repository")
	}
	if userID <= 0 {
		return nil, nil
	}
	query := `SELECT MIN(created_at) FROM user_balance_ledger WHERE user_id = $1`
	args := []any{userID}
	if category != "" {
		query += ` AND category = $2`
		args = append(args, category)
	}
	var earliest sql.NullTime
	if err := r.sql.QueryRowContext(ctx, query, args...).Scan(&earliest); err != nil {
		return nil, fmt.Errorf("query earliest balance ledger record: %w", err)
	}
	if !earliest.Valid {
		return nil, nil
	}
	value := earliest.Time
	return &value, nil
}

// HasSignupGrant 判断该用户是否存在「建号初始余额」流水。
func (r *userBalanceLedgerRepository) HasSignupGrant(ctx context.Context, userID int64) (bool, error) {
	if r == nil || r.sql == nil {
		return false, errors.New("nil user balance ledger repository")
	}
	if userID <= 0 {
		return false, nil
	}
	var exists int
	err := r.sql.QueryRowContext(ctx, `
		SELECT 1 FROM user_balance_ledger
		WHERE user_id = $1 AND kind = $2
		LIMIT 1
	`, userID, service.BalanceLedgerKindSignupGrant).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("query signup grant ledger record: %w", err)
	}
	return true, nil
}

// Breakdown 按 model / api_key / group / day 维度拆分账期内的消费与用量。
func (r *userBalanceLedgerRepository) Breakdown(ctx context.Context, userID int64, dimension string, start, end time.Time) ([]service.BillBreakdownRow, error) {
	if r == nil || r.sql == nil {
		return nil, errors.New("nil user balance ledger repository")
	}
	if userID <= 0 {
		return []service.BillBreakdownRow{}, nil
	}

	var query string
	switch dimension {
	case service.BillDimensionAPIKey:
		query = `
			SELECT ul.api_key_id::text,
			       COALESCE(NULLIF(ak.name, ''), 'API Key #' || ul.api_key_id::text),
			       COUNT(*),
			       COALESCE(SUM(ul.input_tokens), 0),
			       COALESCE(SUM(ul.output_tokens), 0),
			       COALESCE(SUM(ul.cache_creation_tokens), 0),
			       COALESCE(SUM(ul.cache_read_tokens), 0),
			       COALESCE(SUM(ul.actual_cost), 0)
			FROM usage_logs ul
			LEFT JOIN api_keys ak ON ak.id = ul.api_key_id
			WHERE ul.user_id = $1 AND ul.created_at >= $2 AND ul.created_at < $3
			GROUP BY ul.api_key_id, ak.name
			ORDER BY COALESCE(SUM(ul.actual_cost), 0) DESC`
	case service.BillDimensionGroup:
		query = `
			SELECT COALESCE(ul.group_id, 0)::text,
			       COALESCE(NULLIF(g.name, ''), '未分组'),
			       COUNT(*),
			       COALESCE(SUM(ul.input_tokens), 0),
			       COALESCE(SUM(ul.output_tokens), 0),
			       COALESCE(SUM(ul.cache_creation_tokens), 0),
			       COALESCE(SUM(ul.cache_read_tokens), 0),
			       COALESCE(SUM(ul.actual_cost), 0)
			FROM usage_logs ul
			LEFT JOIN groups g ON g.id = ul.group_id
			WHERE ul.user_id = $1 AND ul.created_at >= $2 AND ul.created_at < $3
			GROUP BY ul.group_id, g.name
			ORDER BY COALESCE(SUM(ul.actual_cost), 0) DESC`
	default: // model
		query = `
			SELECT ul.model,
			       ul.model,
			       COUNT(*),
			       COALESCE(SUM(ul.input_tokens), 0),
			       COALESCE(SUM(ul.output_tokens), 0),
			       COALESCE(SUM(ul.cache_creation_tokens), 0),
			       COALESCE(SUM(ul.cache_read_tokens), 0),
			       COALESCE(SUM(ul.actual_cost), 0)
			FROM usage_logs ul
			WHERE ul.user_id = $1 AND ul.created_at >= $2 AND ul.created_at < $3
			GROUP BY ul.model
			ORDER BY COALESCE(SUM(ul.actual_cost), 0) DESC`
	case service.BillDimensionDayModel:
		// 按「北京时间自然日 × 模型」拆分：对标计费项账单的逐日形态。
		// Key=日期（前端按它分组），Label=模型名；日期升序、日内按金额降序。
		query = `
			SELECT to_char(ul.created_at AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD'),
			       ul.model,
			       COUNT(*),
			       COALESCE(SUM(ul.input_tokens), 0),
			       COALESCE(SUM(ul.output_tokens), 0),
			       COALESCE(SUM(ul.cache_creation_tokens), 0),
			       COALESCE(SUM(ul.cache_read_tokens), 0),
			       COALESCE(SUM(ul.actual_cost), 0)
			FROM usage_logs ul
			WHERE ul.user_id = $1 AND ul.created_at >= $2 AND ul.created_at < $3
			GROUP BY 1, ul.model
			ORDER BY 1 ASC, COALESCE(SUM(ul.actual_cost), 0) DESC`
	}

	rows, err := r.sql.QueryContext(ctx, query, userID, start, end)
	if err != nil {
		return nil, fmt.Errorf("query bill breakdown by %s: %w", dimension, err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.BillBreakdownRow, 0, 32)
	for rows.Next() {
		var item service.BillBreakdownRow
		if err := rows.Scan(
			&item.Key, &item.Label, &item.Requests,
			&item.InputTokens, &item.OutputTokens,
			&item.CacheCreationTokens, &item.CacheReadTokens,
			&item.ActualCost,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// TokenTotals 返回账期内（按 usage_logs）的请求数与各项 token 合计。
func (r *userBalanceLedgerRepository) TokenTotals(ctx context.Context, userID int64, start, end time.Time) (int64, int64, int64, int64, int64, error) {
	if r == nil || r.sql == nil {
		return 0, 0, 0, 0, 0, errors.New("nil user balance ledger repository")
	}
	if userID <= 0 {
		return 0, 0, 0, 0, 0, nil
	}
	var requests, input, output, cacheCreation, cacheRead int64
	if err := r.sql.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(input_tokens), 0),
		       COALESCE(SUM(output_tokens), 0),
		       COALESCE(SUM(cache_creation_tokens), 0),
		       COALESCE(SUM(cache_read_tokens), 0)
		FROM usage_logs
		WHERE user_id = $1 AND created_at >= $2 AND created_at < $3
	`, userID, start, end).Scan(&requests, &input, &output, &cacheCreation, &cacheRead); err != nil {
		return 0, 0, 0, 0, 0, fmt.Errorf("query bill token totals: %w", err)
	}
	return requests, input, output, cacheCreation, cacheRead, nil
}
