<div align="center">

# STF

**AI API 网关平台 · 订阅配额分发管理**

多上游账号池 · OpenAI / Anthropic 兼容入口 · 配额与计费 · 订阅制分发

[![Go](https://img.shields.io/badge/Go-1.27.0-00ADD8.svg)](https://go.dev/)
[![Vue](https://img.shields.io/badge/Vue-3.4+-4FC08D.svg)](https://vuejs.org/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-15+-336791.svg)](https://www.postgresql.org/)
[![Redis](https://img.shields.io/badge/Redis-7+-DC382D.svg)](https://redis.io/)
[![License](https://img.shields.io/badge/License-LGPL--3.0-blue.svg)](LICENSE)

</div>

## 简介

STF 是一套自托管的 AI API 网关。它把上游模型服务（渠道）收敛成一组统一入口，按订阅或配额把调用能力分发给下游用户，并在中间完成鉴权、限额、计量、计费和审计。

管理台（Vue 3）与后端（Go）同仓，不依赖外部 SaaS，落地只需要一个 PostgreSQL、一个 Redis 和一份配置文件。

## 核心能力

| 模块 | 说明 |
| --- | --- |
| 协议入口 | 对外提供 OpenAI 兼容（`/v1/chat/completions`、`/v1/images`、`/v1/models`）与 Anthropic 兼容（`/v1/messages`）接口，支持流式与长上下文 |
| 渠道与账号池 | 上游渠道按分组管理，支持多账号、权重与健康检查；渠道路由可绑定到分组 |
| API Key | Key 的签发、吊销、按 Key 限额、按 Key 限速与绑定分组 |
| 配额与订阅 | 账号配额发放、重置周期、可调度判定；订阅制分发与额度回收 |
| 计量与计费 | Token 计量（含缓存命中、长上下文档位）、倍率配置、账单与对账 |
| 支付 | 支持在线支付渠道（Stripe / Airwallex 等），订单与充值流水落库 |
| 异步任务 | 图片、视频等异步生成任务的任务化封装与轮询接口（`/api/v3/contents/generations/tasks`） |
| 渠道监控 | 渠道可用性探测与监控 v2 的安全默认值策略 |
| 账号体系 | 邮箱、微信、钉钉、OIDC、LinuxDO 等登录方式，JWT 会话与撤销 |
| 合规与审计 | AIGC 内容标识、操作审计（security audit）、管理端合规说明 |
| 插件 | 网关插件机制，见 `docs/PLUGIN_DEVELOPMENT.md` |

## 技术栈

| 层 | 选型 |
| --- | --- |
| 后端 | Go 1.27，`net/http` 自建路由，ent 作为 ORM |
| 存储 | PostgreSQL 15+（主库）、Redis 7+（缓存 / 限流 / 会话） |
| 前端 | Vue 3 + TypeScript + Vite + Tailwind CSS + Pinia，包管理用 pnpm |
| 部署 | Docker Compose（`deploy/`）、systemd 单元、Caddy 反向代理 |

## 目录结构

```
backend/
  cmd/
    server/                        主服务入口
    jwtgen/                        JWT 生成工具
    profit-preview/                利润预估离线计算
    cleanup-ingress-reject-logs/   网关拒绝日志清理
  internal/
    handler/        HTTP 入口（鉴权、API Key、计费、支付、异步任务…）
    service/        业务逻辑
    repository/     数据访问
    model/          领域模型
    middleware/     鉴权、限流、审计
    payment/        支付渠道适配
    integration/    上游服务集成
    securityaudit/  安全审计
  ent/               ent 生成的 ORM 代码
  migrations/        数据库迁移
frontend/           Vue 3 管理台
deploy/             Docker、systemd、Caddy、安装脚本
docs/               接入与设计文档
openspec/           变更提案与规格
```

## 快速开始

### Docker Compose

```bash
git clone git@github.com:niuxiaohui999/token.git stf
cd stf/deploy

cp .env.example .env
# 编辑 .env，至少改这三项：
#   POSTGRES_PASSWORD=  数据库密码
#   ADMIN_PASSWORD=     管理台初始密码
#   JWT_SECRET=         会话签名密钥（随机长串）

docker compose up -d
docker compose logs -f stf
```

服务默认监听 `8080`，浏览器打开 `http://localhost:8080` 即为管理台。

首次启动时 `AUTO_SETUP=true` 会自动建表，并在容器内 `/app/data/config.yaml` 生成运行配置；重装或迁移时该目录挂载在 `stf_data` 卷上，不要随手 `down -v`。

### 关键环境变量

| 变量 | 说明 |
| --- | --- |
| `BIND_HOST` / `SERVER_PORT` | 监听地址与端口，默认 `0.0.0.0:8080` |
| `POSTGRES_USER` / `POSTGRES_PASSWORD` / `POSTGRES_DB` | 数据库连接与初始化 |
| `REDIS_PASSWORD` / `REDIS_DB` | Redis 连接 |
| `ADMIN_EMAIL` / `ADMIN_PASSWORD` | 管理台账户 |
| `JWT_SECRET` | JWT 签名密钥，生产必须替换 |
| `LOG_LEVEL` / `LOG_FORMAT` | 日志级别与格式（`json` / `text`） |

完整清单见 `deploy/.env.example`，逐项注释。

### 本地开发

后端：

```bash
cd backend
go build ./cmd/server
```

前端（Vite 已配好到后端的代理）：

```bash
cd frontend
pnpm install
pnpm dev
```

## 文档

| 文档 | 内容 |
| --- | --- |
| `DEV_GUIDE.md` | 开发约定与提交流程 |
| `deploy/DOCKER.md` | Docker 部署细节 |
| `deploy/EDGE_SECURITY.md` | 边缘防护与反代安全 |
| `docs/PAYMENT_CN.md` / `docs/PAYMENT.md` | 支付接入 |
| `docs/ADMIN_PAYMENT_INTEGRATION_API.md` | 管理端支付对接 API |
| `docs/ASYNC_IMAGE_TASKS.md` | 异步图片任务接口 |
| `docs/BATCH_IMAGE_MVP.md` | 批量图片 |
| `docs/COMPOSITE_GROUPS.md` | 复合分组 |
| `docs/channel-monitor-v2-safe-defaults.md` | 渠道监控 v2 默认策略 |
| `docs/PLUGIN_DEVELOPMENT.md` | 插件开发 |
| `docs/legal/admin-compliance.zh.md` | 管理端合规说明 |

## 许可

LGPL-3.0，详见 [LICENSE](LICENSE)。

本项目基于 [Wei-Shaw/sub2api](https://github.com/Wei-Shaw/sub2api)（LGPL-3.0）修改而来。
原项目的产品名、界面文案、部署形态与上游渠道适配层均有改动，并新增了计费、配额、订阅与
审计相关扩展。完整的改动范围与来源说明见 [NOTICE](NOTICE)。

## 合规提示

本项目仅用于技术研究与自建网关场景。使用者需自行确认上游服务商的条款与所在地法律法规，包括生成式人工智能服务的备案、内容标识与数据留存要求；因使用本项目产生的账号封禁、服务中断、数据丢失等风险由使用者自行承担。
