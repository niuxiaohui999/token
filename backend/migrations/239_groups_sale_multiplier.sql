-- 分组级「销售倍率」（分组对外售价杠杆）。
--
-- 背景：此前售价加价只能靠 groups.rate_multiplier 或定价条目里的 sale_multiplier。
-- 前者同时被利润控制当作「下游倍率代理 D」使用，语义混杂；后者要逐个模型填，
-- 且分组归属在「合并全部活跃分组的 model_pricing」时丢失，导致**无分组 Key**
-- 完全绕过分组倍率、模型广场也只能展示未加价的原价。
--
-- 新增本列后，生效销售倍率统一为：
--   条目 model_pricing[].sale_multiplier ?? groups.sale_multiplier
--     ?? groups.rate_multiplier（旧，兜底） ?? 1.0
-- 条目级是覆盖而非叠乘；旧 rate_multiplier 保留原值与原用途（兜底 + 利润控制的 D），
-- 仅从管理端界面隐藏，不做数据搬迁。
--
-- 允许 NULL：NULL 与 <= 0 均表示「未配置」，与定价条目 sale_multiplier 的判据一致，
-- 因此不设 DEFAULT —— 打上 1.0 默认会让「显式配 1.0」与「压根没配」在库里无法区分。
ALTER TABLE groups
    ADD COLUMN IF NOT EXISTS sale_multiplier DECIMAL(10,4);

COMMENT ON COLUMN groups.sale_multiplier IS
    '分组级销售倍率；条目级 sale_multiplier 优先，未配置时回落 rate_multiplier；NULL/<=0 视为未配置';
