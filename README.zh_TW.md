<div align="center">

# Norn API

**面向模型、應用與智慧體的 AI 閘道**

<p align="center">
  <a href="./README.zh_CN.md">简体中文</a> |
  <strong>繁體中文</strong> |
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
  --><a href="https://github.com/mixtusmax/norn-api/stargazers">
    <img src="https://img.shields.io/github/stars/mixtusmax/norn-api?color=blue" alt="stars">
  </a>
</p>

<p align="center">
  <a href="#capabilities">核心能力</a> •
  <a href="#protocols">協定與端點</a> •
  <a href="#quick-start">快速開始</a> •
  <a href="#license">授權條款</a> •
  <a href="#star-history">Star History</a>
</p>

</div>

---

## 📝 專案簡介

**Norn API** 是一款從零獨立實作、可私有化部署的 AI API 閘道與資產管理平台，面向模型、應用程式與程式開發 Agent 場景。統一接入上游模型服務，對外提供一致的標準 API，集中管理路由排程、權限控制、額度計費與用量觀測。

> [!IMPORTANT]
> - 本專案僅供合法授權的 AI API 閘道、組織內部驗證、多模型管理、用量統計、成本核算與私有化部署使用。
> - 使用者必須合法取得上游 API Key、帳號與介面權限，並遵守上游服務條款及適用法律法規。

---

<a id="capabilities"></a>

## ✨ 核心能力

| 模組 | 規劃與核心能力 |
| --- | --- |
| 統一模型接入 | 支援 OpenAI Chat Completions、Responses、Anthropic Messages 與 Gemini 介面，支援串流、工具呼叫、推理與多模態輸入 |
| 智慧路由排程 | 支援模型映射、管道優先權與權重、自動重試與容錯移轉、工作階段親和與多金鑰負載平衡 |
| 用量與計費 | 支援額度餘額、訂閱方案、Token 與 Prompt Cache 精細計量、彈性定價與完整用量日誌 |
| 權限與安全 | 支援多使用者與群組隔離、API Key 權限限制、模型/IP 白名單、RBAC 與稽核日誌 |
| Web 控制台 | 提供管道、模型、金鑰、即時指標與線上 Playground 的現代化管理介面 |

---

<a id="protocols"></a>

## 🔌 協定與端點

| 協定 | 常用端點 |
| --- | --- |
| OpenAI Chat / Responses | `POST /v1/chat/completions`, `POST /v1/responses` |
| Anthropic Messages | `POST /v1/messages` |
| Google Gemini Native | `POST /v1beta/models/{model}:generateContent`, `POST /v1beta/models/{model}:streamGenerateContent` |
| Embeddings | `POST /v1/embeddings` |
| 健康檢查與監控 | `GET /healthz`, `GET /metrics` (Prometheus 0.0.4) |

---

<a id="quick-start"></a>

## 🚀 快速開始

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

完整環境變數、PostgreSQL 17 編排與預編譯二進位檔請參考 [English README](./README.md) 與 [GitHub Releases](https://github.com/mixtusmax/norn-api/releases)。

---

<a id="license"></a>

## 📜 授權條款

本專案採用 [GNU Affero General Public License v3.0 (AGPLv3)](./LICENSE) 授權，並適用 [NOTICE](./NOTICE) 中依 AGPLv3 第 7 條制定之附加條款：

- 修改版本須於適當法律聲明及使用者介面顯著位置保留署名：`Powered by Norn API — built by Norn API contributors.`，並保留指向 <https://github.com/mixtusmax/norn-api> 的可見連結。
- 透過網路提供修改版本服務時，須依 AGPLv3 第 13 條公開對應原始碼。

如需商業授權以豁免 AGPLv3 義務，請透過 [GitHub](https://github.com/mixtusmax/norn-api) 與專案維護者聯繫。

---

<a id="star-history"></a>

## 🌟 Star History

<div align="center">

[![Star History Chart](https://api.star-history.com/svg?repos=mixtusmax/norn-api&type=Date)](https://star-history.com/#mixtusmax/norn-api&Date)

</div>

---

<div align="center">

### 💖 感謝支持 Norn API

如果這個專案對你有幫助，歡迎給我們一個 ⭐️ Star！

**[GitHub 倉庫](https://github.com/mixtusmax/norn-api)** • **[問題回報](https://github.com/mixtusmax/norn-api/issues)** • **[版本發布](https://github.com/mixtusmax/norn-api/releases)**

<sub>Built with ❤️ by Norn API contributors</sub>

</div>
