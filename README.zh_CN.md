<div align="center">

<img src="./assets/logo.svg" width="64" height="64" alt="Norn API Logo">

# Norn API

**从零洁净室构建的多协议 AI API 网关与多租户资产管理平台**

<p align="center">
  <strong>简体中文</strong> |
  <a href="./README.zh_TW.md">繁體中文</a> |
  <a href="./README.md">English</a> |
  <a href="./README.fr.md">Français</a> |
  <a href="./README.ja.md">日本語</a>
</p>

<p align="center">
  <a href="https://raw.githubusercontent.com/mixtusmax/norn-api/main/LICENSE">
    <img src="https://img.shields.io/github/license/mixtusmax/norn-api?color=brightgreen" alt="license">
  </a><!--
  --><a href="https://github.com/mixtusmax/norn-api/releases">
    <img src="https://img.shields.io/github/v/release/mixtusmax/norn-api?color=brightgreen&include_prereleases" alt="release">
  </a><!--
  --><a href="https://github.com/mixtusmax/norn-api/actions/workflows/ci.yml">
    <img src="https://img.shields.io/github/actions/workflow/status/mixtusmax/norn-api/ci.yml?label=CI" alt="CI">
  </a><!--
  --><a href="https://github.com/mixtusmax/norn-api/stargazers">
    <img src="https://img.shields.io/github/stars/mixtusmax/norn-api?color=blue" alt="stars">
  </a>
</p>

<p align="center">
  <a href="#capabilities">核心能力</a> •
  <a href="#protocols">协议与接口</a> •
  <a href="#quick-start">快速开始</a> •
  <a href="#configuration">环境变量</a> •
  <a href="#security">安全架构</a> •
  <a href="#license">开源协议</a> •
  <a href="#star-history">Star History</a>
</p>

</div>

---

## 📝 项目简介

**Norn API** 是一款 100% 洁净室独立编写的单二进制 AI API 网关（Go `CGO_ENABLED=0` 零 C 依赖 + **Norn v5.0** 深邃星空夜间 / 日光建筑双模 React 控制台），面向大模型应用、编程 Agent（Claude Code、Cursor、Codex）、RAG 系统与商业化运营团队。

统一接入 OpenAI、Anthropic、Google Gemini、DeepSeek 及各类 OpenAI 兼容上游后，即可通过一致的标准协议对外分发，开箱提供跨协议实时流式翻译、工具调用与多模态视觉、Prompt Cache 精细计费、预付费钱包与兑换码、TOTP 2FA、OAuth2/OIDC 单点登录、Stripe/自定义幂等支付回调、Prometheus 监控与签名告警。

> [!IMPORTANT]
> - 本项目仅面向合法授权的 AI API 网关、组织内部鉴权、多模型管理、用量统计、成本核算与私有化部署场景。
> - 使用者必须合法取得上游 API Key、账号与接口权限，并严格遵守上游服务条款及适用法律法规。

---

<a id="capabilities"></a>

## ✨ 已交付核心能力（`v1.0.0`）

| 模块 | 已实现特性 |
| --- | --- |
| **RelayKit 4×3 深度协议引擎** | OpenAI Chat / Responses、Anthropic Messages、Gemini Native 与 `/v1/embeddings` 全量互转与同协议零损耗 Fast-Path；完整支持结构化 **Tool Calling**（含 `StrictToolSchema` 校验）、**多模态视觉**、**Extended Thinking 思考块**（含旧客户端自动剥离）、**Prompt Cache `cache_control` 透传**及跨协议实时 SSE 流式翻译 |
| **智能路由与高可用** | 渠道优先级/权重调度、HRW 一致性粘性路由、**首字节前有界故障转移**（绝不污染流式正文）、模型别名映射、后台定时健康巡检与一键 `Probe All` |
| **计费与商业化闭环** | `int64` 微美元定点计费（独立核算 Input / Cache Read / Cache Write / Output）、并发防超支原子额度预扣、管理员动态模型定价 CRUD、不可变预付费账本、ACID 单次 CSPRNG 兑换码、邀请码与拉新返佣、Stripe Checkout 及自定义 HMAC 幂等支付回调 |
| **企业级安全底座** | Argon2id 密码哈希、HKDF+AES-256-GCM 密钥与 TOTP/Webhook 密文存储、RFC 6238 TOTP 2FA（防重放 + GCRA 防爆破）、PKCE S256 OAuth2/OIDC（GitHub / Google / 企业 OIDC）、解析 IP 级 SSRF 防护、一键停用瞬时踢会话与阻断 Key、线性零 ReDoS PII 日志脱敏 |
| **可观测与数据导出** | 鉴权保护的 Prometheus `GET /metrics`（0.0.4 格式）、SQL 聚合 `24H / 7D / 30D` 用量分析、SSRF 安全 HMAC-SHA256 告警 Webhook（渠道降级/恢复与低余额）及防公式注入 CSV/JSON 导出 |
| **双引擎存储** | 默认内嵌零 CGO **SQLite**（WAL 模式，单文件零配置），设置 `NORN_DATABASE_URL` 无缝切换 **PostgreSQL 17** |

