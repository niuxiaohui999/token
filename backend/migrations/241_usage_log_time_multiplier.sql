-- 分时（空闲/高峰）倍率留档。
--
-- 背景：渠道侧原有「时间段定价」现在也开放到分组定价条目，分组卡界面称
-- 「空闲倍率 + 空闲时间」。计费时按请求时刻（PricingAt）取出生效倍率，在
-- **销售倍率之后**整体乘到 input/output/cache/image/total/actual 各金额字段上。
--
-- 因此 total_cost / actual_cost 里已经含进了这个因子，前端无法从金额反推
-- 「这笔到底是不是命中空闲」，只能单独留档；否则使用记录里只能看到一个
-- 偏低的总价，看不出偏低的原因。
--
-- 语义：记录**本次实际生效**的分时倍率；1 表示未命中任何时段（等价未应用）。
-- 时段倍率经 parseChannelTimePeriods 校验恒为 > 0 且 >= 0.01，故 1 与「配了
-- 一个等于 1 的时段」在金额上等价，不会产生歧义。
--
-- 存量行与未应用分时的行统一为 1，与 rate_multiplier 的默认口径保持一致。
ALTER TABLE usage_logs
    ADD COLUMN IF NOT EXISTS time_multiplier DECIMAL(10,4) NOT NULL DEFAULT 1;

COMMENT ON COLUMN usage_logs.time_multiplier IS
    '本次生效的分时倍率（分组空闲时段 / 渠道时间段定价）；在销售倍率之后整体乘算，1 = 未应用';
