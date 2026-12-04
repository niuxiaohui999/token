package repository

import (
	"context"
	"database/sql"
	"strings"

	"github.com/lib/pq"
	"github.com/smarttoken-foundry/stf/internal/service"
)

// userVipFreeModelRepository 用户 VIP 免单模型白名单仓储。
//
// 表很小（每用户几条到几十条），无软删除：管理员保存时整份覆盖。
type userVipFreeModelRepository struct {
	sql sqlExecutor
}

// NewUserVipFreeModelRepository 创建用户 VIP 免单模型仓储
func NewUserVipFreeModelRepository(sqlDB *sql.DB) service.UserVipFreeModelRepository {
	return &userVipFreeModelRepository{sql: sqlDB}
}

// ListByUserID 返回该用户配置的免单模型（已按存储口径小写）。
func (r *userVipFreeModelRepository) ListByUserID(ctx context.Context, userID int64) ([]string, error) {
	rows, err := r.sql.QueryContext(ctx, `
		SELECT model
		FROM user_vip_free_models
		WHERE user_id = $1
		ORDER BY model
	`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var models []string
	for rows.Next() {
		var model string
		if err := rows.Scan(&model); err != nil {
			return nil, err
		}
		models = append(models, model)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return models, nil
}

// ReplaceForUser 用给定清单整份覆盖该用户的免单模型。
//
// 先删后插而不是全删全插：保留未变动条目的 created_at，便于事后追查「什么时候加的」。
// 为空清单时等价于清空。两条语句非同一事务，极小概率出现「删了没插上」；
// 此时该用户退化为不免单（宁可少送，不会白送），管理端重新保存即可恢复。
func (r *userVipFreeModelRepository) ReplaceForUser(ctx context.Context, userID int64, models []string) error {
	if len(models) == 0 {
		_, err := r.sql.ExecContext(ctx,
			`DELETE FROM user_vip_free_models WHERE user_id = $1`, userID)
		return err
	}

	normalized := make([]string, 0, len(models))
	for _, model := range models {
		if trimmed := strings.ToLower(strings.TrimSpace(model)); trimmed != "" {
			normalized = append(normalized, trimmed)
		}
	}
	if len(normalized) == 0 {
		_, err := r.sql.ExecContext(ctx,
			`DELETE FROM user_vip_free_models WHERE user_id = $1`, userID)
		return err
	}

	if _, err := r.sql.ExecContext(ctx, `
		DELETE FROM user_vip_free_models
		WHERE user_id = $1 AND model <> ALL($2)
	`, userID, pq.Array(normalized)); err != nil {
		return err
	}

	_, err := r.sql.ExecContext(ctx, `
		INSERT INTO user_vip_free_models (user_id, model)
		SELECT $1::bigint, data.model
		FROM unnest($2::text[]) AS data(model)
		ON CONFLICT (user_id, model) DO NOTHING
	`, userID, pq.Array(normalized))
	return err
}

// ListCandidateModels 返回平台在架的全部模型名，供管理端勾选（免单配置不让人手打模型名）。
//
// 口径 = 平台真正可能收到请求的公开模型名，四路并集：
//  1. channel_model_pricing.models —— 渠道定价绑定的模型；
//  2. groups.model_pricing[].models —— 分组级定价覆盖里出现的模型；
//  3. groups.model_allowlist.models —— 分组允许清单（白名单里点名的模型）；
//  4. composite_model_routes.public_model —— 聚合路由对外暴露的模型名（用户实际请求的就是它）。
//
// 去重后按字母序返回；单次查询，管理端低频调用，不缓存。
func (r *userVipFreeModelRepository) ListCandidateModels(ctx context.Context) ([]string, error) {
	rows, err := r.sql.QueryContext(ctx, `
		WITH candidates AS (
			SELECT jsonb_array_elements_text(cmp.models) AS model
			FROM channel_model_pricing cmp
			WHERE jsonb_typeof(cmp.models) = 'array'

			UNION ALL

			SELECT jsonb_array_elements_text(entry -> 'models') AS model
			FROM groups g
			CROSS JOIN LATERAL jsonb_array_elements(
				CASE WHEN jsonb_typeof(g.model_pricing) = 'array'
					THEN g.model_pricing
					ELSE '[]'::jsonb
				END
			) AS entry
			WHERE jsonb_typeof(entry -> 'models') = 'array'

			UNION ALL

			SELECT jsonb_array_elements_text(g.model_allowlist -> 'models') AS model
			FROM groups g
			WHERE jsonb_typeof(g.model_allowlist -> 'models') = 'array'

			UNION ALL

			SELECT cmr.public_model AS model
			FROM composite_model_routes cmr
			WHERE cmr.deleted_at IS NULL AND cmr.enabled = TRUE
		)
		SELECT DISTINCT btrim(model) AS model
		FROM candidates
		WHERE model IS NOT NULL AND btrim(model) <> ''
		ORDER BY model
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	models := make([]string, 0, 64)
	for rows.Next() {
		var model string
		if err := rows.Scan(&model); err != nil {
			return nil, err
		}
		models = append(models, model)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return models, nil
}

// DeleteByUserID 删除该用户的全部免单模型（用户被删除时由外键级联，通常无需显式调用）。
func (r *userVipFreeModelRepository) DeleteByUserID(ctx context.Context, userID int64) error {
	_, err := r.sql.ExecContext(ctx,
		`DELETE FROM user_vip_free_models WHERE user_id = $1`, userID)
	return err
}
