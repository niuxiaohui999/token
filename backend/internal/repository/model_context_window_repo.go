package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/smarttoken-foundry/stf/internal/service"
)

// modelContextWindowRepository 模型上下文窗口登记仓储（表 model_context_windows，迁移 261）。
//
// 表极小（每模型一行，几十行封顶），无软删除：热路径只读 List 走服务层 60s 缓存，
// 管理端低频写（Upsert/Delete）。
type modelContextWindowRepository struct {
	sql sqlExecutor
}

// NewModelContextWindowRepository 创建仓储。
func NewModelContextWindowRepository(sqlDB *sql.DB) service.ModelContextWindowRepository {
	return &modelContextWindowRepository{sql: sqlDB}
}

// List 全量返回（表极小；服务层缓存，热路径不直接触库）。
func (r *modelContextWindowRepository) List(ctx context.Context) ([]service.ModelContextWindow, error) {
	rows, err := r.sql.QueryContext(ctx, `
		SELECT model, context_window, max_output_tokens, updated_at
		FROM model_context_windows
		ORDER BY model
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.ModelContextWindow, 0, 32)
	for rows.Next() {
		var it service.ModelContextWindow
		var maxOut sql.NullInt64
		if err := rows.Scan(&it.Model, &it.ContextWindow, &maxOut, &it.UpdatedAt); err != nil {
			return nil, err
		}
		if maxOut.Valid {
			v := int(maxOut.Int64)
			it.MaxOutputTokens = &v
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// Upsert 登记/更新一个模型的窗口。model 统一小写去空格；maxOutputTokens 为 nil 时清空硬上限。
func (r *modelContextWindowRepository) Upsert(ctx context.Context, model string, contextWindow int, maxOutputTokens *int) error {
	key := strings.ToLower(strings.TrimSpace(model))
	if key == "" || contextWindow <= 0 {
		return errors.New("invalid model context window entry")
	}
	var maxOut any
	if maxOutputTokens != nil && *maxOutputTokens > 0 {
		maxOut = *maxOutputTokens
	}
	_, err := r.sql.ExecContext(ctx, `
		INSERT INTO model_context_windows (model, context_window, max_output_tokens)
		VALUES ($1, $2, $3)
		ON CONFLICT (model) DO UPDATE
		SET context_window    = EXCLUDED.context_window,
		    max_output_tokens = EXCLUDED.max_output_tokens,
		    updated_at        = NOW()
	`, key, contextWindow, maxOut)
	return err
}

// Delete 删除一个模型的登记（从此该模型不做预检）。
func (r *modelContextWindowRepository) Delete(ctx context.Context, model string) error {
	key := strings.ToLower(strings.TrimSpace(model))
	_, err := r.sql.ExecContext(ctx, `DELETE FROM model_context_windows WHERE model = $1`, key)
	return err
}
