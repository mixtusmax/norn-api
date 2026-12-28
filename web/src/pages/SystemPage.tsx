import { useEffect, useState } from 'react';
import { AlertDeliveryItem, api, SystemTelemetry, WorkspaceSettings } from '../api/client';

function formatUptime(sec: number): string {
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = sec % 60;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m ${s}s`;
  return `${s}s`;
}

export function SystemPage() {
  const [sys, setSys] = useState<SystemTelemetry | null>(null);
  const [ws, setWs] = useState<WorkspaceSettings | null>(null);
  const [alerts, setAlerts] = useState<AlertDeliveryItem[]>([]);
  const [webhookSecret, setWebhookSecret] = useState('');
  const [metricsPreview, setMetricsPreview] = useState<string | null>(null);
  const [aliasFrom, setAliasFrom] = useState('');
  const [aliasTo, setAliasTo] = useState('');
  const [saved, setSaved] = useState(false);
  const [okMsg, setOkMsg] = useState('');
  const [err, setErr] = useState('');

  const load = () => {
    api.system()
      .then((d) => {
        setSys(d);
        setWs(d.settings);
      })
      .catch((e) => setErr(e.message));
    api.alertHistory().then((r) => setAlerts(r.items)).catch(() => {});
  };

  useEffect(() => { load(); }, []);

  const persist = async (next: WorkspaceSettings, extraSecret?: string) => {
    setErr('');
    setOkMsg('');
    try {
      const updated = await api.saveSettings({
        ...next,
        ...(extraSecret ? { alert_webhook_secret: extraSecret } : {}),
      });
      setWs(updated);
      setWebhookSecret('');
      setSaved(true);
      setTimeout(() => setSaved(false), 1600);
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  const addAlias = () => {
    if (!ws || !aliasFrom.trim() || !aliasTo.trim()) return;
    const next = {
      ...ws,
      model_aliases: { ...(ws.model_aliases || {}), [aliasFrom.trim()]: aliasTo.trim() },
    };
    setWs(next);
    setAliasFrom('');
    setAliasTo('');
    persist(next);
  };

  const removeAlias = (k: string) => {
    if (!ws) return;
    const copy = { ...(ws.model_aliases || {}) };
    delete copy[k];
    const next = { ...ws, model_aliases: copy };
    setWs(next);
    persist(next);
  };

  const sendTestAlert = async () => {
    setErr('');
    setOkMsg('');
    try {
      const d = await api.testAlert();
      setOkMsg(d.success ? `Test alert delivered (HTTP ${d.status_code}).` : `Test alert failed (HTTP ${d.status_code || 'network'}).`);
      api.alertHistory().then((r) => setAlerts(r.items)).catch(() => {});
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  const toggleMetricsPreview = async () => {
    if (metricsPreview !== null) {
      setMetricsPreview(null);
      return;
    }
    setErr('');
    try {
      const txt = await api.metricsText();
      setMetricsPreview(txt);
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">System & Protocols</h1>
          <p className="page-desc">Live Go runtime telemetry, Prometheus exporter, RelayKit matrix, active prober, and signed alert webhooks.</p>
        </div>
        <div className="head-actions">
          <button className="btn" onClick={toggleMetricsPreview}>
            {metricsPreview !== null ? 'Hide /metrics' : 'Inspect /metrics'}
          </button>
          <button className="btn" onClick={load}>Refresh</button>
          {ws && (
            <button className="btn btn-primary" onClick={() => persist(ws, webhookSecret)}>
              {saved ? 'Saved ✓' : 'Save Changes'}
            </button>
          )}
        </div>
      </div>

      {err && <div className="err-banner">{err}</div>}
      {okMsg && <div className="ok-banner">{okMsg}</div>}

      <div className="kpi-grid">
        <div className="kpi-card">
          <span className="kpi-label">Runtime Engine</span>
          <span className="kpi-val">{sys?.go_version || '—'}</span>
          <span className="kpi-sub">Norn {sys?.version || '1.0.0'} · {sys?.dialect || 'sqlite'}</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">Active Goroutines</span>
          <span className="kpi-val">{sys?.goroutines ?? '—'}</span>
          <span className="kpi-sub">Zero-CGO static binary</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">Heap Allocation</span>
          <span className="kpi-val">{sys ? `${sys.alloc_mb.toFixed(1)} MB` : '—'}</span>
          <span className="kpi-sub">Live Go MemStats.Alloc</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">Process Uptime</span>
          <span className="kpi-val">{sys ? formatUptime(sys.uptime_seconds) : '—'}</span>
          <span className="kpi-sub">Prometheus /metrics ready</span>
        </div>
      </div>

      {metricsPreview !== null && (
        <div className="smoked-console">
          <div style={{ padding: '10px 18px', borderBottom: '0.5px solid rgba(255,255,255,0.10)', display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <span className="mono" style={{ fontSize: 12, fontWeight: 600 }}>GET /metrics · text/plain; version=0.0.4</span>
            <button className="btn btn-sm" onClick={() => setMetricsPreview(null)}>Close</button>
          </div>
          <pre className="smoked-body" style={{ maxHeight: 260, overflowY: 'auto' }}>{metricsPreview}</pre>
        </div>
      )}

      <div className="card">
        <div className="card-head">
          <span className="card-title">RelayKit 4×3 Protocol Translation Matrix</span>
          <span className="pill-badge b-ok"><span className="beacon b-dot-ok" />All Bridges Online</span>
        </div>
        <table className="data-table">
          <thead>
            <tr>
              <th>Inbound Wire Format</th>
              <th>OpenAI Upstream</th>
              <th>Anthropic Upstream</th>
              <th>Gemini Upstream</th>
            </tr>
          </thead>
          <tbody>
            {(sys?.protocol_matrix || []).map((row) => (
              <tr key={row.inbound}>
                <td className="mono" style={{ fontWeight: 600 }}>{row.inbound}</td>
                <td><span className="pill-badge b-neutral">{row.openai}</span></td>
                <td><span className="pill-badge b-neutral">{row.anthropic}</span></td>
                <td><span className="pill-badge b-neutral">{row.gemini}</span></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {ws && (
        <>
          <div className="two-col">
            <div className="card card-body">
              <h2 className="card-title" style={{ marginBottom: 12 }}>Request Processing Pipelines</h2>
              <div className="setting-row">
                <div>
                  <strong>Model Alias Rewrite</strong>
                  <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>Map legacy model IDs to canonical upstream targets before routing.</div>
                </div>
                <button
                  className={`ios-switch ${ws.model_alias_rewrite ? 'on' : ''}`}
                  aria-label="Toggle Model Alias Rewrite"
                  onClick={() => persist({ ...ws, model_alias_rewrite: !ws.model_alias_rewrite })}
                />
              </div>
              <div className="setting-row">
                <div>
                  <strong>Strict Tool-Schema Validation</strong>
                  <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>Reject malformed tool names or non-object schemas with HTTP 400.</div>
                </div>
                <button
                  className={`ios-switch ${ws.strict_tool_schema ? 'on' : ''}`}
                  aria-label="Toggle Strict Tool-Schema Validation"
                  onClick={() => persist({ ...ws, strict_tool_schema: !ws.strict_tool_schema })}
                />
              </div>
              <div className="setting-row">
                <div>
                  <strong>Strip Reasoning for Legacy Clients</strong>
                  <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>Omit extended thinking blocks when older SDKs call chat completions.</div>
                </div>
                <button
                  className={`ios-switch ${ws.strip_reasoning_legacy ? 'on' : ''}`}
                  aria-label="Toggle Strip Reasoning for Legacy Clients"
                  onClick={() => persist({ ...ws, strip_reasoning_legacy: !ws.strip_reasoning_legacy })}
                />
              </div>
              <div className="setting-row">
                <div>
                  <strong>Zero-Log PII Redaction</strong>
                  <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>Linear-time scrubber masks emails, Bearer tokens, and sk- keys in logs.</div>
                </div>
                <button
                  className={`ios-switch ${ws.zero_log_pii_redaction ? 'on' : ''}`}
                  aria-label="Toggle Zero-Log PII Redaction"
                  onClick={() => persist({ ...ws, zero_log_pii_redaction: !ws.zero_log_pii_redaction })}
                />
              </div>
            </div>

            <div className="card card-body">
              <h2 className="card-title" style={{ marginBottom: 12 }}>Model Alias Rewrite Map</h2>
              <div style={{ display: 'flex', gap: 8, marginBottom: 14, flexWrap: 'wrap' }}>
                <input className="input mono" style={{ flex: 1, minWidth: 120 }} placeholder="Legacy alias (e.g. gpt-4o)" value={aliasFrom} onChange={(e) => setAliasFrom(e.target.value)} />
                <input className="input mono" style={{ flex: 1, minWidth: 120 }} placeholder="Target (e.g. gpt-5.4)" value={aliasTo} onChange={(e) => setAliasTo(e.target.value)} />
                <button className="btn btn-primary" onClick={addAlias}>Add</button>
              </div>
              <table className="data-table">
                <thead>
                  <tr>
                    <th>Inbound Alias</th>
                    <th>Canonical Target</th>
                    <th></th>
                  </tr>
                </thead>
                <tbody>
                  {Object.entries(ws.model_aliases || {}).map(([k, v]) => (
                    <tr key={k}>
                      <td className="mono">{k}</td>
                      <td className="mono" style={{ fontWeight: 600 }}>{v}</td>
                      <td style={{ textAlign: 'right' }}>
                        <button className="btn btn-sm" onClick={() => removeAlias(k)}>Remove</button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>

          <div className="two-col">
            <div className="card card-body" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <h2 className="card-title">Active Prober & Signed Alert Webhooks</h2>
                <span className="pill-badge b-neutral mono">SSRF + HMAC-SHA256</span>
              </div>
              <div className="field">
                <label className="field-label">Background Channel Health Probe Interval</label>
                <select
                  className="select-input"
                  value={ws.health_probe_interval_sec}
                  onChange={(e) => setWs({ ...ws, health_probe_interval_sec: Number(e.target.value) })}
                >
                  <option value={0}>Manual only (disabled)</option>
                  <option value={30}>Every 30 seconds</option>
                  <option value={60}>Every 60 seconds</option>
                  <option value={300}>Every 5 minutes</option>
                </select>
              </div>
              <div className="field">
                <label className="field-label">Alert Webhook URL (Slack / Discord / PagerDuty / Custom)</label>
                <input
                  className="input mono"
                  value={ws.alert_webhook_url}
                  onChange={(e) => setWs({ ...ws, alert_webhook_url: e.target.value })}
                  placeholder="https://hooks.example.com/norn-alerts"
                />
              </div>
              <div className="form-grid">
                <div className="field">
                  <label className="field-label">
                    HMAC Signing Secret {ws.alert_webhook_secret_set ? '(Configured ✓)' : '(Optional)'}
                  </label>
                  <input
                    className="input mono"
                    type="password"
                    value={webhookSecret}
                    onChange={(e) => setWebhookSecret(e.target.value)}
                    placeholder={ws.alert_webhook_secret_set ? 'Leave blank to keep existing' : 'whsec_...'}
                  />
                </div>
                <div className="field">
                  <label className="field-label">Low Balance Alert Threshold (USD)</label>
                  <input
                    className="input mono"
                    type="number"
                    min={0}
                    step="1"
                    value={ws.alert_low_balance_usd}
                    onChange={(e) => setWs({ ...ws, alert_low_balance_usd: Number(e.target.value) })}
                  />
                </div>
              </div>
              <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                <button className="btn btn-primary" onClick={() => persist(ws, webhookSecret)}>Save Alert Config</button>
                <button className="btn" onClick={sendTestAlert} disabled={!ws.alert_webhook_url}>Send Test Alert</button>
              </div>
            </div>

            <div className="card">
              <div className="card-head">
                <span className="card-title">Recent Alert Deliveries</span>
                <span className="pill-badge b-neutral mono">{alerts.length} logged</span>
              </div>
              <table className="data-table">
                <thead>
                  <tr>
                    <th>Event</th>
                    <th>Status</th>
                    <th>Summary</th>
                  </tr>
                </thead>
                <tbody>
                  {alerts.map((a) => (
                    <tr key={a.id}>
                      <td className="mono" style={{ fontWeight: 600 }}>{a.event}</td>
                      <td>
                        <span className={`pill-badge ${a.success ? 'b-ok' : 'b-err'}`}>
                          {a.success ? `HTTP ${a.status_code}` : a.status_code ? `HTTP ${a.status_code}` : 'Failed'}
                        </span>
                      </td>
                      <td style={{ fontSize: 12, color: 'var(--n-label-2)' }}>{a.summary}</td>
                    </tr>
                  ))}
                  {alerts.length === 0 && (
                    <tr>
                      <td colSpan={3} style={{ textAlign: 'center', color: 'var(--n-label-3)', padding: 24 }}>
                        No alert deliveries yet. Configure an alert webhook URL and click Send Test Alert.
                      </td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>
          </div>
        </>
      )}
    </>
  );
}
