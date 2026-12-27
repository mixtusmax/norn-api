<div align="center">

# Norn API

**面向模型、应用与智能体的 AI 网关**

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
  --><a href="https://github.com/mixtusmax/norn-api/stargazers">
    <img src="https://img.shields.io/github/stars/mixtusmax/norn-api?color=blue" alt="stars">
  </a>
</p>

<p align="center">
  <a href="#capabilities">核心能力</a> •
  <a href="#protocols">协议与接口</a> •
  <a href="#quick-start">快速开始</a> •
  <a href="#license">开源协议</a> •
  <a href="#star-history">Star History</a>
</p>

</div>

---

## 📝 项目简介

**Norn API** 是一款从零独立设计、可私有化部署的 AI API 网关与资产管理平台，面向大模型应用、编程 Agent 与团队协作场景。通过统一接入上游模型服务，对外提供一致的标准接口，集中管理路由调度、权限控制、额度计费与用量观测。

支持接入 OpenAI、Anthropic、Google Gemini、Azure OpenAI、AWS Bedrock、Vertex AI、DeepSeek、Qwen 及各类 OpenAI 兼容上游服务，无需逐个修改下游客户端配置即可灵活切换渠道。

> [!IMPORTANT]
> - 本项目仅面向合法授权的 AI API 网关、组织内部鉴权、多模型管理、用量统计、成本核算与私有化部署场景。
> - 使用者必须合法取得上游 API Key、账号与接口权限，并严格遵守上游服务条款及适用法律法规。

> [!WARNING]
> 面向公众提供生成式人工智能服务或 API 分发服务时，使用者须自行完成所在司法辖区要求的备案、许可、内容安全、实名、日志留存、税务与上游授权等合规义务。

---

<a id="capabilities"></a>

## ✨ 核心能力

| 模块 | 规划与核心能力 |
| --- | --- |
| 统一模型接入 | 支持 OpenAI Chat Completions、Responses、Anthropic Messages 与 Gemini 接口，完整支持流式输出、工具调用、推理与多模态输入 |
| 智能路由调度 | 支持模型映射、渠道优先级与权重、自动重试与故障转移、会话亲和以及单渠道多 Key 负载均衡 |
| 用量与计费 | 支持额度余额、订阅套餐、Token 与 Prompt Cache 精细核算、灵活模型定价与全链路用量日志 |
| 权限与安全 | 支持多用户与分组隔离、API Key 细粒度限制、模型/IP 白名单、RBAC 权限控制与审计日志 |
| Web 控制台 | 提供渠道、模型、密钥、实时指标统计与在线 Playground 的现代化管理与用户控制台 |

---

<a id="protocols"></a>

## 🔌 协议与接口

| 协议类型 | 常用端点 |
| --- | --- |
| OpenAI Chat / Responses | `POST /v1/chat/completions`, `POST /v1/responses` |
| Anthropic Messages | `POST /v1/messages` |
| Google Gemini | `POST /v1beta/models/{model}:generateContent`, `POST /v1beta/models/{model}:streamGenerateContent` |
| Realtime / WebSocket | `GET /v1/realtime`, `GET /v1/responses` (WebSocket 升级) |
| 多模态与语音 | `/v1/images/generations`, `/v1/images/edits`, `/v1/audio/speech`, `/v1/audio/transcriptions` |
| 向量与重排 | `POST /v1/embeddings`, `POST /v1/rerank` |

---

<a id="quick-start"></a>

## 🚀 快速开始

> Norn API 当前处于早期架构与核心研发阶段，完整部署编排与容器镜像将随首个发布版本同步提供。

```bash
git clone https://github.com/mixtusmax/norn-api.git
cd norn-api
```

---

<a id="license"></a>

## 📜 许可证

本项目采用 [GNU Affero 通用公共许可证 v3.0 (AGPLv3)](./LICENSE) 授权。

根据 AGPLv3 第 7 条，本项目适用[附加条款](./NOTICE)：
- 任何修改版本必须在适当法律声明及用户界面显著的关于、法律、页脚或署名位置保留署名声明：`Powered by Norn API — built by Norn API contributors.`。
- 带有用户界面的修改版本必须保留指向原项目仓库的可见链接：<https://github.com/mixtusmax/norn-api>。
- 通过网络对外提供修改版本服务时，须依照 AGPLv3 第 13 条向用户公开对应源代码。

如果您的组织政策不允许使用 AGPLv3 协议软件，或希望在不承担 AGPLv3 开源义务的前提下进行商业使用与二次开发，请通过 [GitHub](https://github.com/mixtusmax/norn-api) 联系项目维护者获取商业授权。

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

**[GitHub 仓库](https://github.com/mixtusmax/norn-api)** • **[问题反馈](https://github.com/mixtusmax/norn-api/issues)** • **[最新发布](https://github.com/mixtusmax/norn-api/releases)**

<sub>Built with ❤️ by Norn API contributors</sub>

</div>
