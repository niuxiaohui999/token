//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	infraerrors "github.com/smarttoken-foundry/stf/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

// 2026-09-12 二开决策（统一路由）：resolveRequiredGroupID 已不在 Create 链路
// （无分组 key 走统一路由全池），函数保留供回滚。GetAvailableGroups 自
// v0.2.16「分组全可见」起返回全部活跃分组（不再按用户 AllowedGroups 过滤），
// 因此本测试按「ListActive 返回什么，候选就是什么」的新口径断言。
func TestResolveRequiredGroupID(t *testing.T) {
	ctx := context.Background()

	newService := func(groups []Group, groupErr error) *APIKeyService {
		return &APIKeyService{
			userRepo:    &visibilityUserRepo{user: &User{ID: 1}},
			userSubRepo: &visibilitySubRepo{},
			groupRepo:   &visibilityGroupRepo{groups: groups, err: groupErr},
		}
	}

	t.Run("auto_binds_the_only_available_group", func(t *testing.T) {
		svc := newService([]Group{{ID: 2}}, nil)

		groupID, err := svc.resolveRequiredGroupID(ctx, 1)

		require.NoError(t, err)
		require.EqualValues(t, 2, groupID)
	})

	t.Run("rejects_when_no_group_is_available", func(t *testing.T) {
		svc := newService(nil, nil)

		groupID, err := svc.resolveRequiredGroupID(ctx, 1)

		require.ErrorIs(t, err, ErrGroupRequired)
		require.Zero(t, groupID)
	})

	t.Run("rejects_when_several_groups_are_available", func(t *testing.T) {
		svc := newService([]Group{{ID: 2}, {ID: 3}}, nil)

		groupID, err := svc.resolveRequiredGroupID(ctx, 1)

		require.ErrorIs(t, err, ErrGroupRequired)
		require.Zero(t, groupID)
	})

	t.Run("propagates_repository_failure", func(t *testing.T) {
		failure := errors.New("repository unavailable")
		svc := newService(nil, failure)

		groupID, err := svc.resolveRequiredGroupID(ctx, 1)

		require.ErrorIs(t, err, failure)
		require.Zero(t, groupID)
	})

	t.Run("error_is_a_bad_request", func(t *testing.T) {
		svc := newService(nil, nil)

		_, err := svc.resolveRequiredGroupID(ctx, 1)

		require.ErrorIs(t, err, ErrGroupRequired)
		require.True(t, infraerrors.IsBadRequest(err), "clients must receive a 400 for a missing group")
	})
}
