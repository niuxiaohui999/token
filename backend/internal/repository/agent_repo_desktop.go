package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ErrDesktopAuthCodeInvalid 授权码无效：不存在 / 已用过 / 已过期 / device_id 不匹配。
// 四种情况对外统一成一个错误，避免泄露「这个码曾经存在」。
var ErrDesktopAuthCodeInvalid = errors.New("desktop auth code invalid or expired")

// DesktopAuthCode 一次授权码兑换回来的载荷（不含 code 本身）。
type DesktopAuthCode struct {
	UserID      int64
	AppName     string
	RedirectURI string
}

// DesktopAuthorization 一台已授权设备。
type DesktopAuthorization struct {
	ID         int64
	UserID     int64
	DeviceID   string
	AppName    string
	APIKeyID   *int64
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// CreateDesktopAuthCode 落一条授权码（只存 SHA-256），ttl 后自然失效。
//
// 顺手清理已过期超过 1 小时的行：这张表只承担"5 分钟内的一次性凭证"，
// 没必要单独做定时任务，写入时捎带清理即可（每行 < 200 字节）。
func (r *AgentRepository) CreateDesktopAuthCode(
	ctx context.Context,
	codeHash string,
	userID int64,
	deviceID, appName, redirectURI string,
	ttl time.Duration,
) error {
	if r == nil || r.db == nil {
		return errors.New("agent repository is not configured")
	}
	if _, err := r.db.ExecContext(ctx, `
		DELETE FROM desktop_auth_codes WHERE expires_at < NOW() - INTERVAL '1 hour'
	`); err != nil {
		// 清理失败不影响主流程（表很小）
		_ = err
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO desktop_auth_codes (code_hash, user_id, device_id, app_name, redirect_uri, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, codeHash, userID, deviceID, appName, redirectURI, time.Now().Add(ttl))
	return err
}

// ConsumeDesktopAuthCode 原子消费一枚授权码。
//
// 用 UPDATE ... RETURNING 保证「校验 + 置已用」在同一条语句里完成：
// 并发兑换时只有第一个请求能拿到行，第二个 affected=0 ⇒ 返回 ErrDesktopAuthCodeInvalid。
func (r *AgentRepository) ConsumeDesktopAuthCode(ctx context.Context, codeHash, deviceID string) (*DesktopAuthCode, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("agent repository is not configured")
	}
	var out DesktopAuthCode
	err := r.db.QueryRowContext(ctx, `
		UPDATE desktop_auth_codes
		SET used_at = NOW()
		WHERE code_hash = $1
		  AND device_id = $2
		  AND used_at IS NULL
		  AND expires_at > NOW()
		RETURNING user_id, app_name, redirect_uri
	`, codeHash, deviceID).Scan(&out.UserID, &out.AppName, &out.RedirectURI)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDesktopAuthCodeInvalid
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// GetActiveDesktopAuthorization 取该用户在该设备上的有效授权（未撤销）。
// 没有则返回 (nil, nil)。
func (r *AgentRepository) GetActiveDesktopAuthorization(ctx context.Context, userID int64, deviceID string) (*DesktopAuthorization, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("agent repository is not configured")
	}
	var (
		out       DesktopAuthorization
		apiKeyID  sql.NullInt64
		lastUsed  sql.NullTime
	)
	err := r.db.QueryRowContext(ctx, `
		SELECT id, user_id, device_id, app_name, api_key_id, created_at, last_used_at
		FROM desktop_authorizations
		WHERE user_id = $1 AND device_id = $2 AND revoked_at IS NULL
		LIMIT 1
	`, userID, deviceID).Scan(
		&out.ID, &out.UserID, &out.DeviceID, &out.AppName, &apiKeyID, &out.CreatedAt, &lastUsed,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if apiKeyID.Valid {
		out.APIKeyID = &apiKeyID.Int64
	}
	if lastUsed.Valid {
		out.LastUsedAt = &lastUsed.Time
	}
	return &out, nil
}

// UpsertDesktopAuthorization 记录/更新「该用户该设备 → 最新一枚 Key」的映射。
// 先 UPDATE 命中有效行，未命中再 INSERT（避开 partial unique index 的 ON CONFLICT 语法限制）。
func (r *AgentRepository) UpsertDesktopAuthorization(ctx context.Context, userID, apiKeyID int64, deviceID, appName string) error {
	if r == nil || r.db == nil {
		return errors.New("agent repository is not configured")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE desktop_authorizations
		SET api_key_id = $1, app_name = $2, last_used_at = NOW()
		WHERE user_id = $3 AND device_id = $4 AND revoked_at IS NULL
	`, apiKeyID, appName, userID, deviceID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO desktop_authorizations (user_id, device_id, app_name, api_key_id, last_used_at)
			VALUES ($1, $2, $3, $4, NOW())
		`, userID, deviceID, appName, apiKeyID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RevokeDesktopAuthorization 撤销某设备的授权记录（Key 由调用方另行删除）。
func (r *AgentRepository) RevokeDesktopAuthorization(ctx context.Context, userID, authorizationID int64) error {
	if r == nil || r.db == nil {
		return errors.New("agent repository is not configured")
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE desktop_authorizations
		SET revoked_at = NOW()
		WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL
	`, authorizationID, userID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}
