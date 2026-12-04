-- 模型探测：定时对「模型广场对外提供的模型」发起最小请求，连续失败即邮件告警。
--
-- 拆两张表的原因：
--   model_probe_status 是「当前态」，一个模型一行，仪表盘窗口直接读它（快、无需聚合）；
--   model_probe_results 是「明细」，每次尝试一行，用于告警邮件里给出 3 次探测的
--   具体失败原因，以及事后排查。明细只保留 7 天，由探测服务自己清理。

CREATE TABLE IF NOT EXISTS model_probe_status (
    model                TEXT PRIMARY KEY,
    platform             TEXT        NOT NULL DEFAULT '',
    account_id           BIGINT,
    account_name         TEXT        NOT NULL DEFAULT '',
    upstream_model       TEXT        NOT NULL DEFAULT '',
    -- probed=false 表示这个模型不具备探测条件（无可用凭据、协议不支持探测），
    -- 与「探测了但失败」必须区分开，否则会在仪表盘上把视频模型误报成离线。
    probed               BOOLEAN     NOT NULL DEFAULT FALSE,
    healthy              BOOLEAN     NOT NULL DEFAULT TRUE,
    consecutive_failures INTEGER     NOT NULL DEFAULT 0,
    last_checked_at      TIMESTAMPTZ,
    last_success_at      TIMESTAMPTZ,
    last_latency_ms      INTEGER,
    last_status_code     INTEGER,
    last_error           TEXT        NOT NULL DEFAULT '',
    alerted_at           TIMESTAMPTZ,
    recovered_at         TIMESTAMPTZ,
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_model_probe_status_healthy
    ON model_probe_status (healthy, probed);

CREATE TABLE IF NOT EXISTS model_probe_results (
    id            BIGSERIAL PRIMARY KEY,
    model         TEXT        NOT NULL,
    account_id    BIGINT,
    account_name  TEXT        NOT NULL DEFAULT '',
    upstream_model TEXT       NOT NULL DEFAULT '',
    attempt       SMALLINT    NOT NULL,
    ok            BOOLEAN     NOT NULL,
    status_code   INTEGER,
    latency_ms    INTEGER,
    error_message TEXT        NOT NULL DEFAULT '',
    checked_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_model_probe_results_model_time
    ON model_probe_results (model, checked_at DESC);

CREATE INDEX IF NOT EXISTS idx_model_probe_results_time
    ON model_probe_results (checked_at DESC);
