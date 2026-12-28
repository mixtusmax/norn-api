export interface UserProfile {
  id: string;
  username: string;
  email: string;
  role: string;
  tenant_group: string;
  balance_usd: number;
  spent_usd: number;
  quota_usd: number;
  active: boolean;
  totp_enabled: boolean;
  last_seen_at?: string;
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

export interface PlazaModelItem extends ModelPricing {
  routed: boolean;
  available_channels: number;
  groups: string[];
}

export interface PlazaVendorSummary {
  name: string;
  model_count: number;
  routed_count: number;
}

export interface PlazaGroupMultiplier {
  id: string;
  label: string;
  multiplier: number;
}

export interface ProviderCategory {
  id: string;
  label: string;
}

export interface ProviderPreset {
  id: string;
  name: string;
  alias?: string;
  category: string;
  protocol: string;
  default_base_url: string;
  default_models: string[];
  auth_header: string;
  description: string;
  accent: string;
  requires_private_cidr?: boolean;
}

export interface PlazaResponse {
  models: PlazaModelItem[];
  vendors: PlazaVendorSummary[];
  routed_total: number;
  groups: PlazaGroupMultiplier[];
  providers: ProviderPreset[];
  categories: ProviderCategory[];
  public_origin: string;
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
  model_alias_rewrite: boolean;
  strict_tool_schema: boolean;
  strip_reasoning_legacy: boolean;
  zero_log_pii_redaction: boolean;
  model_aliases: Record<string, string>;
  health_probe_interval_sec: number;
  alert_webhook_url: string;
  alert_webhook_secret_set: boolean;
  alert_low_balance_usd: number;
  allow_self_registration: boolean;
  require_invite_code: boolean;
  signup_bonus_usd: number;
  referral_bonus_usd: number;
}

export interface SetupStatus {
  initialized: boolean;
  site_name: string;
  allow_self_registration: boolean;
  require_invite_code: boolean;
  oauth_providers: Array<{ id: string; label: string }>;
  stripe_enabled: boolean;
}

export interface InviteCodeItem {
  code: string;
  created_by_name: string;
  max_uses: number;
  used_count: number;
  active: boolean;
  created_at: string;
}

export interface PaymentOrderItem {
  id: string;
  external_id: string;
  provider: string;
  amount_usd: number;
  currency: string;
  status: 'pending' | 'paid' | 'failed';
  checkout_url?: string;
  created_at: string;
  paid_at?: string;
}

export interface AlertDeliveryItem {
  id: string;
  created_at: string;
  event: string;
  target_url: string;
  status_code: number;
  success: boolean;
  summary: string;
}

export interface WalletTransaction {
  id: string;
  created_at: string;
  tx_type: string;
  reference: string;
  delta_usd: number;
  balance_usd: number;
}

export interface WalletOverview {
  balance_usd: number;
  spent_usd: number;
  quota_usd: number;
  tenant_group: string;
  transactions: WalletTransaction[];
}

export interface VoucherItem {
  code: string;
  value_usd: number;
  status: 'unused' | 'redeemed' | 'voided';
  created_by: string;
  created_at: string;
  redeemed_by?: string;
  redeemed_at?: string;
}

export interface AuthSessionItem {
  id: string;
  user_agent: string;
  ip_addr: string;
  current: boolean;
  expires_at: string;
  created_at: string;
}

export interface AuditLogItem {
  id: string;
  created_at: string;
  actor_name: string;
  category: string;
  action: string;
  detail: string;
  ip_addr: string;
}

export interface SecurityOverview {
  totp_enabled: boolean;
  sessions: AuthSessionItem[];
  audit_logs: AuditLogItem[];
}

export interface DailySpendPoint {
  day: string;
  claude: number;
  gpt: number;
  gemini: number;
  deepseek: number;
  other: number;
  total_usd: number;
}

export interface ModelAttribution {
  model: string;
  requests: number;
  input_tokens: number;
  cache_read_tokens: number;
  output_tokens: number;
  cost_usd: number;
}

export interface AnalyticsReport {
  range: '24H' | '7D' | '30D';
  total_requests: number;
  total_tokens: number;
  cache_hit_ratio: number;
  total_spend_usd: number;
  peak_rpm: number;
  error_rate_pct: number;
  daily_series: DailySpendPoint[];
  model_breakdown: ModelAttribution[];
}

export interface SystemTelemetry {
  version: string;
  go_version: string;
  goroutines: number;
  alloc_mb: number;
  uptime_seconds: number;
  dialect: string;
  protocol_matrix: Array<{
    inbound: string;
    openai: string;
    anthropic: string;
    gemini: string;
  }>;
  settings: WorkspaceSettings;
}

export class ApiError extends Error {
  status: number;
  totpRequired: boolean;
  constructor(message: string, status: number, totpRequired = false) {
    super(message);
    this.status = status;
    this.totpRequired = totpRequired;
  }
}

async function req<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    credentials: 'include',
    headers: { 'Content-Type': 'application/json', ...(init?.headers || {}) },
    ...init,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new ApiError(
      data?.error?.message || `HTTP ${res.status}`,
      res.status,
      Boolean(data?.error?.totp_required),
    );
  }
  return data as T;
}

