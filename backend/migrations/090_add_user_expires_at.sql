-- 用户账户过期时间（管理端编辑设置；NULL = 无限期）
ALTER TABLE users ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ;

COMMENT ON COLUMN users.expires_at IS '账户过期时间，NULL = 无限期；过期后网关拒绝该用户 API 调用';
