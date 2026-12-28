package catalog

import (
	"strings"

	"github.com/mixtusmax/norn-api/internal/domain"
)

// ProviderCategory groups upstream AI providers by ecosystem & deployment model.
type ProviderCategory struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// ProviderPreset describes a curated upstream provider template for one-click channel setup.
type ProviderPreset struct {
	ID                  string          `json:"id"`
	Name                string          `json:"name"`
	Alias               string          `json:"alias,omitempty"`
	Category            string          `json:"category"` // global | china | cloud | inference | coding_relay | self_hosted
	Protocol            domain.Protocol `json:"protocol"`
	DefaultBaseURL      string          `json:"default_base_url"`
	DefaultModels       []string        `json:"default_models"`
	AuthHeader          string          `json:"auth_header"`
	Description         string          `json:"description"`
	Accent              string          `json:"accent"`
	RequiresPrivateCIDR bool            `json:"requires_private_cidr,omitempty"`
}

var categories = []ProviderCategory{
	{ID: "all", Label: "All Providers"},
	{ID: "global", Label: "Global Frontier"},
	{ID: "china", Label: "China Flagship"},
	{ID: "cloud", Label: "Cloud & Enterprise"},
	{ID: "inference", Label: "Inference & Aggregators"},
	{ID: "coding_relay", Label: "Coding Plans & Relays"},
	{ID: "self_hosted", Label: "Self-Hosted & Local"},
}

