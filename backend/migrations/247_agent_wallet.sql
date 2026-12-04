-- 代理商钱包：把「余额」拆成两个来源桶，并给出「可分配额度」这一唯一限额依据。
--
-- 用户口径（2026-10-12 拍板）：
--   代理商余额 = ① 名下用户自己充值的（统计进来）+ ② 代理商自己充值的
--   代理商能给名下用户分配的，**只有 ②**（① 只是统计，不可再分配）——
--   ② 的未分配余额就是"可分配池"，也就是充值限额的判据。
--
-- 三列的分工：
--   agent_allocatable_balance  = ② 中尚未分配出去的部分（给子用户充值时扣减；扣回的按流水退回）。
--                                ⚠️ 这是**唯一**的分配限额依据，代理商自己充值才会增加。
--   agent_recharge_total       = ② 的累计额（自己充值累计，只增不减）——钱包展示用。
--   agent_user_recharge_total  = ① 的累计额（名下用户充值累计，只增不减）——钱包展示用，不计入可分配。
--
-- 为什么不复用 users.balance：balance 是**可用余额**（含计费扣款、管理员调整、用户充值转入等），
-- 语义混杂且会被消耗；限额必须落在一个只由"自己充值/分配/退回"三类事件驱动的独立字段上，
-- 否则无法判定"这笔钱是不是代理商自己充的"。
--
-- 存量回填：把现有代理商的 balance 视为"自己充值的"（新模型上线前，代理商账上的钱就是他自己的），
-- 否则账上有钱却一分都分不了。仅回填 role='agent' 的行，普通用户不受影响。
--
-- 幂等：本迁移可重复执行（IF NOT EXISTS + 回填以 agent_recharge_total=0 为条件）。

ALTER TABLE users ADD COLUMN IF NOT EXISTS agent_allocatable_balance DECIMAL(20, 8) NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN IF NOT EXISTS agent_recharge_total DECIMAL(20, 8) NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN IF NOT EXISTS agent_user_recharge_total DECIMAL(20, 8) NOT NULL DEFAULT 0;

COMMENT ON COLUMN users.agent_allocatable_balance IS
    '代理商可分配余额（自己充值未分配部分）：给子用户充值的唯一限额依据；分配扣减、扣回退回';
COMMENT ON COLUMN users.agent_recharge_total IS
    '代理商自己充值累计（只增不减，钱包展示用）';
COMMENT ON COLUMN users.agent_user_recharge_total IS
    '名下属用户充值累计（只增不减，钱包展示用；**不进可分配池**，代理商不能再分配出去）';

-- 存量回填：仅对尚未回填过的代理商（agent_recharge_total = 0）执行一次。
UPDATE users
SET agent_recharge_total = GREATEST(balance, 0),
    agent_allocatable_balance = GREATEST(balance, 0),
    updated_at = NOW()
WHERE role = 'agent'
  AND deleted_at IS NULL
  AND agent_recharge_total = 0
  AND balance > 0;

-- 钱包流水：每一次"钱进出代理商账户"的事件都落一条，钱包明细页直接读它。
--
--   kind = self_recharge  代理商自己充值（由支付履约写入，order_id 幂等）
--   kind = user_recharge  名下属用户自己充值（由支付履约写入，order_id 幂等）
--   kind = allocate       代理商给子用户充值（从可分配池扣）
--   kind = reclaim        子用户余额被扣回、按净分配额退回可分配池
--
-- order_id 上建**部分唯一索引**做幂等键：同一笔支付订单只能入账一次
-- （支付履约可能重放：先落账再重试时不会重复加钱）。手工事件 order_id 为 NULL，不受约束。
CREATE TABLE IF NOT EXISTS agent_wallet_ledger (
    id                BIGSERIAL PRIMARY KEY,
    agent_id          BIGINT        NOT NULL,
    user_id           BIGINT,
    kind              VARCHAR(24)   NOT NULL,
    amount            DECIMAL(20, 8) NOT NULL,
    allocatable_after DECIMAL(20, 8) NOT NULL DEFAULT 0,
    order_id          BIGINT,
    note              TEXT,
    created_at        TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_agent_wallet_ledger_agent
    ON agent_wallet_ledger (agent_id, id DESC);

CREATE UNIQUE INDEX IF NOT EXISTS uq_agent_wallet_ledger_order
    ON agent_wallet_ledger (kind, order_id)
    WHERE order_id IS NOT NULL;

COMMENT ON TABLE agent_wallet_ledger IS
    '代理商钱包流水：自己充值/用户充值/分配/退回四类事件；order_id 唯一索引保证支付入账幂等';