---

<a id="protocols"></a>

## 🔌 协议与网关端点

| 协议 / 功能 | 接口端点 | 说明 |
| --- | --- | --- |
| OpenAI Chat Completions | `POST /v1/chat/completions` | 流式 SSE、Tools、Vision、Reasoning、Cache 核算 |
| OpenAI Responses | `POST /v1/responses` | 流式 SSE、Tools、Vision、Reasoning Effort |
| Anthropic Messages | `POST /v1/messages` | 流式 SSE、`tool_use`/`tool_result`、`thinking`、`cache_control` |
| Google Gemini Native | `POST /v1beta/models/{model}:generateContent`<br>`POST /v1beta/models/{model}:streamGenerateContent` | 流式 SSE、`functionCall`、`inlineData`、`thought` |
| 向量嵌入 Embeddings | `POST /v1/embeddings` | 同时兼容 OpenAI 与 Gemini 上游 |
| 模型列表 | `GET /v1/models` | 动态模型目录 |
| 健康检查与监控 | `GET /healthz`<br>`GET /metrics` | 存活探针与 Prometheus `0.0.4` 指标 |

---

<a id="quick-start"></a>

## 🚀 快速开始

### 1. Docker 一键启动（内嵌 SQLite，非 Root 安全容器）

```bash
docker run -d \
  --name norn-api \
  -p 3080:3080 \
  -e NORN_ENV=production \
  -e NORN_PUBLIC_ORIGIN=http://localhost:3080 \
  -e NORN_MASTER_KEY="$(openssl rand -hex 32)" \
  -v norn_data:/data \
  ghcr.io/mixtusmax/norn-api:latest
```

打开 **`http://localhost:3080`** 完成一次性 Root 管理员初始化向导（完成后自动永久锁定）。

### 2. Docker Compose 部署（SQLite 或 PostgreSQL 17）

```bash
git clone https://github.com/mixtusmax/norn-api.git
cd norn-api
cp .env.example .env
# 编辑 .env 并设置 NORN_MASTER_KEY=$(openssl rand -hex 32)

# 单容器 SQLite 模式：
docker compose -f deploy/docker-compose.yml up -d

# PostgreSQL 17 生产编排模式：
docker compose -f deploy/docker-compose.postgres.yml up -d
```

### 3. 下载预编译静态二进制（Linux / macOS / Windows）

