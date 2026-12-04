-- 代理商出款（0.6.76）：代理商钱包闭环的「出」侧。
--
-- 业务口径（2026-11-26 用户拍板）：
--   子用户充值全额进代理商钱包（现状不变）；代理商可申请出款，出款 = 从账户
--   余额（users.balance，钱包页主数字）扣减，状态机：
--     pending（已申请，钱已扣出余额）→ approved（管理端同意，待线下转账）→ paid（已转账，记转账备注）
--     pending → rejected（驳回，钱原路退回余额）
--   申请即扣余额（防止余额被消费/再次申请后无钱可退）；驳回同事务退回。
--
-- 钱包流水（agent_wallet_ledger）新增两个 kind（本表不加列，只扩展取值）：
--   kind = withdrawal        出款申请（从余额出）
--   kind = withdrawal_refund 出款驳回退回（回余额）
-- 流水的 order_id 保持 NULL（手工事件不受部分唯一索引约束），note 带出款单号。

CREATE TABLE IF NOT EXISTS agent_withdrawals (
    id           BIGSERIAL PRIMARY KEY,
    agent_id     BIGINT         NOT NULL,
    amount       DECIMAL(20,8)  NOT NULL CHECK (amount > 0),
    note         TEXT           NOT NULL DEFAULT '',
    status       VARCHAR(16)    NOT NULL DEFAULT 'pending'
                 CHECK (status IN ('pending','approved','rejected','paid')),
    applied_by   BIGINT,
    applied_at   TIMESTAMPTZ,
    reject_reason TEXT,
    paid_at      TIMESTAMPTZ,
    paid_note    TEXT,
    created_at   TIMESTAMPTZ    NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ    NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_agent_withdrawals_agent
    ON agent_withdrawals (agent_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_withdrawals_status
    ON agent_withdrawals (status, created_at DESC);

COMMENT ON TABLE agent_withdrawals IS
    '代理商出款单：申请即扣余额，pending→approved→paid / pending→rejected（驳回退回余额）';
