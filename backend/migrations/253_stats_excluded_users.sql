-- 253_stats_excluded_users.sql
-- 「不计入平台统计口径」的账号标记 + 统计专用视图。
--
-- 场景：内部/自用账号（如 liuxiaoshuai@ghbfcloud.cn，admin，占全平台约 24% 请求 / 41% 金额）
-- 的真实调用会污染所有经营口径（仪表盘总量、用户排行、活跃用户、用量报表、利润看板、账单汇总）。
-- 需要：**原始 usage_logs 与扣费照常记录**（不丢真实数据、可随时恢复），但**所有聚合统计不计它**，
-- 且管理端用户列表默认不展示。
--
-- 实现：
--   1) users.stats_excluded —— 账号级开关（默认 false，可随时改回，历史聚合立即恢复）；
--   2) usage_logs_stats 视图 —— 统计专用数据源，NOT EXISTS 剔除被标记账号。
--      聚合/报表查询一律改读此视图；**写入、明细查询、清理/分区 DDL 仍走 usage_logs 原表**。
--
-- ⚠️ 维护提醒：视图用 `ul.*` 展开列，`usage_logs` 未来新增列时必须重建本视图
--    （CREATE OR REPLACE VIEW 重新执行即可，或在新迁移里重建）。

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS stats_excluded BOOLEAN NOT NULL DEFAULT false;

COMMENT ON COLUMN users.stats_excluded IS
    '不计入平台统计口径（仪表盘/用量报表/用户排行/利润看板/账单汇总）；原始 usage_logs 与扣费照常保留；管理端用户列表默认不展示';

CREATE OR REPLACE VIEW usage_logs_stats AS
SELECT ul.*
FROM usage_logs ul
WHERE NOT EXISTS (
    SELECT 1
    FROM users u
    WHERE u.id = ul.user_id
      AND u.stats_excluded
);

COMMENT ON VIEW usage_logs_stats IS
    '统计口径视图：已剔除 users.stats_excluded=true 的账号；仅用于聚合/报表，写入与明细仍走 usage_logs';

-- 标记目标账号（幂等：不存在则 0 行，已是 true 则不重复更新）
UPDATE users
SET stats_excluded = true,
    updated_at     = NOW()
WHERE lower(email) = lower('liuxiaoshuai@ghbfcloud.cn')
  AND stats_excluded = false;
