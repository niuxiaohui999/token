package repository

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/smarttoken-foundry/stf/internal/service"
)

type modelProbeRepository struct {
	db *sql.DB
}

// NewModelProbeRepository 创建模型探测仓库。
func NewModelProbeRepository(db *sql.DB) service.ModelProbeRepository {
	return &modelProbeRepository{db: db}
}

const modelProbeStatusColumns = `
	model, COALESCE(platform, ''), account_id, COALESCE(account_name, ''),
	COALESCE(upstream_model, ''), probed, healthy, consecutive_failures, offline_rounds,
	last_checked_at, last_success_at, last_latency_ms, last_status_code,
	COALESCE(last_error, ''), alerted_at, recovered_at`

func scanModelProbeStatus(scanner interface{ Scan(...any) error }) (*service.ModelProbeStatus, error) {
	var (
		row         service.ModelProbeStatus
		accountID   sql.NullInt64
		lastChecked sql.NullTime
		lastSuccess sql.NullTime
		lastLatency sql.NullInt64
		lastStatus  sql.NullInt64
		alertedAt   sql.NullTime
		recoveredAt sql.NullTime
	)
	if err := scanner.Scan(
		&row.Model, &row.Platform, &accountID, &row.AccountName,
		&row.UpstreamModel, &row.Probed, &row.Healthy, &row.ConsecutiveFailures, &row.OfflineRounds,
		&lastChecked, &lastSuccess, &lastLatency, &lastStatus,
		&row.LastError, &alertedAt, &recoveredAt,
	); err != nil {
		return nil, err
	}
	if accountID.Valid {
		v := accountID.Int64
		row.AccountID = &v
	}
	if lastChecked.Valid {
		v := lastChecked.Time
		row.LastCheckedAt = &v
	}
	if lastSuccess.Valid {
		v := lastSuccess.Time
		row.LastSuccessAt = &v
	}
	if lastLatency.Valid {
		v := int(lastLatency.Int64)
		row.LastLatencyMs = &v
	}
	if lastStatus.Valid {
		v := int(lastStatus.Int64)
		row.LastStatusCode = &v
	}
	if alertedAt.Valid {
		v := alertedAt.Time
		row.AlertedAt = &v
	}
	if recoveredAt.Valid {
		v := recoveredAt.Time
		row.RecoveredAt = &v
	}
	return &row, nil
}

