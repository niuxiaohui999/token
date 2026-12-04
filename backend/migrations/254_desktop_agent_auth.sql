-- 254_desktop_agent_auth.sql
-- 桌面 Agent（第三方桌面客户端）一次授权接入。
--
-- 场景：桌面程序启动后打开系统浏览器到 STF 授权页 → 用户确认 → 带**一次性 code**
-- 回跳本地 127.0.0.1:<port> → 桌面程序用 code 换「账户余额 + 一枚专属 API Key」。
-- 之后模型列表 / 模型调用 / 余额查询全部走 STF 网关，消耗照常落 usage_logs。
--
-- 与代理商 S2S 的区别：S2S 是管理员预配 sk-agent-* 令牌，给下游系统批量开号；
-- 本迁移是 C 端用户本人在浏览器里自助授权，code 一次性且绑定 device_id。
--
-- 两张表：
--   1) desktop_auth_codes —— 授权码（库内只存 SHA-256，明文仅出现在回跳 URL 里；
--      5 分钟过期、用后置 used_at，兑换时 UPDATE ... RETURNING 原子消费防并发重放）；
--   2) desktop_authorizations —— 已授权设备（同一用户 + 同一 device_id 唯一，
--      指向它专属的 api_keys 行；撤销后置 revoked_at，可重新授权）。

CREATE TABLE IF NOT EXISTS desktop_auth_codes (
    code_hash    CHAR(64)    PRIMARY KEY,
    user_id      BIGINT      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_id    VARCHAR(64) NOT NULL,
    app_name     VARCHAR(64) NOT NULL DEFAULT '',
    redirect_uri TEXT        NOT NULL,
    expires_at   TIMESTAMPTZ NOT NULL,
    used_at      TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE desktop_auth_codes IS
    '桌面 Agent 授权码：库内只存 SHA-256，明文仅在一次性回跳 URL 中出现；5 分钟过期且只能用一次';
COMMENT ON COLUMN desktop_auth_codes.code_hash IS '授权码 SHA-256（hex，64 字符）';
COMMENT ON COLUMN desktop_auth_codes.device_id IS '桌面程序生成的稳定设备标识，兑换时必须一致';
COMMENT ON COLUMN desktop_auth_codes.redirect_uri IS '回跳地址，仅允许 http://127.0.0.1|localhost|::1:<port>';

CREATE INDEX IF NOT EXISTS idx_desktop_auth_codes_expires_at
    ON desktop_auth_codes (expires_at);

CREATE TABLE IF NOT EXISTS desktop_authorizations (
    id           BIGSERIAL   PRIMARY KEY,
    user_id      BIGINT      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_id    VARCHAR(64) NOT NULL,
    app_name     VARCHAR(64) NOT NULL DEFAULT '',
    api_key_id   BIGINT      REFERENCES api_keys(id) ON DELETE SET NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at TIMESTAMPTZ,
    revoked_at   TIMESTAMPTZ
);

COMMENT ON TABLE desktop_authorizations IS
    '桌面 Agent 已授权设备：每台设备对应一枚专属 API Key（可随时在控制台吊销该 Key 或撤销本记录）';
COMMENT ON COLUMN desktop_authorizations.api_key_id IS '该设备专属的 api_keys 行；轮换时指向最新一枚';

-- 同一用户同一设备至多一条有效授权（撤销后可重新授权）
CREATE UNIQUE INDEX IF NOT EXISTS uniq_desktop_auth_user_device
    ON desktop_authorizations (user_id, device_id)
    WHERE revoked_at IS NULL;
