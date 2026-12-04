-- 计费日志不得随父对象级联删除（user / account / api_key）。
--
-- 背景（2026-09-15 生产事故复盘）：
--   usage_logs 的 user_id / api_key_id / account_id 三个外键此前是 ON DELETE CASCADE。
--   物理删除一个用户、一个上游账号或一个 API Key，会由数据库**静默**级联删除该对象
--   名下的全部历史计费记录，且不可恢复。实测取证：清理 3 个临时 API Key 即抹掉 3 条
--   usage_logs（余额已扣、账单消失），只剩 usage_billing_dedup 的孤儿记录作为唯一物证；
--   统计计数器显示两表 n_tup_ins 完全一致（1473），而 usage_logs 多删了 3 条。
--
-- 改为 ON DELETE RESTRICT：
--   物理删除父行时，若仍存在引用它的计费日志，删除会被数据库**拒绝**（需先把日志
--   归档或迁移），而不是静默丢日志。日常的软删（deleted_at 打标、行保留）不触发
--   任何外键动作，完全不受影响。
--
-- group_id / subscription_id 维持 ON DELETE SET NULL（可空引用，日志留存且不阻断删除），
-- 本迁移不动它们。
--
-- 幂等：先 DROP IF EXISTS 再 ADD，重复执行安全。

ALTER TABLE usage_logs DROP CONSTRAINT IF EXISTS usage_logs_user_id_fkey;
ALTER TABLE usage_logs DROP CONSTRAINT IF EXISTS usage_logs_api_key_id_fkey;
ALTER TABLE usage_logs DROP CONSTRAINT IF EXISTS usage_logs_account_id_fkey;

ALTER TABLE usage_logs
    ADD CONSTRAINT usage_logs_user_id_fkey
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE RESTRICT;

ALTER TABLE usage_logs
    ADD CONSTRAINT usage_logs_api_key_id_fkey
        FOREIGN KEY (api_key_id) REFERENCES api_keys(id) ON DELETE RESTRICT;

ALTER TABLE usage_logs
    ADD CONSTRAINT usage_logs_account_id_fkey
        FOREIGN KEY (account_id) REFERENCES accounts(id) ON DELETE RESTRICT;