func (r *modelProbeRepository) UpsertModelProbeStatus(ctx context.Context, status *service.ModelProbeStatus) error {
	if r == nil || r.db == nil || status == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO model_probe_status (
			model, platform, account_id, account_name, upstream_model,
			probed, healthy, consecutive_failures, offline_rounds,
			last_checked_at, last_success_at, last_latency_ms, last_status_code,
			last_error, alerted_at, recovered_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,NOW())
		ON CONFLICT (model) DO UPDATE SET
			platform = EXCLUDED.platform,
			account_id = EXCLUDED.account_id,
			account_name = EXCLUDED.account_name,
			upstream_model = EXCLUDED.upstream_model,
			probed = EXCLUDED.probed,
			healthy = EXCLUDED.healthy,
			consecutive_failures = EXCLUDED.consecutive_failures,
			offline_rounds = EXCLUDED.offline_rounds,
			last_checked_at = EXCLUDED.last_checked_at,
			last_success_at = COALESCE(EXCLUDED.last_success_at, model_probe_status.last_success_at),
			last_latency_ms = EXCLUDED.last_latency_ms,
			last_status_code = EXCLUDED.last_status_code,
			last_error = EXCLUDED.last_error,
			alerted_at = COALESCE(EXCLUDED.alerted_at, model_probe_status.alerted_at),
			recovered_at = EXCLUDED.recovered_at,
			updated_at = NOW()`,
		status.Model, status.Platform, status.AccountID, status.AccountName, status.UpstreamModel,
		status.Probed, status.Healthy, status.ConsecutiveFailures, status.OfflineRounds,
		status.LastCheckedAt, status.LastSuccessAt, status.LastLatencyMs, status.LastStatusCode,
		status.LastError, status.AlertedAt, status.RecoveredAt,
	)
	return err
}

func (r *modelProbeRepository) ListModelProbeStatuses(ctx context.Context) ([]*service.ModelProbeStatus, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+modelProbeStatusColumns+` FROM model_probe_status ORDER BY model`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]*service.ModelProbeStatus, 0, 32)
	for rows.Next() {
		row, scanErr := scanModelProbeStatus(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (r *modelProbeRepository) InsertModelProbeAttempts(ctx context.Context, attempts []*service.ModelProbeAttempt) error {
	if r == nil || r.db == nil || len(attempts) == 0 {
		return nil
	}
	// 单轮最多 model 数 × attempts 行（实测 < 100），拼一条多值 INSERT 足够，
	// 避免每条一次往返。
	var sb strings.Builder
	sb.WriteString(`INSERT INTO model_probe_results
		(model, account_id, account_name, upstream_model, attempt, ok, status_code, latency_ms, error_message, checked_at) VALUES `)
	args := make([]any, 0, len(attempts)*10)
	for i, a := range attempts {
		if i > 0 {
			sb.WriteString(",")
		}
		base := i * 10
		sb.WriteString("($" + strconv.Itoa(base+1) + ",$" + strconv.Itoa(base+2) + ",$" + strconv.Itoa(base+3) + ",$" + strconv.Itoa(base+4) + ",$" +
			strconv.Itoa(base+5) + ",$" + strconv.Itoa(base+6) + ",$" + strconv.Itoa(base+7) + ",$" + strconv.Itoa(base+8) + ",$" + strconv.Itoa(base+9) + ",$" + strconv.Itoa(base+10) + ")")
		args = append(args, a.Model, a.AccountID, a.AccountName, a.UpstreamModel,
			a.Attempt, a.OK, a.StatusCode, a.LatencyMs, a.Error, a.CheckedAt)
	}
	_, err := r.db.ExecContext(ctx, sb.String(), args...)
	return err
}

func (r *modelProbeRepository) ListModelProbeAttempts(ctx context.Context, model string, since time.Time) ([]*service.ModelProbeAttempt, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	query := `SELECT model, account_id, COALESCE(account_name,''), COALESCE(upstream_model,''),
		attempt, ok, status_code, latency_ms, COALESCE(error_message,''), checked_at
		FROM model_probe_results WHERE checked_at >= $1`
	args := []any{since}
	if strings.TrimSpace(model) != "" {
		query += ` AND model = $2`
		args = append(args, model)
	}
	query += ` ORDER BY checked_at DESC LIMIT 200`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]*service.ModelProbeAttempt, 0, 32)
	for rows.Next() {
		var (
			row        service.ModelProbeAttempt
			accountID  sql.NullInt64
			statusCode sql.NullInt64
			latency    sql.NullInt64
		)
		if err := rows.Scan(&row.Model, &accountID, &row.AccountName, &row.UpstreamModel,
			&row.Attempt, &row.OK, &statusCode, &latency, &row.Error, &row.CheckedAt); err != nil {
			return nil, err
		}
		if accountID.Valid {
			v := accountID.Int64
			row.AccountID = &v
		}
		if statusCode.Valid {
			v := int(statusCode.Int64)
			row.StatusCode = &v
		}
		if latency.Valid {
			v := int(latency.Int64)
			row.LatencyMs = &v
		}
		out = append(out, &row)
	}
	return out, rows.Err()
}

func (r *modelProbeRepository) DeleteModelProbeStatusesNotIn(ctx context.Context, models []string) (int64, error) {
	if r == nil || r.db == nil || len(models) == 0 {
		return 0, nil
	}
	res, err := r.db.ExecContext(ctx, `DELETE FROM model_probe_status WHERE model <> ALL($1)`, pq.Array(models))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *modelProbeRepository) DeleteModelProbeAttemptsBefore(ctx context.Context, before time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	res, err := r.db.ExecContext(ctx, `DELETE FROM model_probe_results WHERE checked_at < $1`, before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListRecentModelRoutes 取每个对外模型最近一次真实调用命中的账号与上游模型名。
//
// 用真实流量反查路由，而不是复刻网关的选路算法：选路涉及分组授权、优先级、
// 影子账号、故障转移，复刻一份迟早与线上不一致；而 usage_logs 记录的就是
// 「这个模型实际打到了哪里」，天然自洽。
func (r *modelProbeRepository) ListRecentModelRoutes(ctx context.Context, since time.Time) ([]service.ModelRouteRef, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT ON (COALESCE(NULLIF(requested_model, ''), model))
			COALESCE(NULLIF(requested_model, ''), model) AS external_model,
			account_id,
			COALESCE(NULLIF(upstream_model, ''), model) AS upstream_model
		FROM usage_logs
		WHERE created_at >= $1
		  AND account_id IS NOT NULL
		  AND account_id > 0
		ORDER BY COALESCE(NULLIF(requested_model, ''), model), created_at DESC`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]service.ModelRouteRef, 0, 32)
	for rows.Next() {
		var ref service.ModelRouteRef
		if err := rows.Scan(&ref.Model, &ref.AccountID, &ref.UpstreamModel); err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, rows.Err()
}

// ListAccountModelRoutes 从账号凭据的 model_mapping 里取「对外模型 → 上游落点」。
//
// 与 ListRecentModelRoutes 分工不同：那条走 usage_logs，回答「实际打到了哪里」；
// 这条走账号声明，回答「按配置应该打到哪里」。零流量模型（新上架、备用、长尾）
// 没有历史调用，只有声明可用，所以这里只做兜底，不抢真实流量那一路的位次。
//
// 同一模型可能被多个账号声明（负载均衡、故障转移），必须只挑一个，且每轮挑到同一个：
// 排序用「active 优先 → 凭据齐全优先 → id 小优先」，否则这轮打 A、下轮打 B，
// A 的偶发故障会被记进 B 的历史，看板上的健康度就再也读不出来了。
func (r *modelProbeRepository) ListAccountModelRoutes(ctx context.Context) ([]service.ModelRouteRef, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		WITH mapped AS (
			SELECT a.id                                    AS account_id,
			       a.status                                AS status,
			       COALESCE(a.credentials->>'api_key', '')  AS api_key,
			       COALESCE(a.credentials->>'base_url', '') AS base_url,
			       m.key                                   AS external_model,
			       btrim(m.value)                          AS upstream_model
			FROM accounts a
			CROSS JOIN LATERAL jsonb_each_text(
				CASE WHEN jsonb_typeof(a.credentials->'model_mapping') = 'object'
				     THEN a.credentials->'model_mapping'
				     ELSE '{}'::jsonb
				END
			) AS m(key, value)
		)
		SELECT DISTINCT ON (external_model)
		       external_model,
		       account_id,
		       upstream_model
		FROM mapped
		WHERE btrim(external_model) <> ''
		  AND upstream_model <> ''
		ORDER BY external_model,
		         CASE WHEN status = 'active' THEN 0 ELSE 1 END,
		         CASE WHEN api_key <> '' AND base_url <> '' THEN 0 ELSE 1 END,
		         account_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]service.ModelRouteRef, 0, 32)
	for rows.Next() {
		var ref service.ModelRouteRef
		if err := rows.Scan(&ref.Model, &ref.AccountID, &ref.UpstreamModel); err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, rows.Err()
}
