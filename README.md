<div align="center">

<img src="./assets/logo.svg" width="64" height="64" alt="Norn API Logo">

# Norn API

**A clean-room, multi-protocol AI gateway for models, applications, and agents**

<p align="center">
  <a href="./README.zh_CN.md">简体中文</a> |
  <a href="./README.zh_TW.md">繁體中文</a> |
  <strong>English</strong> |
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
  <a href="#capabilities">Capabilities</a> •
  <a href="#protocols">Protocols</a> •
  <a href="#quick-start">Quick Start</a> •
  <a href="#configuration">Configuration</a> •
  <a href="#security">Security</a> •
  <a href="#license">License</a> •
  <a href="#star-history">Star History</a>
</p>

</div>

---

## 📝 Overview

**Norn API** is a clean-room, single-binary AI API gateway and multi-tenant asset management platform written in Go (`CGO_ENABLED=0`, zero C dependencies) with a dual-mode **Norn v5.0** React console (**Pure Abyss Night** & **Solarium Architectural Daylight**).

Connect OpenAI, Anthropic, Google Gemini, DeepSeek, or any OpenAI-compatible upstream once—then serve coding agents (Claude Code, Cursor, Codex), RAG apps, and teams through unified endpoints with live cross-protocol streaming, prompt-cache accounting, prepaid billing, TOTP 2FA, OAuth2/OIDC SSO, Prometheus `/metrics`, and signed webhooks.

> [!IMPORTANT]
> - Intended strictly for lawful and authorized AI API gateway, organizational access control, multi-model routing, usage accounting, and private deployment scenarios.
> - Operators must lawfully obtain upstream API keys, accounts, and model permissions, and comply with all upstream terms of service and applicable regulations.

---

<a id="capabilities"></a>

## ✨ Shipped Capabilities (`v1.0.0`)

| Area | Implemented Features |
| --- | --- |
| **RelayKit 4×3 Protocol Engine** | Live translation & same-protocol zero-loss fast path across OpenAI Chat, OpenAI Responses, Anthropic Messages, Gemini Native, and `/v1/embeddings` — with structured **Tool Calling** (plus `StrictToolSchema`), **Multimodal Vision**, **Extended Thinking** (`StripReasoningLegacy`), **Prompt Cache** `cache_control` pass-through, and live cross-protocol SSE streaming |
| **Smart Routing & Reliability** | Channel priority/weight ranking, HRW sticky session affinity, bounded **pre-first-byte failover** (never corrupts mid-stream output), model alias rewriting, active background health prober, and manual `Probe All` |
| **Billing & Commercialization** | Fixed-point `int64` micro-USD accounting with independent input / cache-read / cache-write / output multipliers, atomic quota pre-reservation, dynamic model pricing CRUD, prepaid wallet ledger, ACID single-use CSPRNG vouchers, self-registration with atomic invite/referral bonuses, Stripe Checkout & custom signed idempotent payment webhooks |
| **Access & Hardened Security** | Argon2id password hashing, HKDF + AES-256-GCM encrypted upstream keys & TOTP/webhook secrets, RFC 6238 TOTP 2FA with replay guard, PKCE S256 OAuth2/OIDC SSO (GitHub / Google / generic OIDC), GCRA rate limiting, resolved-IP SSRF protection, instant user suspension, linear zero-ReDoS PII log redaction, and immutable security audit trail |
| **Observability & Exports** | Authenticated Prometheus `GET /metrics` (`0.0.4`), SQL-backed `24H / 7D / 30D` Usage Analytics, SSRF-safe HMAC-SHA256 alert webhooks (channel degraded/recovered & low balance), and formula-safe CSV/JSON exports |
| **Dual-Engine Persistence** | Embedded zero-CGO **SQLite** (WAL mode, zero setup) by default, or **PostgreSQL 17** via `NORN_DATABASE_URL` |

---

<a id="protocols"></a>

## 🔌 Protocols & Gateway Endpoints

| Protocol / Function | Endpoint | Notes |
| --- | --- | --- |
| OpenAI Chat Completions | `POST /v1/chat/completions` | Streaming SSE, Tools, Vision, Reasoning, Cache accounting |
| OpenAI Responses | `POST /v1/responses` | Streaming SSE, Tools, Vision, Reasoning effort |
| Anthropic Messages | `POST /v1/messages` | Streaming SSE, `tool_use`/`tool_result`, `thinking`, `cache_control` |
| Google Gemini Native | `POST /v1beta/models/{model}:generateContent`<br>`POST /v1beta/models/{model}:streamGenerateContent` | Streaming SSE, `functionCall`, `inlineData`, `thought` |
| Vector Embeddings | `POST /v1/embeddings` | OpenAI-compatible & Gemini (`embedContent` / `batchEmbedContents`) |
| Model Catalog | `GET /v1/models` | Live dynamic model catalog |
| Health & Metrics | `GET /healthz`<br>`GET /metrics` | Health probe & Prometheus `0.0.4` (Admin session or `NORN_METRICS_TOKEN`) |

---

<a id="quick-start"></a>

## 🚀 Quick Start

### 1. Docker One-Liner (SQLite, Non-Root Container)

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

Open **`http://localhost:3080`** to complete the one-time root administrator setup wizard (permanently locks once initialized).

