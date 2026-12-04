-- 252_agent_s2s_integration.sql
-- 代理商下游系统接入（Server-to-Server 开号发 Key）。
--
-- 场景：下游客户自有系统，其最终用户在其系统注册时，用**代理商接入令牌**调用 STF：
--   建 STF 子用户（挂在该代理商名下）+ 签发默认 API Key，一步返回。
--
-- 本迁移落两件地基：
--   1) users 增加「外部用户映射」列 —— (parent_agent_id, external_user_id) 唯一，
--      作为客户系统重试的幂等键，防止网络抖动开出重复用户；
--   2) agent_api_tokens —— 代理商接入令牌（服务器凭证）。明文只在创建时返回一次，
--      库存 SHA-256 哈希（与 api_keys 的哈希存储口径一致）；
--      可吊销（revoked_at），按 token 维度限速并记录 last_used_at 供客户侧排查。
--
-- 注意：external_source / external_user_id 与 signup_source（登录注册来源）是两回事，
-- signup_source 的 CHECK 约束不动；外部用户占位邮箱一律 email_verified=false、不可登录，只用 Key。

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS external_source  TEXT,
    ADD COLUMN IF NOT EXISTS external_user_id TEXT;

COMMENT ON COLUMN users.external_source IS
    '外部接入来源标识（如 agent-s2s = 代理商下游系统同步注册）；NULL = 平台/自然注册';
COMMENT ON COLUMN users.external_user_id IS
    '外部系统里的用户唯一 ID（幂等键）；与 parent_agent_id 组合唯一';

-- 幂等兜底：同一代理商下同一外部用户至多一个（软删不占位，允许删除后重建）
CREATE UNIQUE INDEX IF NOT EXISTS uniq_users_agent_external
    ON users (parent_agent_id, external_user_id)
    WHERE external_user_id IS NOT NULL AND deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS agent_api_tokens (
    id            BIGSERIAL   PRIMARY KEY,
    agent_user_id BIGINT      NOT NULL,
    name          TEXT        NOT NULL DEFAULT '',
    token_hash    TEXT        NOT NULL UNIQUE,
    token_prefix  TEXT        NOT NULL DEFAULT '',
    status        VARCHAR(16) NOT NULL DEFAULT 'active',
    last_used_at  TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at    TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_agent_api_tokens_agent
    ON agent_api_tokens (agent_user_id, created_at DESC);

COMMENT ON TABLE  agent_api_tokens IS
    '代理商接入令牌：下游系统 server-to-server 调用凭证；明文仅创建响应返回一次，库存 SHA-256';
COMMENT ON COLUMN agent_api_tokens.token_prefix IS
    '明文前缀（sk-agent-xxxx 前 17 字符左右），供管理端辨认，不构成完整凭证';
COMMENT ON COLUMN agent_api_tokens.status IS
    'active / revoked；吊销后立即失效';
COMMENT ON COLUMN agent_api_tokens.last_used_at IS
    '最后一次成功鉴权时间（best-effort，用于排查客户是否在调用）';
