-- 代理商编号：DL01、DL02…（按 id 顺序发号，只增不复用；仅管理端使用记录里跟在用户名后显示）。
--
-- 用户口径（2026-10-12）：给代理商一个编号，管理员的「使用记录」里能在用户名后面看到
-- `#DL01` 这样的标记，用来一眼看出这条用量属于哪个代理商；**只在管理员视图显示**，
-- 代理商端/用户端的使用记录保持原样（前端按观看者角色门控，见 UsageTable）。
--
-- 为什么用序列而不是 max+1：发号点在「提升为代理商」的事务里，max+1 并发会撞号；
-- 序列天然单调、无锁竞争，且撤销代理商后号码**不回收**（历史记录里的编号不会指到别人身上）。
--
-- 格式：'DL' || lpad(seq, 2, '0') ⇒ DL01…DL99、DL100（超过两位自然进位，不截断）。

ALTER TABLE users ADD COLUMN IF NOT EXISTS agent_code VARCHAR(16);

COMMENT ON COLUMN users.agent_code IS
    '代理商编号：DL01 起顺序发号（序列 agent_code_seq）；仅管理端使用记录展示为 #<编号>';

-- 一个编号只能属于一个代理商（NULL 不受约束：普通用户、已撤销的都不占号）
CREATE UNIQUE INDEX IF NOT EXISTS uq_users_agent_code
    ON users (agent_code)
    WHERE agent_code IS NOT NULL;

CREATE SEQUENCE IF NOT EXISTS agent_code_seq;

-- 存量回填：按 id 顺序给现有代理商发号（幂等：只补 agent_code IS NULL 的）
WITH ordered AS (
    SELECT id, row_number() OVER (ORDER BY id) AS rn
    FROM users
    WHERE role = 'agent' AND deleted_at IS NULL AND agent_code IS NULL
)
UPDATE users u
SET agent_code = 'DL' || lpad(o.rn::text, 2, '0'),
    updated_at = NOW()
FROM ordered o
WHERE u.id = o.id;

-- 序列对齐到已用最大号 +1（is_called=false ⇒ 下一次 nextval 就是这个值，不会撞号）
SELECT setval(
    'agent_code_seq',
    COALESCE((SELECT max(substring(agent_code from 3))::int FROM users WHERE agent_code IS NOT NULL), 0) + 1,
    false
);
