package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/smarttoken-foundry/stf/internal/service"
)

// realnameRepository 实名认证记录的持久化实现（原生 SQL，避免改动 ent schema）。
type realnameRepository struct {
	db *sql.DB
}

// NewRealnameRepository 构造仓储。
func NewRealnameRepository(db *sql.DB) service.RealnameVerificationRepository {
	return &realnameRepository{db: db}
}

// InsertVerification 写入一条 pending 记录，返回自增 ID。
func (r *realnameRepository) InsertVerification(ctx context.Context, rec *service.RealnameVerificationRecord) (int64, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("realname repository not initialized")
	}
	if rec == nil {
		return 0, errors.New("nil realname record")
	}
	const q = `
		INSERT INTO realname_verifications (
			user_id, provider, provider_txn_id, status, request_id,
			failure_code, failure_msg, client_ip, user_agent
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id
	`
	var id int64
	err := r.db.QueryRowContext(ctx, q,
		rec.UserID,
		rec.Provider,
		rec.ProviderTxnID,
		rec.Status,
		rec.RequestID,
		rec.FailureCode,
		rec.FailureMsg,
		rec.ClientIP,
		rec.UserAgent,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insert realname verification: %w", err)
	}
	return id, nil
}

// UpdateVerificationResult 回填核验结论。
func (r *realnameRepository) UpdateVerificationResult(
	ctx context.Context,
	id int64,
	status, providerTxnID, failureCode, failureMsg string,
	verifiedAt *time.Time,
) error {
	if r == nil || r.db == nil {
		return errors.New("realname repository not initialized")
	}
	const q = `
		UPDATE realname_verifications
		SET status = $2,
		    provider_txn_id = $3,
		    failure_code = $4,
		    failure_msg = $5,
		    verified_at = $6
		WHERE id = $1
	`
	if _, err := r.db.ExecContext(ctx, q, id, status, providerTxnID, failureCode, failureMsg, verifiedAt); err != nil {
		return fmt.Errorf("update realname verification: %w", err)
	}
	return nil
}

// GetUserVerifiedAt 读取用户的实名标记；未实名返回 (nil, nil)。
func (r *realnameRepository) GetUserVerifiedAt(ctx context.Context, userID int64) (*time.Time, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("realname repository not initialized")
	}
	var at sql.NullTime
	err := r.db.QueryRowContext(ctx,
		`SELECT realname_verified_at FROM users WHERE id = $1 AND deleted_at IS NULL`,
		userID,
	).Scan(&at)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("get realname verified at: %w", err)
	}
	if !at.Valid {
		return nil, nil
	}
	t := at.Time
	return &t, nil
}

// MarkUserVerified 写入用户的实名标记（幂等：已实名则不覆盖首次时间）。
func (r *realnameRepository) MarkUserVerified(ctx context.Context, userID int64, at time.Time) error {
	if r == nil || r.db == nil {
		return errors.New("realname repository not initialized")
	}
	_, err := r.db.ExecContext(ctx,
		`UPDATE users SET realname_verified_at = COALESCE(realname_verified_at, $2) WHERE id = $1`,
		userID, at.UTC(),
	)
	if err != nil {
		return fmt.Errorf("mark user realname verified: %w", err)
	}
	return nil
}

const realnameRecordColumns = `id, user_id, provider, provider_txn_id, status, request_id,
	failure_code, failure_msg, client_ip, user_agent, created_at, verified_at`

func scanRealnameRecords(rows *sql.Rows) ([]service.RealnameVerificationRecord, error) {
	defer func() { _ = rows.Close() }()
	out := make([]service.RealnameVerificationRecord, 0)
	for rows.Next() {
		var rec service.RealnameVerificationRecord
		var verifiedAt sql.NullTime
		if err := rows.Scan(
			&rec.ID, &rec.UserID, &rec.Provider, &rec.ProviderTxnID, &rec.Status, &rec.RequestID,
			&rec.FailureCode, &rec.FailureMsg, &rec.ClientIP, &rec.UserAgent, &rec.CreatedAt, &verifiedAt,
		); err != nil {
			return nil, fmt.Errorf("scan realname record: %w", err)
		}
		if verifiedAt.Valid {
			t := verifiedAt.Time
			rec.VerifiedAt = &t
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate realname records: %w", err)
	}
	return out, nil
}

// ListUserVerifications 查询某用户的核验记录（倒序）。
func (r *realnameRepository) ListUserVerifications(ctx context.Context, userID int64, limit int) ([]service.RealnameVerificationRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("realname repository not initialized")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM realname_verifications
		WHERE user_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2`, realnameRecordColumns), userID, limit)
	if err != nil {
		return nil, fmt.Errorf("list user realname verifications: %w", err)
	}
	return scanRealnameRecords(rows)
}

// ListVerifications 管理端查询核验记录（可按状态与用户过滤）。
func (r *realnameRepository) ListVerifications(ctx context.Context, status string, userID int64, limit, offset int) ([]service.RealnameVerificationRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("realname repository not initialized")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	// status / userID 为空或 0 时不过滤，保持单条 SQL 便于索引复用。
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM realname_verifications
		WHERE ($1 = '' OR status = $1)
		  AND ($2 = 0 OR user_id = $2)
		ORDER BY created_at DESC, id DESC
		LIMIT $3 OFFSET $4`, realnameRecordColumns), status, userID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list realname verifications: %w", err)
	}
	return scanRealnameRecords(rows)
}
