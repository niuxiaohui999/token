-- 用户余额流水（账户明细账）。
--
-- WHY：在此之前，用户余额只是一个 `users.balance` 数字，没有任何「谁在什么时候把它改了多少」
-- 的权威记录。管理端 /admin/users/:id/balance-history 名义上是流水，实际返回的是
-- `[]RedeemCode`（service/admin_service.go），即从 redeem_codes 反推——因为历史实现里
-- 管理员调余额是靠「伪造一条 admin_balance 类型的兑换码」来留痕的。于是：
--   - 正数充值之外的资金变动（返利转入、促销码、退款扣回、代理商分配）散落在 5 张表；
--   - 兑换码落库失败时余额照改不误（旧实现在 service/admin_user.go 只打日志）；
--   - 用户问「我的钱去哪了」时平台答不上来。
--
-- 本表是**用户级**余额变动的唯一权威流水。对账等式：
--     期初余额 + 本期入账 − 本期出账 − 本期消费 = 期末余额
-- 其中「本期消费」= category='consume' 的合计（与 usage_logs.actual_cost 同源同事务）。
--
-- 口径：金额 DECIMAL(20,8) 与 users.balance 对齐；created_at 为 TIMESTAMPTZ（UTC 存储），
-- 账期切分由应用层按北京时间做，不在这里做时区转换。
--
-- 幂等：本迁移可重复执行。

