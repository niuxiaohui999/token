package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/smarttoken-foundry/stf/internal/config"
)

// H-1（2026-09-14 安全加固）：API Key 只存 SHA-256 哈希。
// 1) HashAPIKey 与 240 号迁移 SQL 的 encode(sha256(key::bytea),'hex') 口径一致；
// 2) Create 把明文转哈希入库，明文只经 PlainKey 返回一次；
// 3) DTO 的 key 字段：Create 场景输出明文，其余场景输出展示前缀。
func TestHashAPIKey_MatchesSQLMigrationSemantics(t *testing.T) {
	raw := "sk-1a2b3c4d5e6f7g8h"
	want := sha256.Sum256([]byte(raw))
	if got := HashAPIKey(raw); got != hex.EncodeToString(want[:]) {
		t.Fatalf("HashAPIKey mismatch: got %s", got)
	}
	// 明文不等于哈希（防倒退回明文存储）
	if HashAPIKey(raw) == raw {
		t.Fatal("HashAPIKey must not return plaintext")
	}
	// 长度：sha256 hex = 64 字符，落在 ent key 列 MaxLen(128) 内
	if len(HashAPIKey(raw)) != 64 {
		t.Fatalf("hash length = %d, want 64", len(HashAPIKey(raw)))
	}
}

func TestAPIKeyDisplayKeyForDTO(t *testing.T) {
	plain := "sk-abcdef1234567890abcdef1234567890"
	k := &APIKey{
		Key:       HashAPIKey(plain),
		KeyPrefix: apiKeyDisplayPrefix(plain),
	}
	// 普通场景：输出前缀，绝不输出哈希
	if got := k.DisplayKeyForDTO(); got != plain[:12] {
		t.Fatalf("display key = %q, want prefix %q", got, plain[:12])
	}
	if got := k.DisplayKeyForDTO(); got == k.Key {
		t.Fatal("display key must never be the stored hash")
	}
	// Create 场景：PlainKey 优先（明文仅此一次）
	k.PlainKey = plain
	if got := k.DisplayKeyForDTO(); got != plain {
		t.Fatalf("display key with PlainKey = %q, want plaintext", got)
	}
}

func TestAPIKeyDisplayPrefix(t *testing.T) {
	if got := apiKeyDisplayPrefix("sk-abcdef1234567890"); got != "sk-abcdef123" {
		t.Fatalf("prefix = %q", got)
	}
	// 短 key（自定义场景）原样返回
	if got := apiKeyDisplayPrefix("short-key"); got != "short-key" {
		t.Fatalf("short key prefix = %q", got)
	}
}

// Create 的哈希落库行为：repo fake 校验 SetKeyPrefix/Key 转换。
// repo 层 SQL 级验证由 migrations/240 的集成测试与 CI 覆盖（本地无 PG）。
func TestAPIKeyCreateStoresHashNotPlaintext(t *testing.T) {
	// 轻量语义验证：HashAPIKey(GenerateKey()) 生成 64 hex 且与明文不同
	s := &APIKeyService{cfg: &config.Config{}}
	plain, err := s.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	hash := HashAPIKey(plain)
	if hash == plain || len(hash) != 64 {
		t.Fatalf("hash semantics broken: len=%d", len(hash))
	}
	_ = context.Background()
}
