package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/smarttoken-foundry/stf/internal/service"
)

// isUsageAlertNameConflict 判断是否命中规则名唯一索引。
// PostgreSQL 唯一冲突的 SQLSTATE 是 23505，驱动错误串里同时带有索引名。
func isUsageAlertNameConflict(err error) bool {
	if err == nil {
		return false
	}
	message := err.Error()
	return strings.Contains(message, "23505") || strings.Contains(message, "duplicate key value")
}

type usageAlertRepository struct {
	db *sql.DB
}

func NewUsageAlertRepository(db *sql.DB) service.UsageAlertRepository {
	return &usageAlertRepository{db: db}
}

const usageAlertRuleColumns = `
	id, name, COALESCE(description, ''), enabled, scope_type, scope_id,
	window_minutes, threshold_amount::float8, baseline_enabled,
	baseline_multiplier::float8, baseline_floor_amount::float8, baseline_days,
	cooldown_minutes, COALESCE(recipients, '[]'::jsonb), notify_email, auto_disable_key,
	last_triggered_at, created_at, updated_at`

func scanUsageAlertRule(scanner interface{ Scan(...any) error }) (*service.UsageAlertRule, error) {
	var rule service.UsageAlertRule
	var scopeID sql.NullInt64
	var lastTriggered sql.NullTime
	var recipients []byte
	if err := scanner.Scan(
		&rule.ID, &rule.Name, &rule.Description, &rule.Enabled, &rule.ScopeType, &scopeID,
		&rule.WindowMinutes, &rule.ThresholdAmount, &rule.BaselineEnabled,
		&rule.BaselineMultiplier, &rule.BaselineFloorAmount, &rule.BaselineDays,
		&rule.CooldownMinutes, &recipients, &rule.NotifyEmail, &rule.AutoDisableKey,
		&lastTriggered, &rule.CreatedAt, &rule.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if scopeID.Valid {
		value := scopeID.Int64
		rule.ScopeID = &value
	}
	if lastTriggered.Valid {
		value := lastTriggered.Time
		rule.LastTriggeredAt = &value
	}
	rule.Recipients = decodeUsageAlertRecipients(recipients)
	return &rule, nil
}

func decodeUsageAlertRecipients(raw []byte) []string {
	if len(raw) == 0 {
		return []string{}
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil || list == nil {
		return []string{}
	}
	return list
}

func encodeUsageAlertRecipients(list []string) []byte {
	if list == nil {
		list = []string{}
	}
	encoded, err := json.Marshal(list)
	if err != nil {
		return []byte("[]")
	}
	return encoded
}

func (r *usageAlertRepository) ListUsageAlertRules(ctx context.Context) ([]*service.UsageAlertRule, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("nil usage alert repository")
	}
	rows, err := r.db.QueryContext(ctx, `SELECT`+usageAlertRuleColumns+`
FROM usage_alert_rules
ORDER BY window_minutes, scope_type, id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]*service.UsageAlertRule, 0, 8)
	for rows.Next() {
		rule, err := scanUsageAlertRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rule)
	}
	return out, rows.Err()
}

func (r *usageAlertRepository) GetUsageAlertRule(ctx context.Context, id int64) (*service.UsageAlertRule, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("nil usage alert repository")
	}
	row := r.db.QueryRowContext(ctx, `SELECT`+usageAlertRuleColumns+`
FROM usage_alert_rules WHERE id = $1`, id)
	rule, err := scanUsageAlertRule(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, service.ErrUsageAlertRuleNotFound
		}
		return nil, err
	}
	return rule, nil
}

func (r *usageAlertRepository) CreateUsageAlertRule(ctx context.Context, rule *service.UsageAlertRule) (*service.UsageAlertRule, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("nil usage alert repository")
	}
	if rule == nil {
		return nil, fmt.Errorf("nil usage alert rule")
	}
	row := r.db.QueryRowContext(ctx, `INSERT INTO usage_alert_rules (
	name, description, enabled, scope_type, scope_id, window_minutes, threshold_amount,
	baseline_enabled, baseline_multiplier, baseline_floor_amount, baseline_days,
	cooldown_minutes, recipients, notify_email, auto_disable_key
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::jsonb,$14,$15)
RETURNING`+usageAlertRuleColumns,
		rule.Name, rule.Description, rule.Enabled, rule.ScopeType, rule.ScopeID, rule.WindowMinutes,
		rule.ThresholdAmount, rule.BaselineEnabled, rule.BaselineMultiplier, rule.BaselineFloorAmount,
		rule.BaselineDays, rule.CooldownMinutes, string(encodeUsageAlertRecipients(rule.Recipients)),
		rule.NotifyEmail, rule.AutoDisableKey,
	)
	saved, err := scanUsageAlertRule(row)
	if err != nil {
		if isUsageAlertNameConflict(err) {
			return nil, service.ErrUsageAlertRuleNameExists
		}
		return nil, err
	}
	return saved, nil
}

func (r *usageAlertRepository) UpdateUsageAlertRule(ctx context.Context, rule *service.UsageAlertRule) (*service.UsageAlertRule, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("nil usage alert repository")
	}
	if rule == nil {
		return nil, fmt.Errorf("nil usage alert rule")
	}
	row := r.db.QueryRowContext(ctx, `UPDATE usage_alert_rules SET
	name = $2, description = $3, enabled = $4, scope_type = $5, scope_id = $6,
	window_minutes = $7, threshold_amount = $8, baseline_enabled = $9,
	baseline_multiplier = $10, baseline_floor_amount = $11, baseline_days = $12,
	cooldown_minutes = $13, recipients = $14::jsonb, notify_email = $15,
	auto_disable_key = $16, updated_at = NOW()
WHERE id = $1
RETURNING`+usageAlertRuleColumns,
		rule.ID, rule.Name, rule.Description, rule.Enabled, rule.ScopeType, rule.ScopeID,
		rule.WindowMinutes, rule.ThresholdAmount, rule.BaselineEnabled, rule.BaselineMultiplier,
		rule.BaselineFloorAmount, rule.BaselineDays, rule.CooldownMinutes,
		string(encodeUsageAlertRecipients(rule.Recipients)), rule.NotifyEmail, rule.AutoDisableKey,
	)
	updated, err := scanUsageAlertRule(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, service.ErrUsageAlertRuleNotFound
		}
		if isUsageAlertNameConflict(err) {
			return nil, service.ErrUsageAlertRuleNameExists
		}
		return nil, err
	}
	return updated, nil
}

func (r *usageAlertRepository) DeleteUsageAlertRule(ctx context.Context, id int64) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("nil usage alert repository")
	}
	result, err := r.db.ExecContext(ctx, `DELETE FROM usage_alert_rules WHERE id = $1`, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return service.ErrUsageAlertRuleNotFound
	}
	return nil
}

func (r *usageAlertRepository) TouchUsageAlertRuleTriggered(ctx context.Context, id int64, at time.Time) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("nil usage alert repository")
	}
	_, err := r.db.ExecContext(ctx, `UPDATE usage_alert_rules SET last_triggered_at = $2 WHERE id = $1`, id, at)
	return err
}

func (r *usageAlertRepository) InsertUsageAlertEvent(ctx context.Context, event *service.UsageAlertEvent) (int64, error) {
	if r == nil || r.db == nil {
		return 0, fmt.Errorf("nil usage alert repository")
	}
	if event == nil {
		return 0, fmt.Errorf("nil usage alert event")
	}
	details, err := json.Marshal(event.Details)
	if err != nil {
		details = []byte("{}")
	}
	var id int64
	err = r.db.QueryRowContext(ctx, `INSERT INTO usage_alert_events (
	rule_id, rule_name, scope_type, scope_id, scope_label, window_minutes,
	window_start, window_end, amount, threshold_amount, baseline_amount,
	baseline_multiplier, trigger_reason, request_count, details,
	email_sent, email_error, action_taken, fired_at
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15::jsonb,$16,$17,$18,$19)
RETURNING id`,
		event.RuleID, event.RuleName, event.ScopeType, event.ScopeID, event.ScopeLabel, event.WindowMinutes,
		event.WindowStart, event.WindowEnd, event.Amount, event.ThresholdAmount, event.BaselineAmount,
		event.BaselineMultiplier, event.TriggerReason, event.RequestCount, string(details),
		event.EmailSent, event.EmailError, event.ActionTaken, event.FiredAt,
	).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, nil
}

const usageAlertEventColumns = `
	id, rule_id, rule_name, scope_type, scope_id, COALESCE(scope_label, ''),
	window_minutes, window_start, window_end, amount::float8, threshold_amount::float8,
	baseline_amount::float8, baseline_multiplier::float8, trigger_reason, request_count,
	COALESCE(details, '{}'::jsonb), email_sent, COALESCE(email_error, ''), action_taken, fired_at`

// ListAlertFireTimes 返回 since 之后真正发出邮件的告警，用于进程重启后重建冷却表。
//
// 只取 email_sent=true：邮件没送出去的那次不该占用冷却，否则重启后这段时间
// 里就再也不会重试通知（漏报比重复更糟）。
func (r *usageAlertRepository) ListAlertFireTimes(ctx context.Context, since time.Time) ([]service.UsageAlertFireTime, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT rule_id, scope_type, scope_id, fired_at
		FROM usage_alert_events
		WHERE fired_at >= $1 AND email_sent = true AND rule_id IS NOT NULL
		ORDER BY fired_at DESC`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]service.UsageAlertFireTime, 0, 64)
	for rows.Next() {
		var (
			item    service.UsageAlertFireTime
			scopeID sql.NullInt64
		)
		if err := rows.Scan(&item.RuleID, &item.ScopeType, &scopeID, &item.FiredAt); err != nil {
			return nil, err
		}
		if scopeID.Valid {
			v := scopeID.Int64
			item.ScopeID = &v
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *usageAlertRepository) ListUsageAlertEvents(ctx context.Context, limit, offset int) ([]*service.UsageAlertEvent, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, fmt.Errorf("nil usage alert repository")
	}
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	var total int64
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage_alert_events`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT`+usageAlertEventColumns+`
FROM usage_alert_events
ORDER BY fired_at DESC, id DESC
LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]*service.UsageAlertEvent, 0, limit)
	for rows.Next() {
		var event service.UsageAlertEvent
		var ruleID, scopeID sql.NullInt64
		var baselineAmount, baselineMultiplier sql.NullFloat64
		var details []byte
		if err := rows.Scan(
			&event.ID, &ruleID, &event.RuleName, &event.ScopeType, &scopeID, &event.ScopeLabel,
			&event.WindowMinutes, &event.WindowStart, &event.WindowEnd, &event.Amount, &event.ThresholdAmount,
			&baselineAmount, &baselineMultiplier, &event.TriggerReason, &event.RequestCount,
			&details, &event.EmailSent, &event.EmailError, &event.ActionTaken, &event.FiredAt,
		); err != nil {
			return nil, 0, err
		}
		if ruleID.Valid {
			value := ruleID.Int64
			event.RuleID = &value
		}
		if scopeID.Valid {
			value := scopeID.Int64
			event.ScopeID = &value
		}
		if baselineAmount.Valid {
			value := baselineAmount.Float64
			event.BaselineAmount = &value
		}
		if baselineMultiplier.Valid {
			value := baselineMultiplier.Float64
			event.BaselineMultiplier = &value
		}
		if len(details) > 0 {
			_ = json.Unmarshal(details, &event.Details)
		}
		out = append(out, &event)
	}
	return out, total, rows.Err()
}

// usageAlertScopeAggregateExpr 返回聚合查询里的分组列，取值受白名单约束。
func usageAlertScopeColumn(scopeType string) (string, bool) {
	switch scopeType {
	case service.UsageAlertScopeUser:
		return "l.user_id", true
	case service.UsageAlertScopeAPIKey:
		return "l.api_key_id", true
	case service.UsageAlertScopeGlobal:
		return "", true
	default:
		return "", false
	}
}

// usageAlertScopeFilter 按作用域追加 WHERE 条件，同时把参数追加到 args 尾部。
func usageAlertScopeFilter(scopeType string, scopeID *int64, args *[]any) string {
	if scopeID == nil {
		return ""
	}
	switch scopeType {
	case service.UsageAlertScopeUser:
		*args = append(*args, *scopeID)
		return fmt.Sprintf(" AND l.user_id = $%d", len(*args))
	case service.UsageAlertScopeAPIKey:
		*args = append(*args, *scopeID)
		return fmt.Sprintf(" AND l.api_key_id = $%d", len(*args))
	default:
		return ""
	}
}

func (r *usageAlertRepository) AggregateUsageWindow(ctx context.Context, scopeType string, scopeID *int64, from, to time.Time) ([]service.UsageAlertWindowAggregate, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("nil usage alert repository")
	}
	column, ok := usageAlertScopeColumn(scopeType)
	if !ok {
		return nil, fmt.Errorf("unsupported usage alert scope type: %s", scopeType)
	}

	args := []any{from, to}
	filter := usageAlertScopeFilter(scopeType, scopeID, &args)

	if column == "" {
		var amount float64
		var requests int64
		var firstAt, lastAt sql.NullTime
		query := `SELECT COALESCE(SUM(l.actual_cost), 0)::float8, COUNT(*), MIN(l.created_at), MAX(l.created_at)
FROM usage_logs l
WHERE l.created_at >= $1 AND l.created_at < $2` + filter
		if err := r.db.QueryRowContext(ctx, query, args...).Scan(&amount, &requests, &firstAt, &lastAt); err != nil {
			return nil, err
		}
		row := service.UsageAlertWindowAggregate{Label: "全站", Amount: amount, Requests: requests}
		if firstAt.Valid {
			value := firstAt.Time
			row.FirstAt = &value
		}
		if lastAt.Valid {
			value := lastAt.Time
			row.LastAt = &value
		}
		return []service.UsageAlertWindowAggregate{row}, nil
	}

	labelExpr, join := usageAlertScopeLabelExpr(scopeType)
	query := fmt.Sprintf(`SELECT %s AS scope_key, %s AS label,
       COALESCE(SUM(l.actual_cost), 0)::float8, COUNT(*), MIN(l.created_at), MAX(l.created_at)
FROM usage_logs l%s
WHERE l.created_at >= $1 AND l.created_at < $2%s
GROUP BY scope_key, label`, column, labelExpr, join, filter)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.UsageAlertWindowAggregate, 0, 8)
	for rows.Next() {
		var scopeKey int64
		var row service.UsageAlertWindowAggregate
		var firstAt, lastAt sql.NullTime
		if err := rows.Scan(&scopeKey, &row.Label, &row.Amount, &row.Requests, &firstAt, &lastAt); err != nil {
			return nil, err
		}
		value := scopeKey
		row.ScopeID = &value
		if firstAt.Valid {
			at := firstAt.Time
			row.FirstAt = &at
		}
		if lastAt.Valid {
			at := lastAt.Time
			row.LastAt = &at
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// usageAlertScopeLabelExpr 返回分组维度的可读名称表达式与所需 join。
func usageAlertScopeLabelExpr(scopeType string) (string, string) {
	switch scopeType {
	case service.UsageAlertScopeUser:
		return `COALESCE(NULLIF(u.username, ''), NULLIF(u.email, ''), 'user#' || l.user_id::text)`,
			" LEFT JOIN users u ON u.id = l.user_id"
	case service.UsageAlertScopeAPIKey:
		return `COALESCE(NULLIF(k.name, ''), 'key#' || l.api_key_id::text)`,
			" LEFT JOIN api_keys k ON k.id = l.api_key_id"
	default:
		return "''", ""
	}
}

func (r *usageAlertRepository) AverageUsageBaseline(ctx context.Context, scopeType string, scopeID *int64, days, windowMinutes int) (map[int64]float64, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("nil usage alert repository")
	}
	column, ok := usageAlertScopeColumn(scopeType)
	if !ok {
		return nil, fmt.Errorf("unsupported usage alert scope type: %s", scopeType)
	}
	if days <= 0 {
		days = 7
	}
	if windowMinutes <= 0 {
		windowMinutes = 1440
	}

	until := time.Now().UTC()
	since := until.Add(-time.Duration(days) * 24 * time.Hour)

	args := []any{since, until, windowMinutes}
	filter := usageAlertScopeFilter(scopeType, scopeID, &args)

	out := make(map[int64]float64, 8)

	if column == "" {
		query := `SELECT COALESCE(AVG(bucket_amount), 0)::float8 FROM (
  SELECT date_bin(make_interval(mins => $3::int), l.created_at, TIMESTAMPTZ '2000-01-01 00:00:00+00') AS bucket,
         SUM(l.actual_cost) AS bucket_amount
  FROM usage_logs l
  WHERE l.created_at >= $1 AND l.created_at < $2` + filter + `
  GROUP BY bucket
) t`
		var average float64
		if err := r.db.QueryRowContext(ctx, query, args...).Scan(&average); err != nil {
			return nil, err
		}
		out[0] = average
		return out, nil
	}

	query := fmt.Sprintf(`SELECT scope_key, COALESCE(AVG(bucket_amount), 0)::float8 FROM (
  SELECT %s AS scope_key,
         date_bin(make_interval(mins => $3::int), l.created_at, TIMESTAMPTZ '2000-01-01 00:00:00+00') AS bucket,
         SUM(l.actual_cost) AS bucket_amount
  FROM usage_logs l
  WHERE l.created_at >= $1 AND l.created_at < $2%s
  GROUP BY scope_key, bucket
) t
GROUP BY scope_key`, column, filter)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var scopeKey int64
		var average float64
		if err := rows.Scan(&scopeKey, &average); err != nil {
			return nil, err
		}
		out[scopeKey] = average
	}
	return out, rows.Err()
}

func (r *usageAlertRepository) BuildUsageAlertDetails(ctx context.Context, scopeType string, scopeID *int64, from, to time.Time, topN int) (service.UsageAlertDetails, error) {
	details := service.UsageAlertDetails{}
	if r == nil || r.db == nil {
		return details, fmt.Errorf("nil usage alert repository")
	}
	if topN <= 0 || topN > 50 {
		topN = 10
	}

	spanArgs := []any{from, to}
	spanFilter := usageAlertScopeFilter(scopeType, scopeID, &spanArgs)
	var firstAt, lastAt sql.NullTime
	if err := r.db.QueryRowContext(ctx, `SELECT MIN(l.created_at), MAX(l.created_at)
FROM usage_logs l WHERE l.created_at >= $1 AND l.created_at < $2`+spanFilter, spanArgs...).Scan(&firstAt, &lastAt); err != nil {
		return details, err
	}
	if firstAt.Valid {
		value := firstAt.Time
		details.FirstUsedAt = &value
	}
	if lastAt.Valid {
		value := lastAt.Time
		details.LastUsedAt = &value
	}

	breakdowns := []struct {
		target     *[]service.UsageAlertBreakdown
		selectExpr string
		join       string
		extraWhere string
	}{
		{
			target:     &details.Users,
			selectExpr: `COALESCE(NULLIF(u.username, ''), NULLIF(u.email, ''), 'user#' || l.user_id::text)`,
			join:       " LEFT JOIN users u ON u.id = l.user_id",
		},
		{
			target:     &details.APIKeys,
			selectExpr: `'key#' || l.api_key_id::text || ' ' || COALESCE(NULLIF(k.name, ''), '(未命名)')`,
			join:       " LEFT JOIN api_keys k ON k.id = l.api_key_id",
		},
		{
			// 请求模型与上游模型一致时只显示一个，避免出现 "glm-5.3 -> glm-5.3"。
			target: &details.Models,
			selectExpr: `CASE
    WHEN l.upstream_model IS NULL OR btrim(l.upstream_model) = ''
      OR COALESCE(NULLIF(btrim(l.requested_model), ''), l.model) = btrim(l.upstream_model)
    THEN COALESCE(NULLIF(btrim(l.requested_model), ''), l.model)
    ELSE COALESCE(NULLIF(btrim(l.requested_model), ''), l.model) || ' -> ' || btrim(l.upstream_model)
  END`,
			join: "",
		},
		{
			target:     &details.Upstreams,
			selectExpr: `COALESCE(NULLIF(a.name, ''), 'account#' || l.account_id::text) || COALESCE(' (' || NULLIF(a.platform, '') || ')', '')`,
			join:       " LEFT JOIN accounts a ON a.id = l.account_id",
		},
		{
			target:     &details.IPs,
			selectExpr: `COALESCE(NULLIF(l.ip_address, ''), '(未知)')`,
			join:       "",
		},
	}

	for _, item := range breakdowns {
		args := []any{from, to}
		filter := usageAlertScopeFilter(scopeType, scopeID, &args)
		args = append(args, topN)
		query := fmt.Sprintf(`SELECT %s AS label, COALESCE(SUM(l.actual_cost), 0)::float8 AS amount, COUNT(*) AS requests
FROM usage_logs l%s
WHERE l.created_at >= $1 AND l.created_at < $2%s
GROUP BY label
ORDER BY amount DESC
LIMIT $%d`, item.selectExpr, item.join, filter, len(args))

		rows, err := r.db.QueryContext(ctx, query, args...)
		if err != nil {
			return details, err
		}
		list := make([]service.UsageAlertBreakdown, 0, topN)
		for rows.Next() {
			var entry service.UsageAlertBreakdown
			if err := rows.Scan(&entry.Label, &entry.Amount, &entry.Requests); err != nil {
				_ = rows.Close()
				return details, err
			}
			list = append(list, entry)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return details, err
		}
		_ = rows.Close()
		*item.target = list
	}

	return details, nil
}

func (r *usageAlertRepository) DisableAPIKeyForUsageAlert(ctx context.Context, keyID int64) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("nil usage alert repository")
	}
	// 只改 status，auth 缓存失效由 api_keys 上的触发器自动入队，无需在此手工处理。
	_, err := r.db.ExecContext(ctx, `UPDATE api_keys SET status = 'disabled', updated_at = NOW()
WHERE id = $1 AND status <> 'disabled' AND deleted_at IS NULL`, keyID)
	return err
}
