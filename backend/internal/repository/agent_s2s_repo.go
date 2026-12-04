// 代理商下游系统接入（S2S）的仓储扩展：接入令牌 CRUD + 外部用户映射。
//
// 挂在 *AgentRepository 上（同一个 *sql.DB），不新增 wire 接线。
package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"
)

// ErrAgentTokenNotFound 令牌不存在或已吊销。
var ErrAgentTokenNotFound = errors.New("agent token not found")

// AgentAPIToken 代理商接入令牌（明文仅创建时返回一次，库存 SHA-256）。
type AgentAPIToken struct {
	ID          int64      `json:"id"`
	AgentUserID int64      `json:"agent_user_id"`
	Name        string     `json:"name"`
	TokenPrefix string     `json:"token_prefix"`
	Status      string     `json:"status"`
	LastUsedAt  *time.Time `json:"last_used_at"`
	CreatedAt   time.Time  `json:"created_at"`
	RevokedAt   *time.Time `json:"revoked_at"`
}

// ExternalRegisteredUser 外部系统注册用户的最小引用。
type ExternalRegisteredUser struct {
	UserID    int64     `json:"user_id"`
	Email     string    `json:"email"`
	Username  string    `json:"username"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

// IsUniqueViolation 判断是否为唯一性冲突（PG 23505）；constraint 为空时匹配任意唯一约束。
func IsUniqueViolation(err error, constraint string) bool {
	var pgErr *pq.Error
	if !errors.As(err, &pgErr) {
		return false
	}
	if pgErr.Code != "23505" {
		return false
	}
	return constraint == "" || pgErr.Constraint == constraint
}

// ── 接入令牌 ──────────────────────────────────────────────────────────────

// CreateAgentToken 写一条接入令牌（入库的是哈希与前缀，明文由调用方一次性返回）。
func (r *AgentRepository) CreateAgentToken(ctx context.Context, agentUserID int64, name, tokenHash, tokenPrefix string) (*AgentAPIToken, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	var tok AgentAPIToken
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO agent_api_tokens (agent_user_id, name, token_hash, token_prefix)
		VALUES ($1, $2, $3, $4)
		RETURNING id, agent_user_id, name, token_prefix, status, created_at`,
		agentUserID, name, tokenHash, tokenPrefix,
	).Scan(&tok.ID, &tok.AgentUserID, &tok.Name, &tok.TokenPrefix, &tok.Status, &tok.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &tok, nil
}

// ListAgentTokens 某代理商的全部接入令牌（新令牌在前；不含哈希）。
func (r *AgentRepository) ListAgentTokens(ctx context.Context, agentUserID int64) ([]AgentAPIToken, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, agent_user_id, name, token_prefix, status, last_used_at, created_at, revoked_at
		FROM agent_api_tokens
		WHERE agent_user_id = $1
		ORDER BY created_at DESC, id DESC`, agentUserID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]AgentAPIToken, 0, 4)
	for rows.Next() {
		var t AgentAPIToken
		if err := rows.Scan(&t.ID, &t.AgentUserID, &t.Name, &t.TokenPrefix, &t.Status, &t.LastUsedAt, &t.CreatedAt, &t.RevokedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RevokeAgentToken 吊销一条令牌（仅限该代理商自己的令牌；已吊销的幂等返回 nil）。
func (r *AgentRepository) RevokeAgentToken(ctx context.Context, agentUserID, tokenID int64) error {
	if r == nil || r.db == nil {
		return errors.New("nil agent repository")
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE agent_api_tokens
		SET status = 'revoked', revoked_at = COALESCE(revoked_at, NOW())
		WHERE id = $1 AND agent_user_id = $2`, tokenID, agentUserID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrAgentTokenNotFound
	}
	return nil
}

// FindActiveAgentTokenByHash 按哈希查一条**未吊销**的令牌。找不到返回 ErrAgentTokenNotFound。
func (r *AgentRepository) FindActiveAgentTokenByHash(ctx context.Context, tokenHash string) (*AgentAPIToken, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	var t AgentAPIToken
	err := r.db.QueryRowContext(ctx, `
		SELECT id, agent_user_id, name, token_prefix, status, last_used_at, created_at, revoked_at
		FROM agent_api_tokens
		WHERE token_hash = $1 AND status = 'active'`, tokenHash,
	).Scan(&t.ID, &t.AgentUserID, &t.Name, &t.TokenPrefix, &t.Status, &t.LastUsedAt, &t.CreatedAt, &t.RevokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAgentTokenNotFound
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// TouchAgentTokenLastUsed 记录最后使用时间（best-effort，鉴权路径异步调用）。
func (r *AgentRepository) TouchAgentTokenLastUsed(ctx context.Context, tokenID int64) error {
	if r == nil || r.db == nil {
		return errors.New("nil agent repository")
	}
	_, err := r.db.ExecContext(ctx, `UPDATE agent_api_tokens SET last_used_at = NOW() WHERE id = $1`, tokenID)
	return err
}

// IsActiveAgent 判断某用户是否为有效代理商（供接入令牌管理与 S2S 兜底校验）。
func (r *AgentRepository) IsActiveAgent(ctx context.Context, userID int64) (bool, error) {
	if r == nil || r.db == nil {
		return false, errors.New("nil agent repository")
	}
	var exists bool
	err := r.db.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM users
			WHERE id = $1 AND role = 'agent' AND deleted_at IS NULL
		)`, userID).Scan(&exists)
	return exists, err
}

// ── 外部用户映射 ──────────────────────────────────────────────────────────

// FindUserByExternalID 按（代理商，外部用户 ID）查找已同步的用户；不存在返回 (nil, nil)。
func (r *AgentRepository) FindUserByExternalID(ctx context.Context, agentID int64, externalUserID string) (*ExternalRegisteredUser, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	var u ExternalRegisteredUser
	err := r.db.QueryRowContext(ctx, `
		SELECT id, email, COALESCE(username, ''), status, created_at
		FROM users
		WHERE parent_agent_id = $1 AND external_user_id = $2 AND deleted_at IS NULL`, agentID, externalUserID,
	).Scan(&u.UserID, &u.Email, &u.Username, &u.Status, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// AttachExternalIdentity 把刚创建的用户归属到代理商并写入外部标识。
//
// 并发兜底：唯一索引 uniq_users_agent_external 会拦下第二个并发请求，
// 调用方据 IsUniqueViolation(err, "uniq_users_agent_external") 走补偿（软删本次新建的孤儿用户）。
func (r *AgentRepository) AttachExternalIdentity(ctx context.Context, userID, agentID int64, source, externalUserID string) error {
	if r == nil || r.db == nil {
		return errors.New("nil agent repository")
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE users
		SET parent_agent_id = $2, external_source = $3, external_user_id = $4, updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL AND parent_agent_id IS NULL`,
		userID, agentID, source, externalUserID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("user %d not found or already attributed", userID)
	}
	return nil
}

// SoftDeleteUser 补偿路径专用：软删并发冲突时多创建出来的用户，避免留下孤儿。
func (r *AgentRepository) SoftDeleteUser(ctx context.Context, userID int64) error {
	if r == nil || r.db == nil {
		return errors.New("nil agent repository")
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE users SET deleted_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL`, userID)
	return err
}