CREATE TABLE IF NOT EXISTS user_balance_ledger (
    id             BIGSERIAL PRIMARY KEY,
    user_id        BIGINT        NOT NULL,
    kind           VARCHAR(32)   NOT NULL,
    category       VARCHAR(16)   NOT NULL DEFAULT 'income',
    amount         DECIMAL(20,8) NOT NULL,
    balance_before DECIMAL(20,8),
    balance_after  DECIMAL(20,8),
    frozen_after   DECIMAL(20,8),
    ref_type       VARCHAR(32),
    ref_id         VARCHAR(64),
    ref_no         VARCHAR(128),
    note           TEXT,
    operator_id    BIGINT,
    created_at     TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE user_balance_ledger IS
    '用户余额流水（账户明细账）：每次余额变动的权威记录，账单/对账单的唯一数据源';
COMMENT ON COLUMN user_balance_ledger.user_id IS
    '余额被变动的用户 id';
COMMENT ON COLUMN user_balance_ledger.kind IS
    '变动细类：admin_adjust/admin_set/redeem/payment/refund/refund_rollback/promo/affiliate_rebate/agent_allocate/agent_reclaim/usage/batch_image_*/oauth_bonus/system';
COMMENT ON COLUMN user_balance_ledger.category IS
    '账务大类：income=入账（余额增加），expense=出账（余额减少的非消费项，如退款扣回），consume=消费（按量计费扣费）';
COMMENT ON COLUMN user_balance_ledger.amount IS
    '带符号的余额变动量（+ 入账 / − 出账）；DECIMAL(20,8) 与 users.balance 同精度';
COMMENT ON COLUMN user_balance_ledger.balance_before IS
    '变动前余额快照；历史回填行为 NULL（回填时无法还原当时快照）';
COMMENT ON COLUMN user_balance_ledger.balance_after IS
    '变动后余额快照；历史回填行为 NULL';
COMMENT ON COLUMN user_balance_ledger.frozen_after IS
    '变动后冻结余额快照（批量生图预扣场景）；其余场景为 NULL';
COMMENT ON COLUMN user_balance_ledger.ref_type IS
    '关联单据类型：redeem_code/payment_order/usage_log/agent_wallet_ledger/…';
COMMENT ON COLUMN user_balance_ledger.ref_id IS
    '关联单据主键（与 ref_type 合用作为幂等键）';
COMMENT ON COLUMN user_balance_ledger.ref_no IS
    '关联单据可读单号（兑换码、订单号、request_id 等），供用户核对';
COMMENT ON COLUMN user_balance_ledger.note IS
    '备注（展示给用户的说明文案）';
COMMENT ON COLUMN user_balance_ledger.operator_id IS
    '操作人用户 id；系统/计费产生时为 NULL';
COMMENT ON COLUMN user_balance_ledger.created_at IS
    '变动发生时间（TIMESTAMPTZ，UTC 存储；账期按北京时间切分）';

-- 明细账主查询：按用户倒序翻页
CREATE INDEX IF NOT EXISTS idx_user_balance_ledger_user
    ON user_balance_ledger (user_id, id DESC);

-- 账期聚合：按用户 + 时间范围扫
CREATE INDEX IF NOT EXISTS idx_user_balance_ledger_user_created
    ON user_balance_ledger (user_id, created_at DESC);

-- 按细类过滤/汇总
CREATE INDEX IF NOT EXISTS idx_user_balance_ledger_user_kind
    ON user_balance_ledger (user_id, kind);

-- 按账务大类汇总（对账单）
CREATE INDEX IF NOT EXISTS idx_user_balance_ledger_user_category
    ON user_balance_ledger (user_id, category, created_at);

-- 幂等键：同一张单据的同一类变动只能落一条流水（如同一支付订单重复履约）。
-- ref_id 为空的行（系统修正、无单据的调整）不参与唯一性约束。
CREATE UNIQUE INDEX IF NOT EXISTS uq_user_balance_ledger_ref
    ON user_balance_ledger (kind, ref_type, ref_id)
    WHERE ref_id IS NOT NULL;

-- ── 历史回填 ────────────────────────────────────────────────────────────────
-- 历史实现里，「钱进用户余额」几乎全部经由 redeem_codes：卡密兑换直接消耗兑换码；
-- 在线充值履约会先建一条 recharge_code 再走同一条兑换链路；管理员调余额则伪造一条
-- admin_balance 兑换码。因此 redeem_codes 就是可用的历史入账凭据。
-- 回填行 balance_before/balance_after 留 NULL，note 标注来源便于区分。
INSERT INTO user_balance_ledger (user_id, kind, category, amount, ref_type, ref_no, note, created_at)
SELECT rc.used_by,
       CASE WHEN rc.type = 'admin_balance' THEN 'admin_adjust' ELSE 'redeem' END,
       CASE WHEN rc.value >= 0 THEN 'income' ELSE 'expense' END,
       rc.value,
       'redeem_code',
       rc.code,
       '历史数据回填（迁移 250，来源 redeem_codes）',
       COALESCE(rc.used_at, rc.created_at)
FROM redeem_codes rc
WHERE rc.used_by IS NOT NULL
  AND rc.value <> 0
  AND rc.status = 'used'
  AND rc.used_by > 0
ON CONFLICT DO NOTHING;

-- 代理商给名下子用户分配/扣回的余额变动同样落在 agent_wallet_ledger 上，
-- 这里按其 user_id 回填到子用户的明细账。
-- 注意只取 allocate/reclaim：代理商「自己充值」和「名下用户充值」两个 kind 改的是
-- 代理商本人的 balance（或不改 balance），把它们算到付款人名下会张冠李戴。
INSERT INTO user_balance_ledger (user_id, kind, category, amount, ref_type, ref_no, note, created_at)
SELECT awl.user_id,
       CASE WHEN awl.kind = 'allocate' THEN 'agent_allocate' ELSE 'agent_reclaim' END,
       CASE WHEN awl.kind = 'allocate' THEN 'income' ELSE 'expense' END,
       CASE WHEN awl.kind = 'allocate' THEN awl.amount ELSE -awl.amount END,
       'agent_wallet_ledger',
       awl.id::text,
       COALESCE(NULLIF(BTRIM(awl.note), ''), '代理商钱包流水回填（迁移 250）'),
       awl.created_at
FROM agent_wallet_ledger awl
WHERE awl.user_id IS NOT NULL
  AND awl.user_id > 0
  AND awl.kind IN ('allocate', 'reclaim')
  AND awl.amount > 0
ON CONFLICT DO NOTHING;