### 2. Docker Compose (SQLite or PostgreSQL 17)

```bash
git clone https://github.com/mixtusmax/norn-api.git
cd norn-api
cp .env.example .env
# Edit .env and set NORN_MASTER_KEY=$(openssl rand -hex 32)

# Embedded SQLite (single container):
docker compose -f deploy/docker-compose.yml up -d

# Or PostgreSQL 17 production stack:
docker compose -f deploy/docker-compose.postgres.yml up -d
```

### 3. Prebuilt Static Binary (Linux / macOS / Windows)

Download the latest archive from [GitHub Releases](https://github.com/mixtusmax/norn-api/releases), verify `SHA256SUMS.txt`, extract, and run:

```bash
tar -xzf norn-api-v1.0.0-linux-amd64.tar.gz
cd norn-api-v1.0.0-linux-amd64
./norn-api --version
./norn-api
```

### 4. Build From Source

Requires Go 1.21+ and Node 20+ (`pnpm`):

```bash
make build
./bin/norn-api
```

---

<a id="configuration"></a>

## ⚙️ Key Environment Variables

See [.env.example](./.env.example) for the complete reference.

| Variable | Default | Description |
| --- | --- | --- |
| `NORN_ADDR` | `127.0.0.1:3080` | HTTP listen address (`:3080` in Docker) |
| `NORN_PUBLIC_ORIGIN` | `http://localhost:3080` | Canonical external URL (CSRF, OAuth callbacks, Stripe return URLs) |
| `NORN_ENV` | `development` | Set `production` to enforce explicit `NORN_MASTER_KEY` |
| `NORN_MASTER_KEY` | auto-generated in dev | 32+ byte secret key for AES-256-GCM credential & TOTP encryption |
| `NORN_DATA_FILE` | `./data/norn.db` | Embedded SQLite path (ignored when `NORN_DATABASE_URL` is set) |
| `NORN_DATABASE_URL` | *(empty)* | PostgreSQL connection URI (e.g. `postgres://norn:pass@host:5432/norn`) |
| `NORN_ALLOW_PRIVATE_UPSTREAMS` | *(empty — strict block)* | Opt-in CIDR allowlist for self-hosted Ollama / vLLM (e.g. `127.0.0.1/32,10.0.0.0/8`) |
| `NORN_METRICS_TOKEN` | *(empty)* | Static Bearer token for Prometheus scrapes on `GET /metrics` |
| `NORN_OAUTH_GITHUB_*` / `GOOGLE_*` / `OIDC_*` | *(empty)* | Optional PKCE S256 OAuth2 / OIDC SSO provider credentials |
| `NORN_STRIPE_SECRET_KEY` / `WEBHOOK_SECRET` | *(empty)* | Optional Stripe Checkout & `Stripe-Signature` webhook settlement |
| `NORN_PAYMENT_WEBHOOK_SECRET` | *(empty)* | Optional HMAC-SHA256 secret for `POST /api/v1/billing/webhook/custom` |

---

<a id="security"></a>

## 🛡️ Security Architecture

- **Zero-Trust Upstream Dialer**: Resolves DNS and blocks loopback, link-local, RFC 1918 private, and cloud metadata (`169.254.169.254`) CIDRs at socket dial time (`net.Dialer.Control`) with HTTP 3xx redirects disabled.
- **Cryptography at Rest & In Transit**: Argon2id (`m=64MiB, t=3, p=4`) passwords, SHA-256 hashed API keys & session tokens, HKDF-SHA256 + AES-256-GCM encrypted upstream channel keys, TOTP secrets, and webhook signing secrets.
- **Concurrency-Proof Monetary & Auth Invariants**: Serializable ACID transactions guard voucher redemption, invite consumption, API key spend caps, and online payment webhook settlement against race double-spend/double-credit.

---

<a id="license"></a>

## 📜 License

This project is licensed under the [GNU Affero General Public License v3.0 (AGPLv3)](./LICENSE).

Additional terms under AGPLv3 Section 7 apply (see [NOTICE](./NOTICE)):
- Modified versions must preserve the attribution notice `Powered by Norn API — built by Norn API contributors.` in appropriate legal notices and in any prominent about, legal, footer, or attribution location in the user interface.
- Modified versions that present a user interface must preserve a visible link to the original repository: <https://github.com/mixtusmax/norn-api>.
- Modified versions made available over a network must provide Corresponding Source under AGPLv3 as required by Section 13.

For commercial licensing inquiries without AGPLv3 copyleft obligations, please contact the maintainers via [GitHub](https://github.com/mixtusmax/norn-api).

---

<a id="star-history"></a>

## 🌟 Star History

<div align="center">

[![Star History Chart](https://api.star-history.com/svg?repos=mixtusmax/norn-api&type=Date)](https://star-history.com/#mixtusmax/norn-api&Date)

</div>

---

<div align="center">

### 💖 Thanks for supporting Norn API

If this project helps you, consider giving it a ⭐️ Star!

**[GitHub Repository](https://github.com/mixtusmax/norn-api)** • **[Changelog](./CHANGELOG.md)** • **[Issues](https://github.com/mixtusmax/norn-api/issues)** • **[Releases](https://github.com/mixtusmax/norn-api/releases)**

<sub>Powered by Norn API — built by Norn API contributors.</sub>

</div>
