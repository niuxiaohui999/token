-- 实名认证（骨架实现，2026-09-18）
--
-- 设计口径（与用户确认）：
--   1. 认证通道可插拔：接口 + 注册表，当前**不注册任何 provider**（留空实现），
--      待提供厂商密钥后新增 adapter 即可，无需改动表结构与调用方。
--   2. **姓名与证件号不落库**：仅透传给 provider 做核验，本地只保存核验结论、
--      第三方流水号与请求元信息（PII 最小化，规避敏感个人信息合规义务）。
--   3. 强制时机 = 充值下单前（PaymentHandler.CreateOrder），注册/登录不拦截。
--   4. 总开关默认 false；未开启时全链路零行为变化。

CREATE TABLE IF NOT EXISTS realname_verifications (
    id              BIGSERIAL PRIMARY KEY,
    user_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider        VARCHAR(32) NOT NULL DEFAULT '',
    provider_txn_id TEXT NOT NULL DEFAULT '',
    status          VARCHAR(16) NOT NULL,
    request_id      TEXT NOT NULL DEFAULT '',
    failure_code    TEXT NOT NULL DEFAULT '',
    failure_msg     TEXT NOT NULL DEFAULT '',
    client_ip       TEXT NOT NULL DEFAULT '',
    user_agent      TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    verified_at     TIMESTAMPTZ NULL,
    CONSTRAINT realname_verifications_status_check
        CHECK (status IN ('pending', 'verified', 'failed'))
);

-- 一个用户可能多次提交（失败重试），按 (user_id, created_at DESC) 查最近一条
CREATE INDEX IF NOT EXISTS realname_verifications_user_created_idx
    ON realname_verifications (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS realname_verifications_status_created_idx
    ON realname_verifications (status, created_at DESC);

-- 支付前拦截的快速判据（避免每次都查明细表）
ALTER TABLE users ADD COLUMN IF NOT EXISTS realname_verified_at TIMESTAMPTZ NULL;

-- 配置：单个 JSON 键承载全部参数（含总开关），避免为一个开关去改公开设置那套
-- 「常量 / 默认值 / 解析 / 写库 / 视图 / 公开白名单 / DTO×2 / admin 请求 DTO / 审计 diff / golden」
-- 的十余处对偶。管理端通过独立端点读写，前端经 /user/realname 获取 enabled 状态。
INSERT INTO settings (key, value, updated_at)
VALUES ('realname_verification_config', '{"enabled":false,"enforce_on_recharge":true,"provider":"","access_key":"","secret_key":"","region":"","endpoint":"","timeout_seconds":10}', NOW())
ON CONFLICT (key) DO NOTHING;