export const api = {
  setupStatus: () => req<SetupStatus>('/api/v1/auth/setup/status'),
  setup: (payload: { username: string; email: string; password: string; site_name: string; public_origin: string }) =>
    req<{ user: UserProfile }>('/api/v1/auth/setup', { method: 'POST', body: JSON.stringify(payload) }),
  register: (payload: { username: string; email: string; password: string; invite_code?: string }) =>
    req<{ user: UserProfile }>('/api/v1/auth/register', { method: 'POST', body: JSON.stringify(payload) }),
  login: (login: string, password: string, totpCode?: string) =>
    req<{ user: UserProfile }>('/api/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify({ login, password, ...(totpCode ? { totp_code: totpCode } : {}) }),
    }),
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

  analytics: (range: '24H' | '7D' | '30D' = '7D') =>
    req<AnalyticsReport>(`/api/v1/analytics?range=${range}`),

  plaza: () => req<PlazaResponse>('/api/v1/plaza'),
  providers: () => req<{ items: ProviderPreset[]; categories: ProviderCategory[] }>('/api/v1/providers'),

  models: () => req<{ items: ModelPricing[] }>('/api/v1/models'),
  createModel: (payload: Omit<ModelPricing, 'id'> & { id: string }) =>
    req<ModelPricing>('/api/v1/models', { method: 'POST', body: JSON.stringify(payload) }),
  updateModel: (id: string, payload: Omit<ModelPricing, 'id'>) =>
    req<ModelPricing>(`/api/v1/models/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteModel: (id: string) =>
    req<{ deleted: boolean }>(`/api/v1/models/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  channels: () => req<{ items: Channel[] }>('/api/v1/channels'),
  probeAllChannels: () => req<{ probed: number; items: Channel[] }>('/api/v1/channels/probe-all', { method: 'POST' }),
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

  invokePlayground: (payload: {
    model: string;
    prompt: string;
    system_prompt: string;
    image_url?: string;
    tools?: Array<{ name: string; description?: string; parameters?: Record<string, unknown> }>;
    temperature: number;
    max_tokens: number;
  }) =>
    req<{
      id?: string;
      choices?: Array<{
        finish_reason?: string;
        message?: {
          content?: string;
          reasoning_content?: string;
          tool_calls?: Array<{ id: string; type: string; function: { name: string; arguments: string } }>;
        };
      }>;
      usage?: { prompt_tokens?: number; completion_tokens?: number; prompt_tokens_details?: { cached_tokens?: number } };
    }>('/api/v1/playground/invoke', { method: 'POST', body: JSON.stringify({ ...payload, stream: false }) }),

  settings: () => req<WorkspaceSettings>('/api/v1/settings'),
  saveSettings: (s: WorkspaceSettings & { alert_webhook_secret?: string; clear_alert_secret?: boolean }) =>
    req<WorkspaceSettings>('/api/v1/settings', { method: 'PUT', body: JSON.stringify(s) }),
  testAlert: () => req<AlertDeliveryItem>('/api/v1/alerts/test', { method: 'POST' }),
  alertHistory: () => req<{ items: AlertDeliveryItem[] }>('/api/v1/alerts/history'),
  metricsText: async (): Promise<string> => {
    const res = await fetch('/metrics', { credentials: 'include' });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    return res.text();
  },

  // Feature 002: Users, Wallet, Vouchers, Security/TOTP & System
  users: () => req<{ items: UserProfile[] }>('/api/v1/users'),
  createUser: (payload: {
    username: string;
    email: string;
    password: string;
    role: string;
    tenant_group: string;
    quota_usd: number;
    initial_balance_usd: number;
  }) => req<UserProfile>('/api/v1/users', { method: 'POST', body: JSON.stringify(payload) }),
  updateUser: (id: string, payload: { role: string; tenant_group: string; quota_usd: number; active: boolean }) =>
    req<UserProfile>(`/api/v1/users/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  grantUserCredit: (id: string, amount_usd: number, reference: string) =>
    req<{ user: UserProfile; transaction: WalletTransaction }>(`/api/v1/users/${id}/credit`, {
      method: 'POST',
      body: JSON.stringify({ amount_usd, reference }),
    }),

  wallet: () => req<WalletOverview>('/api/v1/wallet'),
  redeemVoucher: (code: string) =>
    req<{ balance_usd: number; user: UserProfile; transaction: WalletTransaction }>('/api/v1/wallet/redeem', {
      method: 'POST',
      body: JSON.stringify({ code }),
    }),

  invites: () => req<{ items: InviteCodeItem[] }>('/api/v1/invites'),
  createInvite: (max_uses: number) =>
    req<InviteCodeItem>('/api/v1/invites', { method: 'POST', body: JSON.stringify({ max_uses }) }),
  revokeInvite: (code: string) =>
    req<{ revoked: boolean }>(`/api/v1/invites/${encodeURIComponent(code)}`, { method: 'DELETE' }),

  billingOrders: () =>
    req<{ orders: PaymentOrderItem[]; stripe_enabled: boolean; custom_webhook_enabled: boolean }>('/api/v1/billing/orders'),
  createCheckout: (amount_usd: number) =>
    req<{ order: PaymentOrderItem; checkout_url?: string }>('/api/v1/billing/checkout', {
      method: 'POST',
      body: JSON.stringify({ amount_usd }),
    }),

  vouchers: (status = 'all') => req<{ items: VoucherItem[] }>(`/api/v1/vouchers?status=${encodeURIComponent(status)}`),
  createVouchers: (payload: { prefix: string; value_usd: number; quantity: number }) =>
    req<{ items: VoucherItem[] }>('/api/v1/vouchers', { method: 'POST', body: JSON.stringify(payload) }),
  voidVoucher: (code: string) => req<{ voided: boolean }>(`/api/v1/vouchers/${encodeURIComponent(code)}`, { method: 'DELETE' }),

  security: () => req<SecurityOverview>('/api/v1/security'),
  totpEnroll: () => req<{ secret: string; otpauth_uri: string }>('/api/v1/security/totp/enroll', { method: 'POST' }),
  totpVerify: (code: string) => req<{ totp_enabled: boolean }>('/api/v1/security/totp/verify', { method: 'POST', body: JSON.stringify({ code }) }),
  totpDisable: (payload: { password?: string; code?: string }) =>
    req<{ totp_enabled: boolean }>('/api/v1/security/totp/disable', { method: 'POST', body: JSON.stringify(payload) }),
  revokeSession: (id: string) => req<{ revoked: boolean }>(`/api/v1/security/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  system: () => req<SystemTelemetry>('/api/v1/system'),
};
