-- 模型探测：记录「连续判离线的轮数」，用于过滤分钟级抖动。
--
-- 背景：单轮 3 次尝试只能挡住秒级抖动。免费模型 / 限流模型常见
-- 「这一轮 500、下一轮 200」的分钟级抖动，按轮直接判离线会让告警邮件和
-- 恢复邮件交替出现（每次发版重启后尤为明显：重启会额外触发一轮探测）。
--
-- 现在要求连续 N 轮（默认 2 轮，约 20 分钟）都失败才发告警；
-- offline_rounds 就是这个计数器，健康一轮立即归零。
ALTER TABLE model_probe_status
    ADD COLUMN IF NOT EXISTS offline_rounds integer NOT NULL DEFAULT 0;

COMMENT ON COLUMN model_probe_status.offline_rounds IS
    '连续判离线的轮数；0 表示当前健康或未探测';
