# Changelog

All notable changes to **Norn API** are documented in this file.

## [v1.0.0] - 2026-12-27

Initial clean-room production release of **Norn API** (AGPLv3, zero-CGO Go static binary + Norn Design System v5.0 React console).

### Highlights
- **Core Multi-Protocol Gateway (001)**: OpenAI Chat Completions, OpenAI Responses, Anthropic Messages, and Google Gemini Native routing with HRW sticky sessions, bounded pre-first-byte failover, fixed-point `int64` micro-USD prompt-cache billing, atomic spend-cap reservation, Argon2id/AES-256-GCM/SSRF/GCRA security primitives, and dual SQLite / PostgreSQL 17 storage.
- **Multi-Tenant Governance, Billing & Security (002)**: Full 15-screen Norn v5.0 console (Pure Abyss Night & Solarium Daylight), multi-user RBAC & instant suspension kill-switch, prepaid wallet ledger, ACID single-use CSPRNG redemption vouchers, RFC 6238 TOTP 2FA with replay protection, session revocation, SQL-backed `24H/7D/30D` analytics, model alias rewriting, and linear zero-ReDoS PII log redaction.
- **Deep RelayKit Protocol Engine (003)**: Full 4-protocol structured Tool Calling (including `StrictToolSchema` validation), Multimodal Vision (`image_url` / validated base64 `inlineData`), Extended Thinking blocks (`StripReasoningLegacy`), Anthropic `cache_control` breakpoint preservation (with surgical model patching on aliased same-protocol pass-through), live cross-protocol SSE streaming translation (including incremental tool call JSON deltas), `/v1/embeddings` (OpenAI & Gemini), and Playground multimodal/tools/thinking UI.
- **Production Operations & Observability (004)**: Admin dynamic Model Catalog & Pricing CRUD, zero-dependency Prometheus `GET /metrics` (`0.0.4`, Bearer token or Admin session), active background channel health prober & `Probe All`, SSRF-safe HMAC-SHA256 alert webhooks (channel degraded/recovered & low balance) with delivery log, and formula-safe CSV/JSON exports.
- **Commercialization Loop (005)**: Fail-closed public self-registration, concurrency-proof atomic invite codes with signup & referral bonuses, PKCE S256 OAuth2/OIDC SSO (GitHub, Google, generic OIDC), Stripe Checkout integration, and replay-proof HMAC-verified idempotent Stripe & custom payment webhooks.
- **Release & Deployment**: Hardened non-root multi-stage Docker image (`ghcr.io/mixtusmax/norn-api`), SQLite & PostgreSQL 17 Compose stacks, GitHub Actions CI & automated multi-arch release workflows, and cross-platform static binaries (`linux/darwin/windows`, `amd64/arm64`).
