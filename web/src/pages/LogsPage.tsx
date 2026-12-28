import { useEffect, useState } from 'react';
import { api, UsageLog } from '../api/client';

export function LogsPage() {
  const [items, setItems] = useState<UsageLog[]>([]);
  const [modelFilter, setModelFilter] = useState('');
  const [selIdx, setSelIdx] = useState(0);

  const load = (q = modelFilter) => api.logs(q).then((r) => setItems(r.items)).catch(() => {});
  useEffect(() => { load(''); }, []);

  const sel = items[selIdx];

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">Usage Logs</h1>
          <p className="page-desc">Immutable per-request ledger with granular prompt-cache accounting and Request Inspector.</p>
        </div>
        <div className="head-actions">
          <input
            className="input"
            placeholder="Filter by model..."
            value={modelFilter}
            onChange={(e) => { setModelFilter(e.target.value); load(e.target.value); }}
          />
          <a
            className="btn"
            style={{ textDecoration: 'none' }}
            href={`/api/v1/logs/export?format=csv&model=${encodeURIComponent(modelFilter)}`}
            download="norn-usage-logs.csv"
          >
            Export CSV
          </a>
          <a
            className="btn"
            style={{ textDecoration: 'none' }}
            href={`/api/v1/logs/export?format=json&model=${encodeURIComponent(modelFilter)}`}
            download="norn-usage-logs.json"
          >
            Export JSON
          </a>
          <button className="btn" onClick={() => load()}>Refresh</button>
        </div>
      </div>

      <div className="logs-split">
        <div className="card">
          {items.length === 0 ? (
            <div className="card-body" style={{ color: 'var(--n-label-2)' }}>No gateway invocations recorded yet.</div>
          ) : (
            <table className="data-table">
              <thead><tr><th>Model</th><th>Channel</th><th>Status</th><th>TTFT</th><th>In / Cache / Out</th><th>Cost</th></tr></thead>
              <tbody>
                {items.map((r, i) => (
                  <tr key={r.id} className={selIdx === i ? 'selected' : ''} style={{ cursor: 'pointer' }} onClick={() => setSelIdx(i)}>
                    <td className="mono" style={{ fontWeight: 600 }}>{r.model}</td>
                    <td className="mono" style={{ fontSize: 12 }}>{r.channel_name || '—'}</td>
                    <td><span className={`pill-badge ${r.status_code === 200 ? 'b-ok' : r.status_code >= 400 ? 'b-err' : 'b-warn'}`}>{r.status_label}</span></td>
                    <td className="mono">{r.ttft_ms} ms</td>
                    <td className="mono">{r.input_tokens} / {r.cache_read_tokens} / {r.output_tokens}</td>
                    <td className="mono">${r.cost_usd.toFixed(6)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>

        {sel && (
          <aside className="inspector-sheet">
            <div className="sheet-grabber" />
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <strong>Request Inspector</strong>
              <span className={`pill-badge ${sel.status_code === 200 ? 'b-ok' : 'b-err'}`}>{sel.status_label}</span>
            </div>
            <div className="insp-kv">
              <span className="insp-k">Request ID</span><span className="insp-v">{sel.id}</span>
              <span className="insp-k">Model</span><span className="insp-v">{sel.model}</span>
              <span className="insp-k">Channel</span><span className="insp-v">{sel.channel_name || '—'}</span>
              <span className="insp-k">Protocol</span><span className="insp-v">{sel.inbound_protocol}</span>
              <span className="insp-k">API Key</span><span className="insp-v">{sel.api_key_name}</span>
              <span className="insp-k">TTFT / Total</span><span className="insp-v">{sel.ttft_ms} ms / {sel.duration_ms} ms</span>
              <span className="insp-k">Cache Read</span><span className="insp-v" style={{ color: 'var(--n-green)', fontWeight: 600 }}>{sel.cache_read_tokens} tok</span>
              <span className="insp-k">Cache Write</span><span className="insp-v">{sel.cache_write_tokens} tok</span>
              <span className="insp-k">Billed Cost</span><span className="insp-v" style={{ fontWeight: 700 }}>${sel.cost_usd.toFixed(6)}</span>
              {sel.error_summary && (
                <>
                  <span className="insp-k">Error</span><span className="insp-v">{sel.error_summary}</span>
                </>
              )}
            </div>
          </aside>
        )}
      </div>
    </>
  );
}
