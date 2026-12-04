-- 256_api_key_rate_limit_30d.sql
-- API Key 月限额（自然月，东八区）。
--
-- WHY：5h/1d/7d 都是「滚动窗口」——window_start + 固定时长到期即清零。
-- 拿它当「月度预算」用会出现两种错位：
--   1) 7d 窗口只能表达「最近 7 天」，客户在月初看不到额度恢复；
--   2) 若简单加 INTERVAL '1 month'，1/31 到 2/28 之间会形成 28 天的假满月。
-- 因此月窗口单独存「本月起点」而不是「窗口开始时刻」：只要
-- window_30d_start < 本月 1 日 00:00（Asia/Shanghai）即视为跨月，
-- 用量从 0 重新累计，月初 00:00 准时恢复。
--
-- 时区口径：SQL 侧硬编码 'Asia/Shanghai'，Go 侧对应
-- service.RateLimitMonthlyLocation（FixedZone +08:00），两边必须同源。
-- 不要改成 date_trunc('month', NOW()) —— 数据库以 UTC 运行，那会在
-- 北京时间每月 1 日 08:00 才清零（现有 1d 窗口就是这个偏差）。
--
-- 幂等：本迁移可重复执行。

ALTER TABLE api_keys
    ADD COLUMN IF NOT EXISTS rate_limit_30d   DECIMAL(20, 8) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS usage_30d        DECIMAL(20, 8) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS window_30d_start TIMESTAMPTZ;

COMMENT ON COLUMN api_keys.rate_limit_30d IS 'Monthly rate limit in CNY (0 = unlimited), natural calendar month in Asia/Shanghai';
COMMENT ON COLUMN api_keys.usage_30d IS 'Used amount in CNY for the current calendar month';
COMMENT ON COLUMN api_keys.window_30d_start IS 'Start of the current monthly window (1st day 00:00 Asia/Shanghai)';
