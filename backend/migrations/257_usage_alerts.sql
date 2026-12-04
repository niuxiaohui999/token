-- 用量金额告警：按滑动窗口统计消费金额，超阈值发邮件。
--
-- 设计要点：
--   1. 规则与事件分表，事件冗余保存 rule_name / 阈值快照，规则删除后仍可追溯当时判定依据。
--   2. 判定为"双轨"：绝对金额阈值兜总量，相对基线（自身历史同时段均值 × 倍数）抓异常。
--      两条任一满足即触发，trigger_reason 记录实际命中哪一条。
--   3. scope_type 决定聚合维度，scope_id 为空表示该维度下的全部对象
--      （global 恒为 NULL；user/api_key 为空时表示"对每个对象分别判定"）。
--   4. auto_disable_key 默认关闭：先观察误报率，确认阈值合理后再逐条规则开启。

CREATE TABLE IF NOT EXISTS usage_alert_rules (
    id                     BIGSERIAL PRIMARY KEY,
    name                   VARCHAR(128)  NOT NULL,
    description            TEXT,

    enabled                BOOLEAN       NOT NULL DEFAULT TRUE,

    -- global: 全站合计；user: 按用户聚合；api_key: 按密钥聚合
    scope_type             VARCHAR(16)   NOT NULL,
    -- user 维度存 users.id，api_key 维度存 api_keys.id；NULL 表示该维度全部对象逐一判定
    scope_id               BIGINT,

    -- 滑动窗口长度（分钟）。180/480/1440 分别对应 3h/8h/24h，但允许任意自定义
    window_minutes         INTEGER       NOT NULL,

    -- 绝对金额阈值（元）
    threshold_amount       NUMERIC(20,8) NOT NULL DEFAULT 0,

    -- 相对基线：当前窗口金额 >= 自身基线 × 倍数 且 >= 基线下限时触发
    baseline_enabled       BOOLEAN       NOT NULL DEFAULT TRUE,
    baseline_multiplier    NUMERIC(10,2) NOT NULL DEFAULT 5,
    baseline_floor_amount  NUMERIC(20,8) NOT NULL DEFAULT 5,
    baseline_days          INTEGER       NOT NULL DEFAULT 7,

    -- 触发后的静默期，期内同一 (规则, 对象) 不重复发信，避免持续超阈值时刷屏
    cooldown_minutes       INTEGER       NOT NULL DEFAULT 60,

    -- 收件人列表（字符串数组）。为空时回退到全局默认收件人
    recipients             JSONB         NOT NULL DEFAULT '[]'::jsonb,
    notify_email           BOOLEAN       NOT NULL DEFAULT TRUE,

    -- 观察期后可开启：触发时自动把对应 api_key 置为 disabled
    auto_disable_key       BOOLEAN       NOT NULL DEFAULT FALSE,

    last_triggered_at      TIMESTAMPTZ,
    created_at             TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at             TIMESTAMPTZ   NOT NULL DEFAULT NOW(),

    CONSTRAINT usage_alert_rules_scope_type_check
        CHECK (scope_type IN ('global', 'user', 'api_key')),
    CONSTRAINT usage_alert_rules_scope_id_check
        CHECK ((scope_type = 'global' AND scope_id IS NULL)
            OR (scope_type IN ('user', 'api_key') AND (scope_id IS NULL OR scope_id > 0))),
    CONSTRAINT usage_alert_rules_window_check
        CHECK (window_minutes >= 5 AND window_minutes <= 43200),
    CONSTRAINT usage_alert_rules_amount_check
        CHECK (threshold_amount >= 0),
    CONSTRAINT usage_alert_rules_baseline_check
        CHECK (baseline_multiplier >= 1 AND baseline_days >= 1 AND baseline_days <= 60),
    CONSTRAINT usage_alert_rules_cooldown_check
        CHECK (cooldown_minutes >= 1 AND cooldown_minutes <= 10080)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_usage_alert_rules_name_unique
    ON usage_alert_rules (name);
CREATE INDEX IF NOT EXISTS idx_usage_alert_rules_enabled
    ON usage_alert_rules (enabled) WHERE enabled = TRUE;
CREATE INDEX IF NOT EXISTS idx_usage_alert_rules_scope
    ON usage_alert_rules (scope_type, scope_id);


CREATE TABLE IF NOT EXISTS usage_alert_events (
    id               BIGSERIAL PRIMARY KEY,
    rule_id          BIGINT REFERENCES usage_alert_rules(id) ON DELETE SET NULL,
    rule_name        VARCHAR(128)  NOT NULL,

    scope_type       VARCHAR(16)   NOT NULL,
    scope_id         BIGINT,
    -- 触发时的可读标识，例如 "user#10 (alice@x.com)" / "key#28 (AA)"
    scope_label      VARCHAR(255),

    window_minutes   INTEGER       NOT NULL,
    window_start     TIMESTAMPTZ   NOT NULL,
    window_end       TIMESTAMPTZ   NOT NULL,

    amount           NUMERIC(20,8) NOT NULL DEFAULT 0,
    threshold_amount NUMERIC(20,8) NOT NULL DEFAULT 0,
    baseline_amount  NUMERIC(20,8),
    baseline_multiplier NUMERIC(10,2),

    -- absolute: 绝对阈值命中；baseline: 基线命中；both: 两者同时
    trigger_reason   VARCHAR(16)   NOT NULL,
    request_count    BIGINT        NOT NULL DEFAULT 0,

    -- Top-N 明细快照：按模型/上游/密钥/IP 聚合后的结构化数据
    details          JSONB         NOT NULL DEFAULT '{}'::jsonb,

    email_sent       BOOLEAN       NOT NULL DEFAULT FALSE,
    email_error      TEXT,
    -- none: 仅告警；key_disabled: 已自动禁用触发对象
    action_taken     VARCHAR(32)   NOT NULL DEFAULT 'none',

    fired_at         TIMESTAMPTZ   NOT NULL DEFAULT NOW(),

    CONSTRAINT usage_alert_events_reason_check
        CHECK (trigger_reason IN ('absolute', 'baseline', 'both'))
);

CREATE INDEX IF NOT EXISTS idx_usage_alert_events_fired_at
    ON usage_alert_events (fired_at DESC);
CREATE INDEX IF NOT EXISTS idx_usage_alert_events_rule_fired
    ON usage_alert_events (rule_id, fired_at DESC);
CREATE INDEX IF NOT EXISTS idx_usage_alert_events_scope_fired
    ON usage_alert_events (scope_type, scope_id, fired_at DESC);
