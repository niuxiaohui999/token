-- 260_user_vip_free_models.sql
-- 用户 VIP 免单模型：管理员给指定用户配一组模型，该用户调用这些模型时**用户实付为 0**。
--
-- 语义（与计费引擎对齐）：
--   * 只影响「用户实付」actual_cost；平台成本 total_cost / 账号统计 / 上游配额照常记录，
--     因此利润看板会如实体现这笔赠送的成本，对账不会凭空少一块钱；
--   * 命中后不扣余额、不消耗订阅配额、不计 API Key 配额与限速、不计 user×platform 配额；
--   * 余额为 0 的用户也能调用其 VIP 免单模型（请求前余额闸门对该模型放行）。
--
-- 匹配规则：模型名忽略大小写；条目以 `*` 结尾时按前缀通配（如 `glm-5.3*`），
-- 否则按精确模型名匹配。存储时统一转小写去空格，避免大小写重复条目。
CREATE TABLE IF NOT EXISTS user_vip_free_models (
    user_id    BIGINT      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    model      TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, model)
);

-- 管理端按模型反查「哪些用户免单」时用（当前 UI 未用，预留 + 便于运维排查）
CREATE INDEX IF NOT EXISTS idx_user_vip_free_models_model
    ON user_vip_free_models(model);

COMMENT ON TABLE user_vip_free_models IS
    '用户 VIP 免单模型白名单：命中的模型对该用户用户实付为 0（平台成本照记）';
