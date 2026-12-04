-- 代理商「供货倍率」：平台 → 代理商的结算价杠杆，由**管理员**设置（成本口径不动）。
--
-- 两层定价（代理商专属分组上）：
--   groups.agent_cost_multiplier = 供货倍率 —— 管理员设，代理商**只读**；
--                                  他付给平台的价 = 标准价 × 该倍率（成本口径不变）。
--   groups.sale_multiplier       = 售价倍率 —— 代理商**可自定**；对客售价 = 标准价 × 该倍率，
--                                  模型广场对其用户自动展示该价（广场无需改动）。
--
-- 权限约定：供货倍率是**平台的收入来源**，绝不能由代理商自改（否则可设 0 ⇒ 无限薅上游）。
--   本列不在 /api/v1/agent/* 的任何写接口里；只有 /api/v1/admin/agents/:id/groups 可写。

ALTER TABLE groups ADD COLUMN IF NOT EXISTS agent_cost_multiplier DECIMAL(10,4);

COMMENT ON COLUMN groups.agent_cost_multiplier IS
    '代理商供货倍率（平台→代理商结算价杠杆）；NULL/<=0 视为未配置。仅管理员可写，代理商只读';