var providers = []ProviderPreset{
	// ── Global Frontier (8) ──────────────────────────────────────────────────
	{
		ID: "openai", Name: "OpenAI", Alias: "Chat Completions",
		Category: "global", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.openai.com/v1",
		DefaultModels:  []string{"gpt-5", "gpt-5.2-codex", "gpt-4.1", "gpt-4.1-mini", "o3", "o4-mini", "text-embedding-3-small", "text-embedding-3-large"},
		AuthHeader:     "Authorization: Bearer sk-...",
		Description:    "Official OpenAI Chat, Vision, Tools, Reasoning & Embeddings API.",
		Accent:         "#10a37f",
	},
	{
		ID: "openai_responses", Name: "OpenAI Responses", Alias: "Codex / Agents",
		Category: "global", Protocol: domain.ProtocolOpenAIResponses,
		DefaultBaseURL: "https://api.openai.com/v1",
		DefaultModels:  []string{"gpt-5.2-codex", "gpt-5", "o3", "o4-mini", "gpt-4.1"},
		AuthHeader:     "Authorization: Bearer sk-...",
		Description:    "Native OpenAI /v1/responses protocol for agentic tool use & Codex workflows.",
		Accent:         "#0d9488",
	},
	{
		ID: "anthropic", Name: "Anthropic", Alias: "Claude",
		Category: "global", Protocol: domain.ProtocolAnthropic,
		DefaultBaseURL: "https://api.anthropic.com",
		DefaultModels:  []string{"claude-opus-4-6", "claude-sonnet-4-6", "claude-haiku-4-5"},
		AuthHeader:     "x-api-key: sk-ant-...",
		Description:    "Native Claude Messages API with Extended Thinking & ephemeral prompt caching.",
		Accent:         "#d97757",
	},
	{
		ID: "gemini", Name: "Google Gemini", Alias: "AI Studio",
		Category: "global", Protocol: domain.ProtocolGemini,
		DefaultBaseURL: "https://generativelanguage.googleapis.com",
		DefaultModels:  []string{"gemini-2.5-pro", "gemini-2.5-flash", "gemini-embedding-001"},
		AuthHeader:     "x-goog-api-key: AIza...",
		Description:    "Native Gemini v1beta streaming, multimodal vision, thinking & embeddings.",
		Accent:         "#4285f4",
	},
	{
		ID: "xai", Name: "xAI", Alias: "Grok",
		Category: "global", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.x.ai/v1",
		DefaultModels:  []string{"grok-3", "grok-3-mini", "grok-*"},
		AuthHeader:     "Authorization: Bearer xai-...",
		Description:    "xAI Grok flagship & reasoning models via OpenAI-compatible endpoint.",
		Accent:         "#71717a",
	},
	{
		ID: "mistral", Name: "Mistral AI", Alias: "La Plateforme",
		Category: "global", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.mistral.ai/v1",
		DefaultModels:  []string{"mistral-large-latest", "codestral-latest", "mistral-*"},
		AuthHeader:     "Authorization: Bearer ...",
		Description:    "European frontier general & coding models (Mistral Large, Codestral).",
		Accent:         "#f97316",
	},
	{
		ID: "cohere", Name: "Cohere", Alias: "Command / Embed",
		Category: "global", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.cohere.ai/compatibility/v1",
		DefaultModels:  []string{"command-a-03-2025", "command-r-plus"},
		AuthHeader:     "Authorization: Bearer ...",
		Description:    "Enterprise RAG & multilingual Command A models via OpenAI compatibility API.",
		Accent:         "#39594d",
	},
	{
		ID: "perplexity", Name: "Perplexity", Alias: "Sonar Search",
		Category: "global", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.perplexity.ai",
		DefaultModels:  []string{"sonar-pro", "sonar", "sonar-reasoning-pro"},
		AuthHeader:     "Authorization: Bearer pplx-...",
		Description:    "Real-time web-grounded Sonar & Sonar Pro models with citations.",
		Accent:         "#22b8cf",
	},

	// ── China Flagship (10) ──────────────────────────────────────────────────
	{
		ID: "deepseek", Name: "DeepSeek", Alias: "深度求索",
		Category: "china", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.deepseek.com/v1",
		DefaultModels:  []string{"deepseek-r1", "deepseek-chat", "deepseek-*"},
		AuthHeader:     "Authorization: Bearer sk-...",
		Description:    "DeepSeek-R1 reasoning & DeepSeek-V3 chat with prefix cache pricing.",
		Accent:         "#4d6bfe",
	},
	{
		ID: "alibaba", Name: "Alibaba DashScope", Alias: "通义千问 / 百炼",
		Category: "china", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1",
		DefaultModels:  []string{"qwen3-235b-a22b", "qwen-max", "qwen-coder-plus", "qwq-32b", "qwen-*"},
		AuthHeader:     "Authorization: Bearer sk-...",
		Description:    "Alibaba Cloud Bailian / Qwen3, QwQ & Qwen-Coder OpenAI-compatible API.",
		Accent:         "#6366f1",
	},
	{
		ID: "volcengine", Name: "Volcengine Ark", Alias: "字节火山方舟 / 豆包",
		Category: "china", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://ark.cn-beijing.volces.com/api/v3",
		DefaultModels:  []string{"doubao-1.5-pro-256k", "doubao-1.5-thinking-pro", "doubao-*", "deepseek-r1"},
		AuthHeader:     "Authorization: Bearer ...",
		Description:    "ByteDance Volcengine Ark v3 serving Doubao 1.5 Pro, Thinking & DeepSeek.",
		Accent:         "#3b82f6",
	},
	{
		ID: "zhipu", Name: "Zhipu BigModel", Alias: "智谱清言 / GLM",
		Category: "china", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://open.bigmodel.cn/api/paas/v4",
		DefaultModels:  []string{"glm-4.5", "glm-4-plus", "glm-*"},
		AuthHeader:     "Authorization: Bearer ...",
		Description:    "Zhipu AI BigModel v4 API for GLM-4.5, GLM-4-Plus & vision models.",
		Accent:         "#2563eb",
	},
	{
		ID: "moonshot", Name: "Moonshot AI", Alias: "月之暗面 / Kimi",
		Category: "china", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.moonshot.cn/v1",
		DefaultModels:  []string{"kimi-k2", "moonshot-v1-128k", "moonshot-*", "kimi-*"},
		AuthHeader:     "Authorization: Bearer sk-...",
		Description:    "Kimi K2 agentic flagship & long-context Moonshot v1 models.",
		Accent:         "#0ea5e9",
	},
	{
		ID: "minimax", Name: "MiniMax", Alias: "海螺 / MiniMax",
		Category: "china", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.minimax.chat/v1",
		DefaultModels:  []string{"MiniMax-M1", "MiniMax-Text-01", "abab6.5s-chat"},
		AuthHeader:     "Authorization: Bearer ...",
		Description:    "MiniMax-M1 1M-context reasoning & multimodal models.",
		Accent:         "#ec4899",
	},
	{
		ID: "baidu", Name: "Baidu Qianfan V2", Alias: "百度千帆 / 文心",
		Category: "china", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://qianfan.baidubce.com/v2",
		DefaultModels:  []string{"ernie-4.5-turbo-128k", "ernie-x1-turbo-32k", "ernie-*"},
		AuthHeader:     "Authorization: Bearer bce-v3/...",
		Description:    "Baidu Qianfan v2 OpenAI-compatible API for ERNIE 4.5 & ERNIE X1.",
		Accent:         "#2932e1",
	},
	{
		ID: "tencent", Name: "Tencent Hunyuan", Alias: "腾讯混元",
		Category: "china", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.hunyuan.cloud.tencent.com/v1",
		DefaultModels:  []string{"hunyuan-turbos-latest", "hunyuan-t1-latest", "hunyuan-*"},
		AuthHeader:     "Authorization: Bearer sk-...",
		Description:    "Tencent Cloud Hunyuan TurboS & T1 reasoning OpenAI-compatible API.",
		Accent:         "#00a4ff",
	},
	{
		ID: "yi", Name: "01.AI", Alias: "零一万物 / Yi",
		Category: "china", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.lingyiwanwu.com/v1",
		DefaultModels:  []string{"yi-lightning", "yi-large", "yi-*"},
		AuthHeader:     "Authorization: Bearer ...",
		Description:    "01.AI Yi-Lightning and Yi-Large high-throughput chat models.",
		Accent:         "#14b8a6",
	},
	{
		ID: "spark", Name: "iFlytek Spark", Alias: "讯飞星火",
		Category: "china", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://spark-api-open.xf-yun.com/v1",
		DefaultModels:  []string{"4.0Ultra", "generalv3.5", "x1"},
		AuthHeader:     "Authorization: Bearer APIKey:APISecret",
		Description:    "iFlytek Spark 4.0 Ultra & X1 reasoning OpenAI-compatible endpoint.",
		Accent:         "#0284c7",
	},

	// ── Cloud & Enterprise (4) ───────────────────────────────────────────────
	{
		ID: "azure", Name: "Azure OpenAI", Alias: "Microsoft Foundry",
		Category: "cloud", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://YOUR-RESOURCE.openai.azure.com/openai/v1",
		DefaultModels:  []string{"gpt-5", "gpt-4.1", "gpt-4.1-mini", "o3", "text-embedding-3-large"},
		AuthHeader:     "api-key + Authorization: Bearer",
		Description:    "Microsoft Azure OpenAI / AI Foundry v1 endpoint with automatic api-key header.",
		Accent:         "#0078d4",
	},
	{
		ID: "cloudflare", Name: "Cloudflare Workers AI", Alias: "Edge AI",
		Category: "cloud", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.cloudflare.com/client/v4/accounts/YOUR-ACCOUNT/ai/v1",
		DefaultModels:  []string{"@cf/meta/llama-4-scout-17b-16e-instruct", "@cf/meta/llama-3.3-70b-instruct-fp8-fast", "@cf/*"},
		AuthHeader:     "Authorization: Bearer ...",
		Description:    "Cloudflare global edge inference via OpenAI-compatible Workers AI endpoint.",
		Accent:         "#f38020",
	},
	{
		ID: "vertex_compat", Name: "Google Vertex AI", Alias: "GCP OpenAI Endpoint",
		Category: "cloud", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://us-central1-aiplatform.googleapis.com/v1beta1/projects/PROJECT/locations/us-central1/endpoints/openapi",
		DefaultModels:  []string{"google/gemini-2.5-pro", "google/gemini-2.5-flash"},
		AuthHeader:     "Authorization: Bearer <OAuth2 token>",
		Description:    "Enterprise GCP Vertex AI OpenAI-compatible model endpoint.",
		Accent:         "#34a853",
	},
	{
		ID: "bedrock_compat", Name: "AWS Bedrock Gateway", Alias: "Amazon Bedrock",
		Category: "cloud", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://bedrock-runtime.us-east-1.amazonaws.com/openai/v1",
		DefaultModels:  []string{"anthropic.claude-sonnet-4-6", "amazon.nova-pro-v1:0"},
		AuthHeader:     "Authorization: Bearer ...",
		Description:    "AWS Bedrock OpenAI-compatible endpoint or Bedrock Access Gateway.",
		Accent:         "#ff9900",
	},

	// ── Inference & Aggregators (8) ──────────────────────────────────────────
	{
		ID: "openrouter", Name: "OpenRouter", Alias: "Multi-Model Hub",
		Category: "inference", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://openrouter.ai/api/v1",
		DefaultModels:  []string{"*"},
		AuthHeader:     "Authorization: Bearer sk-or-...",
		Description:    "Unified multi-provider aggregator covering 300+ commercial & open models.",
		Accent:         "#8b5cf6",
	},
	{
		ID: "siliconflow", Name: "SiliconFlow", Alias: "硅基流动",
		Category: "inference", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.siliconflow.cn/v1",
		DefaultModels:  []string{"deepseek-ai/DeepSeek-R1", "deepseek-ai/DeepSeek-V3", "Qwen/Qwen3-235B-A22B", "*"},
		AuthHeader:     "Authorization: Bearer sk-...",
		Description:    "High-speed China GPU cloud hosting DeepSeek, Qwen3, GLM & Flux models.",
		Accent:         "#7c3aed",
	},
	{
		ID: "groq", Name: "Groq", Alias: "LPU Ultra-Low Latency",
		Category: "inference", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.groq.com/openai/v1",
		DefaultModels:  []string{"llama-4-maverick", "llama-3.3-70b-instruct", "deepseek-r1-distill-llama-70b"},
		AuthHeader:     "Authorization: Bearer gsk_...",
		Description:    "Groq LPU hardware delivering 500+ tokens/sec open-weight inference.",
		Accent:         "#f55036",
	},
	{
		ID: "together", Name: "Together AI", Alias: "Open Weights Cloud",
		Category: "inference", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.together.xyz/v1",
		DefaultModels:  []string{"meta-llama/Llama-4-Maverick-17B-128E-Instruct-FP8", "deepseek-ai/DeepSeek-R1", "*"},
		AuthHeader:     "Authorization: Bearer ...",
		Description:    "Scalable GPU inference cloud for Llama 4, DeepSeek, Qwen & Mixtral.",
		Accent:         "#2563eb",
	},
	{
		ID: "fireworks", Name: "Fireworks AI", Alias: "Fast Serverless",
		Category: "inference", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.fireworks.ai/inference/v1",
		DefaultModels:  []string{"accounts/fireworks/models/deepseek-r1", "accounts/fireworks/models/llama4-maverick-instruct-basic", "*"},
		AuthHeader:     "Authorization: Bearer fw_...",
		Description:    "FireAttention serverless inference for structured JSON & tool calling.",
		Accent:         "#a855f7",
	},
	{
		ID: "cerebras", Name: "Cerebras", Alias: "Wafer-Scale Inference",
		Category: "inference", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.cerebras.ai/v1",
		DefaultModels:  []string{"llama-4-scout-17b-16e-instruct", "llama-3.3-70b", "qwen-3-32b"},
		AuthHeader:     "Authorization: Bearer csk-...",
		Description:    "Wafer-scale engine pushing 2,000+ tok/s on Llama & Qwen models.",
		Accent:         "#e11d48",
	},
	{
		ID: "jina", Name: "Jina AI", Alias: "Embeddings & Search",
		Category: "inference", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.jina.ai/v1",
		DefaultModels:  []string{"jina-embeddings-v3", "jina-clip-v2"},
		AuthHeader:     "Authorization: Bearer jina_...",
		Description:    "Multilingual late-chunking vector embeddings via /v1/embeddings.",
		Accent:         "#06b6d4",
	},
	{
		ID: "github_models", Name: "GitHub Models", Alias: "Azure AI Inference",
		Category: "inference", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://models.inference.ai.azure.com",
		DefaultModels:  []string{"gpt-4.1", "gpt-4.1-mini", "DeepSeek-R1", "Llama-3.3-70B-Instruct"},
		AuthHeader:     "Authorization: Bearer github_pat_...",
		Description:    "GitHub Marketplace hosted models accessible with a GitHub PAT.",
		Accent:         "#a1a1aa",
	},

	// ── Coding Plans & Relays (6) ────────────────────────────────────────────
	{
		ID: "glm_coding", Name: "GLM Coding Plan", Alias: "智谱编程套餐 · Claude 协议",
		Category: "coding_relay", Protocol: domain.ProtocolAnthropic,
		DefaultBaseURL: "https://open.bigmodel.cn/api/anthropic",
		DefaultModels:  []string{"glm-4.5", "claude-sonnet-4-6", "*"},
		AuthHeader:     "x-api-key: ...",
		Description:    "Zhipu GLM Coding Plan China endpoint exposing Anthropic Messages protocol.",
		Accent:         "#3b82f6",
	},
	{
		ID: "glm_coding_intl", Name: "Z.ai GLM Coding Intl", Alias: "智谱国际版 · Claude 协议",
		Category: "coding_relay", Protocol: domain.ProtocolAnthropic,
		DefaultBaseURL: "https://api.z.ai/api/anthropic",
		DefaultModels:  []string{"glm-4.5", "claude-sonnet-4-6", "*"},
		AuthHeader:     "x-api-key: ...",
		Description:    "Z.ai international GLM Coding Plan Anthropic-compatible endpoint.",
		Accent:         "#60a5fa",
	},
	{
		ID: "kimi_coding", Name: "Kimi Coding Plan", Alias: "Kimi 编程套餐",
		Category: "coding_relay", Protocol: domain.ProtocolAnthropic,
		DefaultBaseURL: "https://api.kimi.com/coding",
		DefaultModels:  []string{"kimi-k2", "claude-sonnet-4-6", "*"},
		AuthHeader:     "x-api-key: ...",
		Description:    "Moonshot Kimi Coding subscription endpoint supporting Claude Code workflows.",
		Accent:         "#38bdf8",
	},
	{
		ID: "doubao_coding", Name: "Doubao Coding Plan", Alias: "火山方舟编程套餐",
		Category: "coding_relay", Protocol: domain.ProtocolAnthropic,
		DefaultBaseURL: "https://ark.cn-beijing.volces.com/api/coding",
		DefaultModels:  []string{"doubao-1.5-pro-256k", "deepseek-r1", "*"},
		AuthHeader:     "x-api-key: ...",
		Description:    "Volcengine Ark Coding Plan Anthropic-compatible upstream.",
		Accent:         "#2563eb",
	},
	{
		ID: "sub2api", Name: "Sub2API Relay", Alias: "订阅账号池中继",
		Category: "coding_relay", Protocol: domain.ProtocolAnthropic,
		DefaultBaseURL: "https://your-sub2api.example.com",
		DefaultModels:  []string{"claude-*", "gpt-*", "gemini-*", "*"},
		AuthHeader:     "x-api-key / Authorization: Bearer",
		Description:    "Chain upstream Sub2API subscription pool instances directly into Norn routing.",
		Accent:         "#10b981",
	},
	{
		ID: "newapi", Name: "New API / One API", Alias: "上游聚合网关中继",
		Category: "coding_relay", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://your-newapi.example.com/v1",
		DefaultModels:  []string{"*"},
		AuthHeader:     "Authorization: Bearer sk-...",
		Description:    "Cascade another New API, One API, or Norn API gateway as an upstream pool.",
		Accent:         "#a855f7",
	},

	// ── Self-Hosted & Local (4) ──────────────────────────────────────────────
	{
		ID: "ollama", Name: "Ollama", Alias: "Local / LAN",
		Category: "self_hosted", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL:      "http://127.0.0.1:11434/v1",
		DefaultModels:       []string{"qwen3:32b", "deepseek-r1:32b", "llama3.3:70b", "*"},
		AuthHeader:          "Authorization: Bearer ollama (any non-empty value)",
		Description:         "Local Ollama runtime. Requires NORN_ALLOW_PRIVATE_UPSTREAMS=127.0.0.1/32.",
		Accent:              "#fafafa",
		RequiresPrivateCIDR: true,
	},
	{
		ID: "vllm", Name: "vLLM", Alias: "Production GPU Cluster",
		Category: "self_hosted", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL:      "http://127.0.0.1:8000/v1",
		DefaultModels:       []string{"*"},
		AuthHeader:          "Authorization: Bearer ...",
		Description:         "PagedAttention vLLM OpenAI-compatible inference server.",
		Accent:              "#eab308",
		RequiresPrivateCIDR: true,
	},
	{
		ID: "sglang", Name: "SGLang", Alias: "RadixAttention Cluster",
		Category: "self_hosted", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL:      "http://127.0.0.1:30000/v1",
		DefaultModels:       []string{"*"},
		AuthHeader:          "Authorization: Bearer ...",
		Description:         "High-throughput SGLang serving engine with RadixAttention prefix caching.",
		Accent:              "#f43f5e",
		RequiresPrivateCIDR: true,
	},
	{
		ID: "custom", Name: "Custom OpenAI-Compatible", Alias: "自定义渠道",
		Category: "self_hosted", Protocol: domain.ProtocolOpenAIChat,
		DefaultBaseURL: "https://api.example.com/v1",
		DefaultModels:  []string{"*"},
		AuthHeader:     "Authorization: Bearer ...",
		Description:    "Any custom OpenAI Chat, Responses, Anthropic, or Gemini compatible endpoint.",
		Accent:         "#94a3b8",
	},
}

// AllProviders returns a copy of all curated upstream provider presets.
func AllProviders() []ProviderPreset {
	out := make([]ProviderPreset, len(providers))
	copy(out, providers)
	return out
}

// Categories returns all provider category tabs in display order.
func Categories() []ProviderCategory {
	out := make([]ProviderCategory, len(categories))
	copy(out, categories)
	return out
}

// ProviderByID looks up a curated preset by ID (case-insensitive).
func ProviderByID(id string) (ProviderPreset, bool) {
	key := strings.ToLower(strings.TrimSpace(id))
	for _, p := range providers {
		if p.ID == key {
			return p, true
		}
	}
	return ProviderPreset{}, false
}
