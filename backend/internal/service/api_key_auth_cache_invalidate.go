package service

import "context"

// InvalidateAuthCacheByKey 清除指定 API Key 的认证缓存。
// H-1 之后本方法仅接受「明文 key」（内部 sha256 得到缓存键）；
// 手上只有 DB 存储值（哈希）时请用 InvalidateAuthCacheByStoredKey。
func (s *APIKeyService) InvalidateAuthCacheByKey(ctx context.Context, key string) {
	if key == "" {
		return
	}
	cacheKey := s.authCacheKey(key)
	s.deleteAuthCache(ctx, cacheKey)
}

// InvalidateAuthCacheByStoredKey 清除指定 API Key 的认证缓存。
// 参数为 DB api_keys.key 存储值（= sha256(明文) = 缓存键本身），不再二次哈希。
// 认证缓存键恒为 sha256(明文)：GetByKey 侧用 authCacheKey(明文)，存储侧的哈希
// 值与其相等，两条路径汇合到同一个缓存条目。
func (s *APIKeyService) InvalidateAuthCacheByStoredKey(ctx context.Context, storedKey string) {
	if storedKey == "" {
		return
	}
	s.deleteAuthCache(ctx, storedKey)
}

// InvalidateAuthCacheByUserID 清除用户相关的 API Key 认证缓存
func (s *APIKeyService) InvalidateAuthCacheByUserID(ctx context.Context, userID int64) {
	if userID <= 0 {
		return
	}
	keys, err := s.apiKeyRepo.ListKeysByUserID(ctx, userID)
	if err != nil {
		return
	}
	s.deleteAuthCacheByKeys(ctx, keys)
}

// InvalidateAuthCacheByGroupID 清除分组相关的 API Key 认证缓存
func (s *APIKeyService) InvalidateAuthCacheByGroupID(ctx context.Context, groupID int64) {
	if groupID <= 0 {
		return
	}
	keys, err := s.apiKeyRepo.ListKeysByGroupID(ctx, groupID)
	if err != nil {
		return
	}
	s.deleteAuthCacheByKeys(ctx, keys)
}

// deleteAuthCacheByKeys 的入参来自 repo（api_keys.key 存储值 = 哈希），
// 哈希值即缓存键，直接删除。
func (s *APIKeyService) deleteAuthCacheByKeys(ctx context.Context, keys []string) {
	if len(keys) == 0 {
		return
	}
	for _, key := range keys {
		if key == "" {
			continue
		}
		s.deleteAuthCache(ctx, key)
	}
}
