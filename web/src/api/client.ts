export interface UserProfile {
  id: string;
  username: string;
  email: string;
  role: string;
  tenant_group: string;
  balance_usd: number;
  spent_usd: number;
}

export interface Channel {
  id: string;
  name: string;
  provider: string;
  protocol: string;
  base_url: string;
  key_hint: string;
  groups: string[];
  models: string[];
  status: 'healthy' | 'degraded' | 'disabled';
  status_detail: string;
  priority: number;
  weight: number;
  median_ttft_ms: number;
}

export interface APIKeyItem {
  id: string;
  name: string;
  prefix: string;
  tenant_group: string;
  allowed_models: string[];
  spent_usd: number;
  cap_usd: number;
  rpm_limit: number;
  active: boolean;
  last_used_at?: string;
}

export interface ModelPricing {
  id: string;
  provider: string;
  context_window: string;
  input_per_1m_usd: number;
  output_per_1m_usd: number;
  cache_read_per_1m_usd: number;
  cache_write_per_1m_usd: number;
  capabilities: string[];
  protocols: string[];
}

export interface UsageLog {
  id: string;
  created_at: string;
  api_key_name: string;
  model: string;
  channel_name: string;
  inbound_protocol: string;
  status_code: number;
  status_label: string;
  ttft_ms: number;
  duration_ms: number;
  input_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  output_tokens: number;
  cost_usd: number;
  error_summary?: string;
}

export interface WorkspaceSettings {
  site_name: string;
  public_origin: string;
  retry_budget: number;
  sticky_window_sec: number;
  enable_failover: boolean;
  preserve_cache_breakpoints: boolean;
}

async function req<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    credentials: 'include',
    headers: { 'Content-Type': 'application/json', ...(init?.headers || {}) },
    ...init,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new Error(data?.error?.message || `HTTP ${res.status}`);
  }
  return data as T;
}

export const api = {
  setupStatus: () => req<{ initialized: boolean; site_name: string }>('/api/v1/auth/setup/status'),
  setup: (payload: { username: string; email: string; password: string; site_name: string; public_origin: string }) =>
    req<{ user: UserProfile }>('/api/v1/auth/setup', { method: 'POST', body: JSON.stringify(payload) }),
  login: (login: string, password: string) =>
    req<{ user: UserProfile }>('/api/v1/auth/login', { method: 'POST', body: JSON.stringify({ login, password }) }),
  logout: () => req<{ logged_out: boolean }>('/api/v1/auth/logout', { method: 'POST' }),
  me: () => req<{ user: UserProfile }>('/api/v1/auth/me'),

  overview: () => req<{
    spend_24h_usd: number;
    requests_24h: number;
    success_rate: number;
    median_ttft_ms: number;
    balance_usd: number;
    channel_count: number;
    healthy_count: number;
    key_count: number;
    model_count: number;
    public_origin: string;
    channels: Channel[];
  }>('/api/v1/overview'),

  models: () => req<{ items: ModelPricing[] }>('/api/v1/models'),

  channels: () => req<{ items: Channel[] }>('/api/v1/channels'),
  createChannel: (payload: {
    name: string;
    provider: string;
    protocol: string;
    base_url: string;
    api_key: string;
    groups: string[];
    models: string[];
    priority: number;
    weight: number;
  }) => req<Channel>('/api/v1/channels', { method: 'POST', body: JSON.stringify(payload) }),
  updateChannel: (id: string, payload: Partial<Channel> & { api_key?: string }) =>
    req<Channel>(`/api/v1/channels/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteChannel: (id: string) => req<{ deleted: boolean }>(`/api/v1/channels/${id}`, { method: 'DELETE' }),
  probeChannel: (id: string) => req<Channel>(`/api/v1/channels/${id}/probe`, { method: 'POST' }),

  keys: () => req<{ items: APIKeyItem[] }>('/api/v1/keys'),
  createKey: (payload: { name: string; tenant_group: string; allowed_models: string[]; cap_usd: number; rpm_limit: number }) =>
    req<{ key: APIKeyItem; raw_secret: string }>('/api/v1/keys', { method: 'POST', body: JSON.stringify(payload) }),
  revokeKey: (id: string) => req<{ revoked: boolean }>(`/api/v1/keys/${id}`, { method: 'DELETE' }),

  logs: (model = '') => req<{ items: UsageLog[] }>(`/api/v1/logs?limit=50&model=${encodeURIComponent(model)}`),

  invokePlayground: (payload: { model: string; prompt: string; system_prompt: string; temperature: number; max_tokens: number }) =>
    req<{
      id?: string;
      choices?: Array<{ message?: { content?: string } }>;
      usage?: { prompt_tokens?: number; completion_tokens?: number; prompt_tokens_details?: { cached_tokens?: number } };
    }>('/api/v1/playground/invoke', { method: 'POST', body: JSON.stringify({ ...payload, stream: false }) }),

  settings: () => req<WorkspaceSettings>('/api/v1/settings'),
  saveSettings: (s: WorkspaceSettings) => req<WorkspaceSettings>('/api/v1/settings', { method: 'PUT', body: JSON.stringify(s) }),
};
