//go:build unit

package service

import (
	"context"
	"html"
	"testing"

	"github.com/stretchr/testify/require"
)

// 2026-10-15 起：同一用户下 key 名称唯一（重名在确认时被拦下并提示）。
// 这些用例锁住四件事：改名撞名被拦且不写库、排除自身（原名未改可保存）、
// ensureNameAvailable 的口径（转义名 + 用户隔离 + excludeID 语义）、旧 fake 无此能力时不误伤。

// nameDupAPIKeyRepoStub 以「已知 key 全集」精确模拟 ExistsNameForUser 的真实语义：
// 同 user_id、name 相同、且 id != excludeID 即视为重名。
type nameDupAPIKeyRepoStub struct {
	quotaBaseAPIKeyRepoStub
	keys         []*APIKey
	updateFields []APIKeyUpdateFields
}

func (s *nameDupAPIKeyRepoStub) ExistsNameForUser(_ context.Context, userID int64, name string, excludeID int64) (bool, error) {
	for _, k := range s.keys {
		if k.UserID != userID || k.ID == excludeID {
			continue
		}
		if k.Name == name {
			return true, nil
		}
	}
	return false, nil
}

func (s *nameDupAPIKeyRepoStub) GetByID(context.Context, int64) (*APIKey, error) {
	clone := *s.keys[0]
	return &clone, nil
}

func (s *nameDupAPIKeyRepoStub) Update(_ context.Context, _ *APIKey, fields APIKeyUpdateFields) error {
	s.updateFields = append(s.updateFields, fields)
	return nil
}

func newNameDupService(keys ...*APIKey) (*APIKeyService, *nameDupAPIKeyRepoStub) {
	repo := &nameDupAPIKeyRepoStub{keys: keys}
	return &APIKeyService{apiKeyRepo: repo}, repo
}

func TestAPIKeyNameDuplicate_UpdateRejectsTakenName(t *testing.T) {
	svc, repo := newNameDupService(
		&APIKey{ID: 1, UserID: 7, Key: "sk-a", Name: "mine", Status: StatusActive},
		&APIKey{ID: 2, UserID: 7, Key: "sk-b", Name: html.EscapeString("trae"), Status: StatusActive},
	)

	name := "trae"
	_, err := svc.Update(context.Background(), 1, 7, UpdateAPIKeyRequest{Name: &name})
	require.ErrorIs(t, err, ErrAPIKeyNameDuplicate)
	require.Empty(t, repo.updateFields, "被拦截时不得写库")
}

func TestAPIKeyNameDuplicate_UpdateAllowsOwnName(t *testing.T) {
	svc, repo := newNameDupService(
		&APIKey{ID: 1, UserID: 7, Key: "sk-a", Name: "mine", Status: StatusActive},
		&APIKey{ID: 2, UserID: 7, Key: "sk-b", Name: "other", Status: StatusActive},
	)

	name := "mine" // 原名未改：排除自身后不冲突，放行
	_, err := svc.Update(context.Background(), 1, 7, UpdateAPIKeyRequest{Name: &name})
	require.NoError(t, err)
	require.Len(t, repo.updateFields, 1)
	require.True(t, repo.updateFields[0].Name)
}

func TestAPIKeyNameDuplicate_UserScopeIsolated(t *testing.T) {
	svc, _ := newNameDupService(
		&APIKey{ID: 1, UserID: 7, Key: "sk-a", Name: "mine", Status: StatusActive},
		&APIKey{ID: 2, UserID: 9, Key: "sk-b", Name: html.EscapeString("trae"), Status: StatusActive},
	)

	// 用户 7 想用 "trae"：重名只看同一用户，用户 9 的 key 不影响
	name := "trae"
	_, err := svc.Update(context.Background(), 1, 7, UpdateAPIKeyRequest{Name: &name})
	require.NoError(t, err)
}

func TestAPIKeyNameDuplicate_EnsureNameAvailableSemantics(t *testing.T) {
	svc, _ := newNameDupService(
		&APIKey{ID: 1, UserID: 7, Key: "sk-a", Name: "mine"},
		&APIKey{ID: 2, UserID: 7, Key: "sk-b", Name: html.EscapeString("trae")},
	)
	escapedTrae := html.EscapeString("trae")

	// 创建场景（excludeID=0）：撞名被拦
	require.ErrorIs(t, svc.ensureNameAvailable(context.Background(), 7, escapedTrae, 0), ErrAPIKeyNameDuplicate)
	// 改名场景：excludeID 指向撞名的那个 key（key2 自己改名成 trae）→ 排除后放行
	require.NoError(t, svc.ensureNameAvailable(context.Background(), 7, escapedTrae, 2))
	// excludeID 指向别的 key（key1 改成 trae）→ 仍撞 key2
	require.ErrorIs(t, svc.ensureNameAvailable(context.Background(), 7, escapedTrae, 1), ErrAPIKeyNameDuplicate)
	// 用户隔离：别的用户用 "trae" 不受影响
	require.NoError(t, svc.ensureNameAvailable(context.Background(), 8, escapedTrae, 0))
}

func TestAPIKeyNameDuplicate_RepoWithoutCheckerSkipsValidation(t *testing.T) {
	// 兼容旧 fake：仓储未实现可选能力时校验静默跳过，不得 panic/误伤
	repo := &updateFieldsAPIKeyRepoStub{
		key: &APIKey{ID: 1, UserID: 7, Key: "sk-a", Name: "before", Status: StatusActive},
	}
	svc := &APIKeyService{apiKeyRepo: repo}
	name := "anything"
	_, err := svc.Update(context.Background(), 1, 7, UpdateAPIKeyRequest{Name: &name})
	require.NoError(t, err)
}
