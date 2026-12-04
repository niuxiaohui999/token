-- 255_retire_stats_excluded.sql
-- 「不计入平台统计口径」功能下线（0.6.16）。
--
-- 背景：253 引入了 users.stats_excluded + usage_logs_stats 视图，把内部账号从经营口径里摘出去。
-- 现按运营要求取消该功能：管理端「更多 → 不计入统计」入口、列表筛选与徽章全部移除，
-- 所有账号恢复计入平台统计。
--
-- 处理方式（**软下线，不回滚 84 处 SQL**）：
--   1) 清零所有标记 —— 视图过滤条件对全体为 false，等价于直读 usage_logs；
--   2) 保留 stats_excluded 列与 usage_logs_stats 视图（DEFAULT false，无副作用）。
--      —— 这样不必把已切到视图的聚合查询再改回原表（那是一次高风险的大范围回滚），
--         将来若要重启该能力，只需补回前端入口，无需再动统计链路。
--
-- ⚠️ 本迁移会改变报表口径：被摘出的账号（如 liuxiaoshuai@ghbfcloud.cn）的用量
--    会重新出现在仪表盘 / 用户排行 / 利润看板 / 账单汇总中。

UPDATE users
SET stats_excluded = false,
    updated_at     = NOW()
WHERE stats_excluded = true;

COMMENT ON COLUMN users.stats_excluded IS
    '【已下线·0.6.16】原「不计入平台统计口径」开关；功能下线后全量为 false，仅保留兼容，勿再写入';
