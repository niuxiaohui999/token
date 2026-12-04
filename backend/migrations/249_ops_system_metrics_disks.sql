-- Ops 仪表盘系统卡片：把「服务器两块磁盘」纳入系统指标快照。
--
-- 设计取舍：用 JSONB 存磁盘列表（而不是逐盘固定列），后续增/删磁盘不必再改 schema；
-- 前端按数组渲染，缺哪块就少一张卡片。
--
-- 采集口径（见 service/ops_metrics_collector.go collectDiskStats）：
--   /            容器内 statfs 得到的就是宿主 / 分区（overlay 的底层文件系统）
--   /host/data   需要宿主 /data 以只读方式挂进应用容器（compose: - /data:/host/data:ro）
--                未挂载时该项自动跳过，不会报错。

ALTER TABLE ops_system_metrics
    ADD COLUMN IF NOT EXISTS disks JSONB;

COMMENT ON COLUMN ops_system_metrics.disks IS
    '磁盘使用快照，数组：[{"key":"system","path":"/","total_mb":40960,"used_mb":26624,"usage_percent":67.0}]';