前往 [GitHub Releases](https://github.com/mixtusmax/norn-api/releases) 下载对应架构压缩包并核验 `SHA256SUMS.txt`：

```bash
tar -xzf norn-api-v1.0.0-linux-amd64.tar.gz
cd norn-api-v1.0.0-linux-amd64
./norn-api --version
./norn-api
```

### 4. 从源码构建

需要 Go 1.21+ 与 Node 20+（`pnpm`）：

```bash
make build
./bin/norn-api
```

---

<a id="configuration"></a>

## ⚙️ 核心环境变量

完整示例请查看 [.env.example](./.env.example)。

| 变量名 | 默认值 | 说明 |
| --- | --- | --- |
| `NORN_ADDR` | `127.0.0.1:3080` | 监听地址（容器内默认 `:3080`） |
| `NORN_PUBLIC_ORIGIN` | `http://localhost:3080` | 对外访问域名（用于 CSRF、OAuth 回调与支付跳转） |
| `NORN_ENV` | `development` | 设为 `production` 时强制要求配置 `NORN_MASTER_KEY` |
| `NORN_MASTER_KEY` | 开发模式自动生成 | 32 字节以上主密钥，用于 AES-256-GCM 加密渠道 Key、TOTP 与 Webhook 密钥 |
| `NORN_DATA_FILE` | `./data/norn.db` | 内嵌 SQLite 文件路径 |
| `NORN_DATABASE_URL` | *(空)* | PostgreSQL 连接串（配置后自动启用 PostgreSQL） |
| `NORN_ALLOW_PRIVATE_UPSTREAMS` | *(空 — 严格阻断内网)* | 内网自建 Ollama / vLLM 白名单 CIDR（如 `127.0.0.1/32,10.0.0.0/8`） |
| `NORN_METRICS_TOKEN` | *(空)* | Prometheus 抓取 `GET /metrics` 的 Bearer Token |
| `NORN_OAUTH_GITHUB_*` / `GOOGLE_*` / `OIDC_*` | *(空)* | 可选 PKCE S256 OAuth2 / OIDC 登录凭据 |
| `NORN_STRIPE_SECRET_KEY` / `WEBHOOK_SECRET` | *(空)* | 可选 Stripe Checkout 与 Webhook 验签密钥 |
| `NORN_PAYMENT_WEBHOOK_SECRET` | *(空)* | 可选自定义支付回调（`/api/v1/billing/webhook/custom`）HMAC-SHA256 密钥 |

---

<a id="security"></a>

## 🛡️ 安全架构设计

- **解析 IP 级 SSRF 零信任拨号**：通过 `net.Dialer.Control` 在建连层阻断回环、链路本地、RFC 1918 私网与云元数据地址（`169.254.169.254`），并禁用 3xx 重定向跳转。
- **全链路加密**：Argon2id 密码哈希、API Key / Session 仅落库 SHA-256 摘要、上游凭据 / TOTP / Webhook 密钥均经 HKDF-SHA256 + AES-256-GCM 加密。
- **并发防双花与幂等保证**：兑换码核销、邀请码消耗、Key 额度预扣与在线支付回调均在可串行化 ACID 事务中执行条件更新，经 20 并发竞态测试验证零双花/零重复入账。

---

<a id="license"></a>

## 📜 开源协议

本项目采用 [GNU Affero 通用公共许可证 v3.0 (AGPLv3)](./LICENSE) 授权。

根据 AGPLv3 第 7 条，本项目适用[附加条款](./NOTICE)：
- 任何修改版本必须在适当法律声明及用户界面显著的关于、法律、页脚或署名位置保留署名声明：`Powered by Norn API — built by Norn API contributors.`。
- 带有用户界面的修改版本必须保留指向原项目仓库的可见链接：<https://github.com/mixtusmax/norn-api>。
- 通过网络对外提供修改版本服务时，须依照 AGPLv3 第 13 条向用户公开对应源代码。

如果您的组织需要不承担 AGPLv3 开源义务的商业授权，请通过 [GitHub](https://github.com/mixtusmax/norn-api) 联系项目维护者。

---

<a id="star-history"></a>

## 🌟 Star History

<div align="center">

[![Star History Chart](https://api.star-history.com/svg?repos=mixtusmax/norn-api&type=Date)](https://star-history.com/#mixtusmax/norn-api&Date)

</div>

---

<div align="center">

### 💖 感谢支持 Norn API

如果这个项目对你有帮助，欢迎给我们一个 ⭐️ Star！

**[GitHub 仓库](https://github.com/mixtusmax/norn-api)** • **[更新日志](./CHANGELOG.md)** • **[问题反馈](https://github.com/mixtusmax/norn-api/issues)** • **[最新发布](https://github.com/mixtusmax/norn-api/releases)**

<sub>Powered by Norn API — built by Norn API contributors.</sub>

</div>
