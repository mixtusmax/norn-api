<div align="center">

# Norn API

**モデル・アプリケーション・エージェントのための AI ゲートウェイ**

<p align="center">
  <a href="./README.zh_CN.md">简体中文</a> |
  <a href="./README.zh_TW.md">繁體中文</a> |
  <a href="./README.md">English</a> |
  <a href="./README.fr.md">Français</a> |
  <strong>日本語</strong>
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
  <a href="#capabilities">主な機能</a> •
  <a href="#protocols">プロトコル</a> •
  <a href="#quick-start">クイックスタート</a> •
  <a href="#license">ライセンス</a> •
  <a href="#star-history">Star History</a>
</p>

</div>

---

## 📝 プロジェクト概要

**Norn API** は、モデル・アプリケーション・AI エージェント向けにゼロから独自設計されたセルフホスト型 AI API ゲートウェイおよびアセット管理プラットフォームです。複数の上流モデルプロバイダーを統合し、一貫した標準 API を提供しながら、ルーティング・アクセス制御・クォータ・課金・利用分析を一元管理します。

> [!IMPORTANT]
> - 本プロジェクトは、合法かつ正当な権限に基づく AI API ゲートウェイ、組織内認証、マルチモデル管理、コスト計算およびプライベート運用のみを目的としています。
> - 利用者は上流プロバイダーの API キーや利用権限を適法に取得し、利用規約および関連法令を遵守する必要があります。

---

<a id="capabilities"></a>

## ✨ 主な機能

| 領域 | コア機能・計画機能 |
| --- | --- |
| 統合モデルアクセス | OpenAI Chat Completions、Responses、Anthropic Messages、Gemini API に対応（ストリーミング・ツール呼び出し・推論・マルチモーダル） |
| インテリジェントルーティング | モデルマッピング、チャネル優先度・重み付け、自動リトライ・フェイルオーバー、セッションアフィニティ、複数キー負荷分散 |
| 利用量と課金 | クォータ、サブスクリプション、トークンおよび Prompt Cache 計測、柔軟なモデル料金設定、詳細ログ |
| アクセス制御・セキュリティ | マルチユーザー・グループ分離、API キー権限制限、モデル/IP 許可リスト、RBAC、監査ログ |
| Web コンソール | チャネル・モデル・キー管理、リアルタイム分析、Playground を備えたモダンな管理画面 |

---

<a id="protocols"></a>

## 🔌 プロトコル・エンドポイント

| プロトコル | 主なエンドポイント |
| --- | --- |
| OpenAI Chat / Responses | `POST /v1/chat/completions`, `POST /v1/responses` |
| Anthropic Messages | `POST /v1/messages` |
| Google Gemini Native | `POST /v1beta/models/{model}:generateContent`, `POST /v1beta/models/{model}:streamGenerateContent` |
| Embeddings | `POST /v1/embeddings` |
| ヘルスチェック・メトリクス | `GET /healthz`, `GET /metrics` (Prometheus 0.0.4) |

---

<a id="quick-start"></a>

## 🚀 クイックスタート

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

Docker Compose（SQLite / PostgreSQL 17）、プリビルドバイナリ、環境変数一覧の詳細は [English README](./README.md) および [GitHub Releases](https://github.com/mixtusmax/norn-api/releases) をご覧ください。

---

<a id="license"></a>

## 📜 ライセンス

本プロジェクトは [GNU Affero General Public License v3.0 (AGPLv3)](./LICENSE) の下で公開されています。また、AGPLv3 第 7 条に基づく追加条項（[NOTICE](./NOTICE) 参照）が適用されます：

- 改変版では、適切な法的通知および UI の目立つ箇所（About / Legal / Footer 等）に `Powered by Norn API — built by Norn API contributors.` の表記および <https://github.com/mixtusmax/norn-api> への可視リンクを保持する必要があります。
- ネットワーク経由で改変版を提供する場合、AGPLv3 第 13 条に基づき対応するソースコードを公開する義務があります。

AGPLv3 の義務を伴わない商用ライセンスが必要な場合は、[GitHub](https://github.com/mixtusmax/norn-api) よりメンテナーまでお問い合わせください。

---

<a id="star-history"></a>

## 🌟 Star History

<div align="center">

[![Star History Chart](https://api.star-history.com/svg?repos=mixtusmax/norn-api&type=Date)](https://star-history.com/#mixtusmax/norn-api&Date)

</div>

---

<div align="center">

### 💖 Norn API を応援いただきありがとうございます

このプロジェクトが役立ったら、ぜひ ⭐️ Star をお願いします！

**[GitHub リポジトリ](https://github.com/mixtusmax/norn-api)** • **[Issues](https://github.com/mixtusmax/norn-api/issues)** • **[Releases](https://github.com/mixtusmax/norn-api/releases)**

<sub>Built with ❤️ by Norn API contributors</sub>

</div>
