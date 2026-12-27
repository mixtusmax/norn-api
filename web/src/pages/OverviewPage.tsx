import { useEffect, useState } from 'react';
import { api } from '../api/client';
import { ScreenId } from '../components/Shell';

export function OverviewPage({ onNav }: { onNav: (s: ScreenId) => void }) {
  const [data, setData] = useState<Awaited<ReturnType<typeof api.overview>> | null>(null);
  useEffect(() => { api.overview().then(setData).catch(() => {}); }, []);

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">Overview</h1>
          <p className="page-desc">Live 24-hour gateway telemetry, upstream readiness, and quick verification.</p>
        </div>
        <div className="head-actions">
          <button className="btn" onClick={() => onNav('channels')}>Manage Channels</button>
          <button className="btn btn-primary" onClick={() => onNav('keys')}>+ Create API Key</button>
        </div>
      </div>

      <div className="kpi-grid">
        <div className="kpi-card">
          <span className="kpi-label">24h Spend</span>
          <span className="kpi-val">${(data?.spend_24h_usd ?? 0).toFixed(4)}</span>
          <span className="kpi-sub">Exact micro-dollar ledger</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">Requests (24h)</span>
          <span className="kpi-val">{(data?.requests_24h ?? 0).toLocaleString()}</span>
          <span className="kpi-sub">{(data?.success_rate ?? 100).toFixed(2)}% delivered</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">Median TTFT</span>
          <span className="kpi-val">{data?.median_ttft_ms ?? 0} ms</span>
          <span className="kpi-sub">{data?.healthy_count ?? 0}/{data?.channel_count ?? 0} channels healthy</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">Active Keys</span>
          <span className="kpi-val">{data?.key_count ?? 0}</span>
          <span className="kpi-sub">{data?.model_count ?? 0} models priced</span>
        </div>
      </div>

      <div className="card">
        <div className="card-head">
          <span className="card-title">Upstream Channels ({data?.channel_count ?? 0})</span>
          <button className="btn btn-sm" onClick={() => onNav('channels')}>Configure</button>
        </div>
        {data && data.channels.length === 0 ? (
          <div className="card-body" style={{ color: 'var(--n-label-2)' }}>
            No upstream channels configured yet. Add your first provider channel on the Channels page to begin routing requests.
          </div>
        ) : (
          <table className="data-table">
            <thead><tr><th>Channel</th><th>Provider</th><th>Protocol</th><th>Status</th><th>Priority / Weight</th><th>TTFT</th></tr></thead>
            <tbody>
              {(data?.channels ?? []).map((ch) => (
                <tr key={ch.id}>
                  <td style={{ fontWeight: 600 }}>{ch.name}</td>
                  <td><span className="pill-badge b-neutral">{ch.provider}</span></td>
                  <td className="mono" style={{ fontSize: 12 }}>{ch.protocol}</td>
                  <td><span className={`pill-badge ${ch.status === 'healthy' ? 'b-ok' : ch.status === 'degraded' ? 'b-warn' : 'b-neutral'}`}>{ch.status_detail}</span></td>
                  <td className="mono">P{ch.priority} · W{ch.weight}</td>
                  <td className="mono">{ch.median_ttft_ms} ms</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </>
  );
}
