import { useEffect, useState } from 'react';
import { AlertDeliveryItem, api, SystemTelemetry, WorkspaceSettings } from '../api/client';
import { useToast } from '../components/Toast';
import { useI18n } from '../i18n';

function formatUptime(sec: number): string {
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = sec % 60;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m ${s}s`;
  return `${s}s`;
}

export function SystemPage() {
  const { t, trErr } = useI18n();
  const toast = useToast();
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
      .catch((e) => setErr(trErr(e.message)));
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
      toast.success(t('system.toastSaved'));
      setTimeout(() => setSaved(false), 1600);
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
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
      const msg = d.success
        ? t('system.toastAlertOk', { code: d.status_code })
        : t('system.toastAlertFail', { code: d.status_code || 'network' });
      setOkMsg(msg);
      if (d.success) toast.success(msg);
      else toast.error(msg);
      api.alertHistory().then((r) => setAlerts(r.items)).catch(() => {});
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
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
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
    }
  };

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">{t('nav.system')}</h1>
          <p className="page-desc">{t('system.desc')}</p>
        </div>
        <div className="head-actions">
          <button className="btn" onClick={toggleMetricsPreview}>
            {metricsPreview !== null ? t('system.hideMetrics') : t('system.inspectMetrics')}
          </button>
          <button className="btn" onClick={load}>{t('common.refresh')}</button>
          {ws && (
            <button className="btn btn-primary" onClick={() => persist(ws, webhookSecret)}>
              {saved ? t('common.saved') : t('common.saveChanges')}
            </button>
          )}
        </div>
      </div>

      {err && <div className="err-banner">{err}</div>}
      {okMsg && <div className="ok-banner">{okMsg}</div>}

      <div className="kpi-grid">
        <div className="kpi-card">
          <span className="kpi-label">{t('system.runtimeEngine')}</span>
          <span className="kpi-val">{sys?.go_version || '—'}</span>
          <span className="kpi-sub">Norn {sys?.version || '1.0.0'} · {sys?.dialect || 'sqlite'}</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">{t('system.goroutines')}</span>
          <span className="kpi-val">{sys?.goroutines ?? '—'}</span>
          <span className="kpi-sub">{t('system.zeroCgo')}</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">{t('system.heapAlloc')}</span>
          <span className="kpi-val">{sys ? `${sys.alloc_mb.toFixed(1)} MB` : '—'}</span>
          <span className="kpi-sub">{t('system.heapSub')}</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">{t('system.uptime')}</span>
          <span className="kpi-val">{sys ? formatUptime(sys.uptime_seconds) : '—'}</span>
          <span className="kpi-sub">{t('system.promReady')}</span>
        </div>
      </div>

      {metricsPreview !== null && (
        <div className="smoked-console">
          <div style={{ padding: '10px 18px', borderBottom: '0.5px solid rgba(255,255,255,0.10)', display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <span className="mono" style={{ fontSize: 12, fontWeight: 600 }}>GET /metrics · text/plain; version=0.0.4</span>
            <button className="btn btn-sm" onClick={() => setMetricsPreview(null)}>{t('common.close')}</button>
          </div>
          <pre className="smoked-body" style={{ maxHeight: 260, overflowY: 'auto' }}>{metricsPreview}</pre>
        </div>
      )}

      <div className="card">
        <div className="card-head">
          <span className="card-title">{t('system.matrixTitle')}</span>
          <span className="pill-badge b-ok"><span className="beacon b-dot-ok" />{t('system.allBridges')}</span>
        </div>
        <table className="data-table">
          <thead>
            <tr>
              <th>{t('system.inboundFormat')}</th>
              <th>{t('system.openaiUp')}</th>
              <th>{t('system.anthropicUp')}</th>
              <th>{t('system.geminiUp')}</th>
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
              <h2 className="card-title" style={{ marginBottom: 12 }}>{t('system.pipelinesTitle')}</h2>
              <div className="setting-row">
                <div>
                  <strong>{t('system.aliasRewrite')}</strong>
                  <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>{t('system.aliasRewriteDesc')}</div>
                </div>
                <button
                  className={`ios-switch ${ws.model_alias_rewrite ? 'on' : ''}`}
                  aria-label={t('system.aliasRewrite')}
                  onClick={() => persist({ ...ws, model_alias_rewrite: !ws.model_alias_rewrite })}
                />
              </div>
              <div className="setting-row">
                <div>
                  <strong>{t('system.strictTools')}</strong>
                  <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>{t('system.strictToolsDesc')}</div>
                </div>
                <button
                  className={`ios-switch ${ws.strict_tool_schema ? 'on' : ''}`}
                  aria-label={t('system.strictTools')}
                  onClick={() => persist({ ...ws, strict_tool_schema: !ws.strict_tool_schema })}
                />
              </div>
              <div className="setting-row">
                <div>
                  <strong>{t('system.stripReasoning')}</strong>
                  <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>{t('system.stripReasoningDesc')}</div>
                </div>
                <button
                  className={`ios-switch ${ws.strip_reasoning_legacy ? 'on' : ''}`}
                  aria-label={t('system.stripReasoning')}
                  onClick={() => persist({ ...ws, strip_reasoning_legacy: !ws.strip_reasoning_legacy })}
                />
              </div>
              <div className="setting-row">
                <div>
                  <strong>{t('system.piiRedact')}</strong>
                  <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>{t('system.piiRedactDesc')}</div>
                </div>
                <button
                  className={`ios-switch ${ws.zero_log_pii_redaction ? 'on' : ''}`}
                  aria-label={t('system.piiRedact')}
                  onClick={() => persist({ ...ws, zero_log_pii_redaction: !ws.zero_log_pii_redaction })}
                />
              </div>
            </div>

            <div className="card card-body">
              <h2 className="card-title" style={{ marginBottom: 12 }}>{t('system.aliasMapTitle')}</h2>
              <div style={{ display: 'flex', gap: 8, marginBottom: 14, flexWrap: 'wrap' }}>
                <input className="input mono" style={{ flex: 1, minWidth: 120 }} placeholder={t('system.aliasFromPlaceholder')} value={aliasFrom} onChange={(e) => setAliasFrom(e.target.value)} />
                <input className="input mono" style={{ flex: 1, minWidth: 120 }} placeholder={t('system.aliasToPlaceholder')} value={aliasTo} onChange={(e) => setAliasTo(e.target.value)} />
                <button className="btn btn-primary" onClick={addAlias}>{t('common.add')}</button>
              </div>
              <table className="data-table">
                <thead>
                  <tr>
                    <th>{t('system.inboundAlias')}</th>
                    <th>{t('system.canonicalTarget')}</th>
                    <th></th>
                  </tr>
                </thead>
                <tbody>
                  {Object.entries(ws.model_aliases || {}).map(([k, v]) => (
                    <tr key={k}>
                      <td className="mono">{k}</td>
                      <td className="mono" style={{ fontWeight: 600 }}>{v}</td>
                      <td style={{ textAlign: 'right' }}>
                        <button className="btn btn-sm" onClick={() => removeAlias(k)}>{t('common.remove')}</button>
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
                <h2 className="card-title">{t('system.alertsTitle')}</h2>
                <span className="pill-badge b-neutral mono">SSRF + HMAC-SHA256</span>
              </div>
              <div className="field">
                <label className="field-label">{t('system.probeInterval')}</label>
                <select
                  className="select-input"
                  value={ws.health_probe_interval_sec}
                  onChange={(e) => setWs({ ...ws, health_probe_interval_sec: Number(e.target.value) })}
                >
                  <option value={0}>{t('system.probeManual')}</option>
                  <option value={30}>{t('system.probe30s')}</option>
                  <option value={60}>{t('system.probe60s')}</option>
                  <option value={300}>{t('system.probe5m')}</option>
                </select>
              </div>
              <div className="field">
                <label className="field-label">{t('system.webhookUrl')}</label>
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
                    {t('system.hmacSecret')} {ws.alert_webhook_secret_set ? t('system.configured') : t('auth.optional')}
                  </label>
                  <input
                    className="input mono"
                    type="password"
                    value={webhookSecret}
                    onChange={(e) => setWebhookSecret(e.target.value)}
                    placeholder={ws.alert_webhook_secret_set ? t('system.keepExisting') : 'whsec_...'}
                  />
                </div>
                <div className="field">
                  <label className="field-label">{t('system.lowBalThreshold')}</label>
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
                <button className="btn btn-primary" onClick={() => persist(ws, webhookSecret)}>{t('system.saveAlerts')}</button>
                <button className="btn" onClick={sendTestAlert} disabled={!ws.alert_webhook_url}>{t('system.sendTestAlert')}</button>
              </div>
            </div>

            <div className="card">
              <div className="card-head">
                <span className="card-title">{t('system.recentAlerts')}</span>
                <span className="pill-badge b-neutral mono">{t('system.loggedCount', { count: alerts.length })}</span>
              </div>
              <table className="data-table">
                <thead>
                  <tr>
                    <th>{t('system.colEvent')}</th>
                    <th>{t('common.status')}</th>
                    <th>{t('system.colSummary')}</th>
                  </tr>
                </thead>
                <tbody>
                  {alerts.map((a) => (
                    <tr key={a.id}>
                      <td className="mono" style={{ fontWeight: 600 }}>{a.event}</td>
                      <td>
                        <span className={`pill-badge ${a.success ? 'b-ok' : 'b-err'}`}>
                          {a.success ? `HTTP ${a.status_code}` : a.status_code ? `HTTP ${a.status_code}` : t('system.failed')}
                        </span>
                      </td>
                      <td style={{ fontSize: 12, color: 'var(--n-label-2)' }}>{a.summary}</td>
                    </tr>
                  ))}
                  {alerts.length === 0 && (
                    <tr>
                      <td colSpan={3} style={{ textAlign: 'center', color: 'var(--n-label-3)', padding: 24 }}>
                        {t('system.emptyAlerts')}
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
