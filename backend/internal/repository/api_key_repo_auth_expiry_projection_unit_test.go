package repository

import (
	"context"
	"testing"
	"time"

	"github.com/smarttoken-foundry/stf/internal/service"
	"github.com/stretchr/testify/require"
)

// 回归：GetByKeyForAuth 的用户投影必须带上 expires_at。
//
// 背景：api_key_auth 中间件用 apiKey.User.IsExpiredAt(now) 拦截过期账户，
// 而 User.IsExpiredAt 在 ExpiresAt == nil 时判定为「永不过期」。若该投影漏选
// expires_at 列，认证链路上就拿不到真实值，过期账户会被一路放行，且日志中
// 不会出现 USER_EXPIRED —— 属于静默失效，只有对着生产用量才能发现。
func TestAPIKeyRepository_GetByKeyForAuth_IncludesUserExpiresAt_SQLite(t *testing.T) {
	repo, client := newAPIKeyRepoSQLite(t)
	ctx := context.Background()
	user := mustCreateAPIKeyRepoUser(t, ctx, client, "getbykey-auth-expired-unit@test.com")

	past := time.Now().Add(-72 * time.Hour)
	_, err := client.User.UpdateOneID(user.ID).SetExpiresAt(past).Save(ctx)
	require.NoError(t, err)

	key := &service.APIKey{
		UserID: user.ID,
		Key:    "sk-getbykey-auth-expired-unit",
		Name:   "Expired User Key Unit",
		Status: service.StatusActive,
	}
	require.NoError(t, repo.Create(ctx, key))

	got, err := repo.GetByKeyForAuth(ctx, key.Key)
	require.NoError(t, err)
	require.NotNil(t, got.User)

	require.NotNil(t, got.User.ExpiresAt,
		"认证投影必须选中 user.expires_at，否则中间件的账户过期拦截会静默失效")
	require.True(t, got.User.IsExpiredAt(time.Now()),
		"expires_at 已过期 72 小时，IsExpiredAt 必须为 true")
}

// 对照：未设置 expires_at 的账户仍应被判定为「永不过期」，确保拦截不会误伤。
func TestAPIKeyRepository_GetByKeyForAuth_NilExpiresAtMeansNeverExpires_SQLite(t *testing.T) {
	repo, client := newAPIKeyRepoSQLite(t)
	ctx := context.Background()
	user := mustCreateAPIKeyRepoUser(t, ctx, client, "getbykey-auth-noexpiry-unit@test.com")

	key := &service.APIKey{
		UserID: user.ID,
		Key:    "sk-getbykey-auth-noexpiry-unit",
		Name:   "No Expiry Key Unit",
		Status: service.StatusActive,
	}
	require.NoError(t, repo.Create(ctx, key))

	got, err := repo.GetByKeyForAuth(ctx, key.Key)
	require.NoError(t, err)
	require.NotNil(t, got.User)
	require.Nil(t, got.User.ExpiresAt)
	require.False(t, got.User.IsExpiredAt(time.Now()), "expires_at 为空表示无限期，不应判定过期")
}
