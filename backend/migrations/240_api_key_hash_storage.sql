-- API Key 哈希化存储（安全加固 H-1，2026-09-14）。
--
-- 背景：api_keys.key 此前存明文，拖库/备份泄露即等于全部用户凭据泄露。
-- 本迁移后：
--   key        = SHA-256(明文key) 的 hex（64 字符），认证用 sha256(请求key) 等值匹配
--   key_prefix = 明文前 12 字符（如 sk-1a2b3c4d），仅用于列表展示与运维日志快照，
--                不可用于认证；明文本身不再落库，仅在创建响应中返回一次。
--
-- 与 Go 侧 HashAPIKey() 规则一致：hex(sha256(utf8(明文)))。
-- 幂等保护：key 长度 ≠ 64 的行才做哈希（新格式恰为 64 hex）。
-- 极端边界：若存量自定义 key 恰好 64 字符长，本迁移跳过它——该 key 会因
-- 认证查不到而失效，用户重建即可（64 字符自定义 key 概率极低，可接受）。

ALTER TABLE api_keys
    ADD COLUMN IF NOT EXISTS key_prefix VARCHAR(32) NOT NULL DEFAULT '';

UPDATE api_keys
SET key_prefix = left(key, 12)
WHERE key_prefix = '' AND length(key) <> 64;

UPDATE api_keys
SET key = encode(sha256(key::bytea), 'hex')
WHERE length(key) <> 64;

COMMENT ON COLUMN api_keys.key IS
    'SHA-256 hex of the raw API key; plaintext is never stored (since 240_api_key_hash_storage)';
COMMENT ON COLUMN api_keys.key_prefix IS
    'First 12 chars of the raw API key, display/ops-log only, not usable for auth';
