-- 视频计费的参数留档（请求值 vs 上游实测值 + 定档来源）。
--
-- 背景：天翼云 / 无界（火山方舟任务型协议）的计费时点在**任务查询**阶段（GET，
-- 请求体为空），而档位由「输出分辨率 × 输入是否含视频」决定，这些定档要素及
-- ratio / generate_audio / watermark 等原版入参只有创建那一刻可见。
--
-- 已有的 video_resolution / video_duration_seconds / billing_tier 三列只能回答
-- 「按哪一档收费」，无法回答「客户端要了什么、上游实际给了什么、两者是否一致」。
-- 分辨率默认档陷阱（客户端不传 resolution → 上游给 720p，token 是 480p 的 2.15 倍）
-- 正是靠请求值与实测值的对照才能被事后发现，故单列 JSONB 留档整组参数与定档来源。
--
-- 非视频行为 NULL，与历史行一致；沿用 image_size_breakdown 的 JSONB 先例。
ALTER TABLE usage_logs
    ADD COLUMN IF NOT EXISTS video_billing_params JSONB;

COMMENT ON COLUMN usage_logs.video_billing_params IS
    '视频计费参数留档：requested_resolution / upstream_resolution / billed_resolution / resolution_source / tier_label / has_video_input / ratio / generate_audio / watermark 等';
