<div align="center">

# Norn API

**An AI gateway for models, applications, and agents**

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
  --><a href="https://github.com/mixtusmax/norn-api/stargazers">
    <img src="https://img.shields.io/github/stars/mixtusmax/norn-api?color=blue" alt="stars">
  </a>
</p>

<p align="center">
  <a href="#capabilities">Capabilities</a> •
  <a href="#protocols">Protocols</a> •
  <a href="#quick-start">Quick Start</a> •
  <a href="#license">License</a> •
  <a href="#star-history">Star History</a>
</p>

</div>

---

## 📝 Project Description

**Norn API** is a clean-room, self-hosted AI gateway and asset management platform designed for models, applications, and coding agents. Connect upstream model providers, expose consistent APIs to your clients, and manage routing, access control, quotas, usage analytics, and billing in one place.

Built from the ground up with clean architecture, Norn API lets teams and operators route traffic across OpenAI, Anthropic, Google Gemini, Azure OpenAI, AWS Bedrock, Vertex AI, DeepSeek, Qwen, and OpenAI-compatible providers without reconfiguring downstream clients.

> [!IMPORTANT]
> - This project is intended strictly for lawful and authorized AI API gateway, organizational access control, multi-model routing, usage accounting, and private deployment scenarios.
> - Operators must lawfully obtain upstream API keys, accounts, and model permissions, and comply with all upstream terms of service and applicable laws and regulations.

> [!WARNING]
> When operating this software as a public generative AI service or API platform, ensure you complete all applicable regulatory, content safety, filing, licensing, tax, and upstream authorization requirements in your jurisdiction.

---

<a id="capabilities"></a>

## ✨ Capabilities

| Area | Planned & Core Capabilities |
| --- | --- |
| Unified model access | OpenAI Chat Completions, OpenAI Responses, Anthropic Messages, and Gemini APIs with streaming, tool calling, reasoning, and multimodal support |
| Intelligent routing | Model alias mapping, channel priorities and weights, automatic failover/retries, session affinity, and multi-key load balancing |
| Usage & billing | Quotas, subscriptions, per-request token & prompt-cache accounting, flexible model pricing, and detailed usage logs |
| Access & security | Multi-user & group isolation, scoped API keys, model/IP allowlists, RBAC, and audit logging |
| Web console | Modern admin and user dashboard for channels, models, keys, real-time analytics, and interactive playground |

---

<a id="protocols"></a>

## 🔌 Protocols & Endpoints

| Protocol | Endpoints |
| --- | --- |
| OpenAI Chat / Responses | `POST /v1/chat/completions`, `POST /v1/responses` |
| Anthropic Messages | `POST /v1/messages` |
| Google Gemini | `POST /v1beta/models/{model}:generateContent`, `POST /v1beta/models/{model}:streamGenerateContent` |
| Realtime / WebSocket | `GET /v1/realtime`, `GET /v1/responses` (WebSocket upgrade) |
| Multimodal & Audio | `/v1/images/generations`, `/v1/images/edits`, `/v1/audio/speech`, `/v1/audio/transcriptions` |
| Embeddings & Rerank | `POST /v1/embeddings`, `POST /v1/rerank` |

---

<a id="quick-start"></a>

## 🚀 Quick Start

> Norn API is currently under active initial development. Deployment manifests and container images will be published starting with the first release.

```bash
git clone https://github.com/mixtusmax/norn-api.git
cd norn-api
```

---

<a id="license"></a>

## 📜 License

This project is licensed under the [GNU Affero General Public License v3.0 (AGPLv3)](./LICENSE).

Additional terms under AGPLv3 Section 7 apply (see [NOTICE](./NOTICE)):
- Modified versions must preserve the attribution notice `Powered by Norn API — built by Norn API contributors.` in appropriate legal notices and in any prominent about, legal, footer, or attribution location in the user interface.
- Modified versions that present a user interface must preserve a visible link to the original repository: <https://github.com/mixtusmax/norn-api>.
- Modified versions made available over a network must provide Corresponding Source under AGPLv3 as required by Section 13.

If your organization cannot comply with AGPLv3 obligations or requires a commercial license without AGPLv3 copyleft requirements, please contact the repository maintainers via [GitHub](https://github.com/mixtusmax/norn-api).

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

**[GitHub Repository](https://github.com/mixtusmax/norn-api)** • **[Issues](https://github.com/mixtusmax/norn-api/issues)** • **[Releases](https://github.com/mixtusmax/norn-api/releases)**

<sub>Built with ❤️ by Norn API contributors</sub>

</div>
