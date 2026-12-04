//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// DeactivateAccount 的契约：只做「标记」，不做物理删除。
// 关键断言是写入掩码必须**只含** Status 与 DeletedAt 两列 ——
// 掩码漏了就不会落库，掩码多了会顺手覆盖并发写入的其它字段。
func TestDeactivateAccount_Success(t *testing.T) {
	var updated *User
	repo := &mockUserRepo{
		getByIDUser: &User{ID: 7, Email: "u@example.com", Role: RoleUser, Status: StatusActive},
		updateFn: func(_ context.Context, u *User) error {
			updated = u
			return nil
		},
	}
	cache := &mockAuthCacheInvalidator{}
	svc := NewUserService(repo, nil, cache, nil)

	err := svc.DeactivateAccount(context.Background(), 7)
	require.NoError(t, err)

	require.Equal(t, 1, repo.updateCalls, "应恰好写库一次")
	require.Len(t, repo.updateFields, 1)
	require.True(t, repo.updateFields[0].Status, "掩码需含 Status")
	require.True(t, repo.updateFields[0].DeletedAt, "掩码需含 DeletedAt")
	require.False(t, repo.updateFields[0].PasswordHash, "不得顺带改写密码等无关列")

	require.NotNil(t, updated, "应把更新后的用户传给仓储")
	require.Equal(t, StatusDisabled, updated.Status, "状态应置为 disabled")
	require.NotNil(t, updated.DeletedAt, "应写入 deleted_at 标记为已注销")

	require.Equal(t, []int64{7}, cache.invalidatedUserIDs, "应失效该用户名下的 API Key 鉴权缓存")
}

func TestDeactivateAccount_AdminRejected(t *testing.T) {
	repo := &mockUserRepo{
		getByIDUser: &User{ID: 1, Email: "admin@example.com", Role: RoleAdmin, Status: StatusActive},
	}
	cache := &mockAuthCacheInvalidator{}
	svc := NewUserService(repo, nil, cache, nil)

	err := svc.DeactivateAccount(context.Background(), 1)
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrAdminCannotSelfDeactivate), "管理员自助注销应被拒绝，实际: %v", err)

	require.Equal(t, 0, repo.updateCalls, "被拒绝时不得写库")
	require.Empty(t, cache.invalidatedUserIDs)
}

func TestDeactivateAccount_AlreadyDeactivatedByStatus(t *testing.T) {
	repo := &mockUserRepo{
		getByIDUser: &User{ID: 9, Email: "u@example.com", Role: RoleUser, Status: StatusDisabled},
	}
	svc := NewUserService(repo, nil, nil, nil)

	err := svc.DeactivateAccount(context.Background(), 9)
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrAccountAlreadyDeactivated), "重复注销应报错，实际: %v", err)
	require.Equal(t, 0, repo.updateCalls)
}

func TestDeactivateAccount_AlreadyDeactivatedByDeletedAt(t *testing.T) {
	deletedAt := time.Now()
	repo := &mockUserRepo{
		getByIDUser: &User{ID: 10, Email: "u@example.com", Role: RoleUser, Status: StatusActive, DeletedAt: &deletedAt},
	}
	svc := NewUserService(repo, nil, nil, nil)

	err := svc.DeactivateAccount(context.Background(), 10)
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrAccountAlreadyDeactivated), "已置 deleted_at 的账号不得重复注销，实际: %v", err)
	require.Equal(t, 0, repo.updateCalls)
}

func TestDeactivateAccount_UserNotFound(t *testing.T) {
	repo := &mockUserRepo{getByIDErr: ErrUserNotFound}
	svc := NewUserService(repo, nil, nil, nil)

	err := svc.DeactivateAccount(context.Background(), 404)
	require.Error(t, err, "用户不存在应报错")
	require.Equal(t, 0, repo.updateCalls)
}
