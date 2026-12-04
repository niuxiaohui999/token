-- 251_export_jobs.sql
-- 导出记录（对标百度云「导出记录」）：把用户每一次账单导出的产物落盘归档，可回溯下载。
--
-- 为什么需要这张表：
--   改造前 4 个导出接口是「即时生成、流式下发」，下载完就没了 —— 用户想找回上周导出的对账单只能重新导一遍，
--   且「导出过什么」没有任何留痕。本表记录每次导出的元数据（谁、什么类型、什么参数、文件名、行数、大小、何时过期），
--   文件本体落在应用数据卷 /app/data/exports/<user_id>/ 下（与数据库分离，避免大文件撑爆表）。
--
-- 生命周期：产物保留 7 天（expires_at），过期文件由服务层惰性清理（用户列表/再次导出时顺带回收）；
-- 记录不做软删，DELETE 即物理删除并同步删文件。
--
-- 注意：kind 是导出类型的稳定标识（statement / ledger / breakdown / bills），
-- 不是强约束枚举 —— 将来新增导出类型不必改表。

CREATE TABLE IF NOT EXISTS export_jobs (
    id           BIGSERIAL    PRIMARY KEY,
    user_id      BIGINT       NOT NULL,
    kind         VARCHAR(32)  NOT NULL,
    file_name    TEXT         NOT NULL,
    file_size    BIGINT       NOT NULL DEFAULT 0,
    row_count    BIGINT       NOT NULL DEFAULT 0,
    params       JSONB        NOT NULL DEFAULT '{}'::jsonb,
    storage_path TEXT         NOT NULL,
    status       VARCHAR(16)  NOT NULL DEFAULT 'done',
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    expires_at   TIMESTAMPTZ  NOT NULL
);

-- 用户端列表按时间倒序分页；清理按过期时间扫。
CREATE INDEX IF NOT EXISTS idx_export_jobs_user_created ON export_jobs (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_export_jobs_expires_at ON export_jobs (expires_at);

COMMENT ON TABLE  export_jobs IS '账单导出记录：每次导出落盘归档，7 天保留期，可回溯下载';
COMMENT ON COLUMN export_jobs.kind IS '导出类型：statement/ledger/breakdown/bills';
COMMENT ON COLUMN export_jobs.params IS '导出参数快照（period/dimension/category 等），供列表展示与审计';
COMMENT ON COLUMN export_jobs.storage_path IS '相对导出根目录的文件路径（/app/data/exports 下）';
COMMENT ON COLUMN export_jobs.expires_at IS '产物过期时间（created_at + 7 天），过期后不可下载';
