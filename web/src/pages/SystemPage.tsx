import { useEffect, useState } from 'react';
import { api, SystemTelemetry, WorkspaceSettings } from '../api/client';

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
  const [aliasFrom, setAliasFrom] = useState('');
  const [aliasTo, setAliasTo] = useState('');
  const [saved, setSaved] = useState(false);
  const [err, setErr] = useState('');

  const load = () => {
    api.system()
      .then((d) => {
        setSys(d);
        setWs(d.settings);
      })
      .catch((e) => setErr(e.message));
  };

  useEffect(() => { load(); }, []);

  const persist = async (next: WorkspaceSettings) => {
    setErr('');
    try {
      const updated = await api.saveSettings(next);
      setWs(updated);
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

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">System & Protocols</h1>
          <p className="page-desc">Live Go runtime telemetry, 4×3 RelayKit protocol bridge matrix, and request processing pipelines.</p>
        </div>
        <div className="head-actions">
          <button className="btn" onClick={load}>Refresh Telemetry</button>
          {ws && (
            <button className="btn btn-primary" onClick={() => persist(ws)}>
              {saved ? 'Saved ✓' : 'Save Pipelines'}
            </button>
          )}
        </div>
      </div>

      {err && <div className="err-banner">{err}</div>}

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
          <span className="kpi-sub">SSRF + GCRA guards active</span>
        </div>
      </div>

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
                <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>Enforce canonical JSON Schema cleanliness on tool definitions.</div>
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
                <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>Omit extended thinking blocks when older SDKs request chat completions.</div>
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
      )}
    </>
  );
}
