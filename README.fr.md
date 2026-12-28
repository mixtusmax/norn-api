<div align="center">

# Norn API

**Une passerelle IA pour les modèles, les applications et les agents**

<p align="center">
  <a href="./README.zh_CN.md">简体中文</a> |
  <a href="./README.zh_TW.md">繁體中文</a> |
  <a href="./README.md">English</a> |
  <strong>Français</strong> |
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
  <a href="#capabilities">Fonctionnalités</a> •
  <a href="#protocols">Protocoles</a> •
  <a href="#quick-start">Démarrage rapide</a> •
  <a href="#license">Licence</a> •
  <a href="#star-history">Star History</a>
</p>

</div>

---

## 📝 Présentation du projet

**Norn API** est une passerelle IA auto-hébergée conçue de zéro pour les modèles, les applications et les agents. Connectez vos fournisseurs de modèles en amont, exposez des API unifiées à vos clients et centralisez le routage, le contrôle d'accès, les quotas, la facturation et l'observabilité.

> [!IMPORTANT]
> - Ce projet est destiné exclusivement aux usages légaux et autorisés de passerelle API IA, de gouvernance d'accès, de routage multi-modèles et de déploiement privé.
> - Les opérateurs doivent disposer légitimement des clés API et autorisations en amont et respecter les conditions d'utilisation des fournisseurs ainsi que la législation applicable.

---

<a id="capabilities"></a>

## ✨ Fonctionnalités

| Domaine | Capacités principales et prévues |
| --- | --- |
| Accès unifié aux modèles | OpenAI Chat Completions, Responses, Anthropic Messages et Gemini avec streaming, outils, raisonnement et multimodal |
| Routage intelligent | Mapping de modèles, priorités et poids de canaux, basculement automatique, affinité de session et répartition multi-clés |
| Consommation & facturation | Quotas, abonnements, comptabilité des tokens et du cache de prompt, tarification flexible et journaux détaillés |
| Accès & sécurité | Isolation multi-utilisateurs et groupes, clés API restreintes, listes blanches modèles/IP, RBAC et journaux d'audit |
| Console Web | Interface moderne de gestion des canaux, modèles, clés, métriques temps réel et playground |

---

<a id="protocols"></a>

## 🔌 Protocoles & points de terminaison

| Protocole | Points de terminaison |
| --- | --- |
| OpenAI Chat / Responses | `POST /v1/chat/completions`, `POST /v1/responses` |
| Anthropic Messages | `POST /v1/messages` |
| Google Gemini Native | `POST /v1beta/models/{model}:generateContent`, `POST /v1beta/models/{model}:streamGenerateContent` |
| Embeddings | `POST /v1/embeddings` |
| Santé & Métriques | `GET /healthz`, `GET /metrics` (Prometheus 0.0.4) |

---

<a id="quick-start"></a>

## 🚀 Démarrage rapide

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

Consultez le [README anglais](./README.md) et les [GitHub Releases](https://github.com/mixtusmax/norn-api/releases) pour Docker Compose (SQLite / PostgreSQL 17), les binaires statiques et la référence complète des variables d'environnement.

---

<a id="license"></a>

## 📜 Licence

Ce projet est distribué sous licence [GNU Affero General Public License v3.0 (AGPLv3)](./LICENSE), complétée par des clauses additionnelles conformément à la section 7 (voir [NOTICE](./NOTICE)) :

- Les versions modifiées doivent conserver la mention d'attribution `Powered by Norn API — built by Norn API contributors.` ainsi qu'un lien visible vers <https://github.com/mixtusmax/norn-api> dans les emplacements appropriés de l'interface.
- Toute version modifiée exploitée en réseau doit fournir son code source correspondant sous AGPLv3 (section 13).

Pour une licence commerciale sans obligations AGPLv3, veuillez contacter les mainteneurs via [GitHub](https://github.com/mixtusmax/norn-api).

---

<a id="star-history"></a>

## 🌟 Star History

<div align="center">

[![Star History Chart](https://api.star-history.com/svg?repos=mixtusmax/norn-api&type=Date)](https://star-history.com/#mixtusmax/norn-api&Date)

</div>

---

<div align="center">

### 💖 Merci de soutenir Norn API

Si ce projet vous est utile, n'hésitez pas à lui laisser une ⭐️ Star !

**[Dépôt GitHub](https://github.com/mixtusmax/norn-api)** • **[Issues](https://github.com/mixtusmax/norn-api/issues)** • **[Releases](https://github.com/mixtusmax/norn-api/releases)**

<sub>Built with ❤️ by Norn API contributors</sub>

</div>
