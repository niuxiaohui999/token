# Model Pricing Data

本目录存放**人民币口径**的模型价目表，作为平台定价的兜底数据源。

## 重要：币种口径

**本文件中的价格全部是人民币（元）**，不是美元。

本平台的价格数据一律以人民币为基准，运行时代码中不存在任何汇率换算：

- 本文件（内置兜底目录）
- 数据库 `groups` / `channels` 的自定义价
- `backend/internal/service/pricing_service.go` 中的 Go 内置兜底常量

历史沿革：本文件原先是 LiteLLM 上游目录的美元副本，由 `pricing.remote_url`
在线拉取更新。为彻底去除美元与汇率，已改为**离线维护的人民币目录**，
并关闭了上游拉取（`pricing.remote_url` 默认置空）。

## 换算与维护

换算由 `backend/scripts/sync_cny_pricing.py` 完成，该脚本是全仓库唯一出现
汇率的地方，只在人工维护时离线执行：

```bash
# 从上游拉最新美元目录，按 7.2 换算后覆盖本文件（新增模型或调价时用）
python backend/scripts/sync_cny_pricing.py --from-upstream

# 调整换算系数
python backend/scripts/sync_cny_pricing.py --from-upstream --rate 7.1
```

脚本只换算「价格」语义字段（字段名含 `cost` 且不含 `multiplier`），
刻意保留以下字段原值：

| 保留字段 | 原因 |
|---|---|
| `long_context_*_cost_multiplier` | 无量纲倍率，乘汇率会破坏倍数语义 |
| `long_context_input_token_threshold` | token 计数 |
| `max_*_tokens` / `tool_use_system_prompt_tokens` | token 计数 |
| `provider_specific_entry` | 区域/档位倍率，后端未消费 |

`search_context_cost_per_query` 是嵌套价格对象，其数值逐项换算。

## 生效方式

`pricingService` 启动时的加载顺序：

1. `pricing.remote_url` 为空时（当前默认），**直接以本文件为准**，
   并把它复制进 `pricing.data_dir` 覆盖掉历史残留缓存
2. 若上游拉取被重新开启，则先读 `data_dir` 缓存，再叠加
   `pricing.override_file` / `pricing.fallback_file`

第 1 步的覆盖行为是为了处理迁移残留：关闭上游之前下载的
`data_dir/model_pricing.json` 是美元文件，若直接加载会让美元价格重新进入内存。
因此修改本文件后只需重启服务即可自动生效，无需人工清缓存：

```bash
kubectl rollout restart deploy/stf -n <ns>
```

## 自动更新说明

上游自动更新已按产品决策关闭。人民币售价是平台自己的商务决策，
不应被上游美元价格的变动静默改变。需要跟进上游调价时，手工执行上面的
`--from-upstream` 命令并重新发版。

Last updated: 2026-09-10（人民币口径首次落地）
