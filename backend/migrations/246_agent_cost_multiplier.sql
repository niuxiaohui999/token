-- 代理商倍率：管理员在「代理商管理」里按**代理商**设一个值，决定该代理商的进货价。
--
-- 定价链路（2026-10-10 用户定调，第九轮）：
--   管理端成本价  = 标准价 × 条目的成本倍率        （管理端定价卡里的「成本价」列）
--   代理商成本价  = 管理端成本价 × 代理商倍率      ← 本列
--   用户实付/广场价 = 代理商成本价 × 代理商的销售倍率（条目级 sale_multiplier）
--
-- 因此代理商**不可**编辑成本倍率与成本价（那是管理端的进货口径），只编辑销售倍率。
--
-- 为什么放在 users 而不是复用迁移 245 的 groups.agent_cost_multiplier：
--   倍率是**代理商（人）**的属性、与分组无关；放在 users 上就能在「还没给该代理商指派
--   任何分组」时先设好，避免"先设倍率、后指派分组时倍率丢失"的隐性坑。迁移 245 的
--   groups.agent_cost_multiplier 因此保持闲置（不再使用）。
--
-- NULL / <= 0 视为未配置，计费与广场一律按 1 计（与条目级倍率的判据一致）。

ALTER TABLE users ADD COLUMN IF NOT EXISTS agent_cost_multiplier DECIMAL(10,4);

COMMENT ON COLUMN users.agent_cost_multiplier IS
    '代理商倍率（管理员设）：代理商成本价 = 管理端成本价 × 本倍率；NULL/<=0 按 1 计';
