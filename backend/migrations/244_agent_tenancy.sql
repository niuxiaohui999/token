-- 代理商（多租户）地基：归属关系 + 邀请码 + 分组归属。
--
-- 设计说明（刻意的最小改动面）：
--   1) 角色复用 users.role（varchar(20)，加 'agent' 无需 DDL）。
--   2) 本迁移刻意 **不改 ent schema** —— ent 生成的 SELECT 一律显式列出列名，
--      多出来的列不影响任何既有查询（已全库确认不存在 `SELECT * FROM users`）。
--      代理商的读写统一由 internal/repository/agent_repo.go 的原生 SQL 承担。
--   3) 不建外键：users/groups 都是软删（deleted_at），加 FK 会与软删语义打架。

ALTER TABLE users  ADD COLUMN IF NOT EXISTS parent_agent_id   BIGINT;
ALTER TABLE users  ADD COLUMN IF NOT EXISTS agent_invite_code VARCHAR(32);
ALTER TABLE groups ADD COLUMN IF NOT EXISTS owner_agent_id    BIGINT;

CREATE INDEX IF NOT EXISTS idx_users_parent_agent_id
    ON users (parent_agent_id) WHERE deleted_at IS NULL;

-- 邀请码全局唯一（仅代理商角色有值，故用部分唯一索引）
CREATE UNIQUE INDEX IF NOT EXISTS uq_users_agent_invite_code
    ON users (agent_invite_code) WHERE agent_invite_code IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_groups_owner_agent_id
    ON groups (owner_agent_id) WHERE deleted_at IS NULL;

COMMENT ON COLUMN users.parent_agent_id IS
    '所属代理商用户ID；NULL = 平台直属。当前只支持一级代理（代理商自身的 parent_agent_id 恒为 NULL）';
COMMENT ON COLUMN users.agent_invite_code IS
    '代理商邀请码（仅 role=agent 生成）；注册/自助归因时带 ?agent=<code> 归入该代理商';
COMMENT ON COLUMN groups.owner_agent_id IS
    '分组归属的代理商用户ID；NULL = 平台分组。非空即表示该分组是该代理商的可售模型（白名单）载体';
