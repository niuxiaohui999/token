// 导出记录（export_jobs）的仓储实现（原生 SQL）。
//
// 只负责元数据；文件读写由 service 层编排（仓储不做 IO）。
package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/smarttoken-foundry/stf/internal/service"
)

type exportJobRepository struct {
	sql *sql.DB
}

// NewExportJobRepository 构造导出记录仓储。
func NewExportJobRepository(sqlDB *sql.DB) service.ExportJobRepository {
	return &exportJobRepository{sql: sqlDB}
}

func (r *exportJobRepository) Create(ctx context.Context, job *service.ExportJob) error {
	if r == nil || r.sql == nil {
		return errors.New("nil export job repository")
	}
	params, err := json.Marshal(job.Params)
	if err != nil {
		return fmt.Errorf("marshal export params: %w", err)
	}
	return r.sql.QueryRowContext(ctx, `
		INSERT INTO export_jobs
			(user_id, kind, file_name, file_size, row_count, params, storage_path, status, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id
	`, job.UserID, job.Kind, job.FileName, job.FileSize, job.RowCount, params, job.StoragePath,
		job.Status, job.CreatedAt, job.ExpiresAt).Scan(&job.ID)
}

func (r *exportJobRepository) ListByUser(ctx context.Context, userID int64, offset, limit int) ([]service.ExportJob, int64, error) {
	if r == nil || r.sql == nil {
		return nil, 0, errors.New("nil export job repository")
	}
	var total int64
	if err := r.sql.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM export_jobs WHERE user_id = $1`, userID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count export jobs: %w", err)
	}

	rows, err := r.sql.QueryContext(ctx, `
		SELECT id, user_id, kind, file_name, file_size, row_count, params, storage_path, status, created_at, expires_at
		FROM export_jobs
		WHERE user_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2 OFFSET $3
	`, userID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list export jobs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	jobs := make([]service.ExportJob, 0, limit)
	for rows.Next() {
		job, err := scanExportJob(rows)
		if err != nil {
			return nil, 0, err
		}
		jobs = append(jobs, *job)
	}
	return jobs, total, rows.Err()
}

func (r *exportJobRepository) GetByID(ctx context.Context, id int64) (*service.ExportJob, error) {
	if r == nil || r.sql == nil {
		return nil, errors.New("nil export job repository")
	}
	job, err := scanExportJob(r.sql.QueryRowContext(ctx, `
		SELECT id, user_id, kind, file_name, file_size, row_count, params, storage_path, status, created_at, expires_at
		FROM export_jobs WHERE id = $1
	`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrExportExpired
	}
	if err != nil {
		return nil, fmt.Errorf("get export job: %w", err)
	}
	return job, nil
}

func (r *exportJobRepository) DeleteByID(ctx context.Context, id int64) error {
	if r == nil || r.sql == nil {
		return errors.New("nil export job repository")
	}
	_, err := r.sql.ExecContext(ctx, `DELETE FROM export_jobs WHERE id = $1`, id)
	return err
}

func (r *exportJobRepository) ListExpiredByUser(ctx context.Context, userID int64, now time.Time) ([]service.ExportJob, error) {
	if r == nil || r.sql == nil {
		return nil, errors.New("nil export job repository")
	}
	rows, err := r.sql.QueryContext(ctx, `
		SELECT id, user_id, kind, file_name, file_size, row_count, params, storage_path, status, created_at, expires_at
		FROM export_jobs
		WHERE user_id = $1 AND expires_at < $2
		LIMIT 200
	`, userID, now)
	if err != nil {
		return nil, fmt.Errorf("list expired export jobs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	jobs := make([]service.ExportJob, 0, 8)
	for rows.Next() {
		job, err := scanExportJob(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, *job)
	}
	return jobs, rows.Err()
}

// exportJobScanner 兼容 *sql.Row 与 *sql.Rows 两种扫描来源。
type exportJobScanner interface {
	Scan(dest ...any) error
}

func scanExportJob(src exportJobScanner) (*service.ExportJob, error) {
	var (
		job      service.ExportJob
		rawParms []byte
	)
	if err := src.Scan(&job.ID, &job.UserID, &job.Kind, &job.FileName, &job.FileSize, &job.RowCount,
		&rawParms, &job.StoragePath, &job.Status, &job.CreatedAt, &job.ExpiresAt); err != nil {
		return nil, err
	}
	job.KindLabel = service.ExportKindLabel(job.Kind)
	if len(rawParms) > 0 {
		_ = json.Unmarshal(rawParms, &job.Params)
	}
	return &job, nil
}
