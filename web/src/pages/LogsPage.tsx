import { useEffect, useState } from 'react';
import { api, UsageLog } from '../api/client';
import { useI18n } from '../i18n';

export function LogsPage() {
  const { t } = useI18n();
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
          <h1 className="page-title">{t('nav.logs')}</h1>
          <p className="page-desc">{t('logs.desc')}</p>
        </div>
        <div className="head-actions">
          <input
            className="input"
            placeholder={t('logs.filterPlaceholder')}
            value={modelFilter}
            onChange={(e) => { setModelFilter(e.target.value); load(e.target.value); }}
          />
          <a
            className="btn"
            style={{ textDecoration: 'none' }}
            href={`/api/v1/logs/export?format=csv&model=${encodeURIComponent(modelFilter)}`}
            download="norn-usage-logs.csv"
          >
            {t('common.exportCsv')}
          </a>
          <a
            className="btn"
            style={{ textDecoration: 'none' }}
            href={`/api/v1/logs/export?format=json&model=${encodeURIComponent(modelFilter)}`}
            download="norn-usage-logs.json"
          >
            {t('common.exportJson')}
          </a>
          <button className="btn" onClick={() => load()}>{t('common.refresh')}</button>
        </div>
      </div>

      <div className="logs-split">
        <div className="card">
          {items.length === 0 ? (
            <div className="card-body" style={{ color: 'var(--n-label-2)' }}>{t('logs.empty')}</div>
          ) : (
            <table className="data-table">
              <thead>
                <tr>
                  <th>{t('common.model')}</th>
                  <th>{t('common.channel')}</th>
                  <th>{t('common.status')}</th>
                  <th>TTFT</th>
                  <th>{t('logs.inCacheOut')}</th>
                  <th>{t('common.cost')}</th>
                </tr>
              </thead>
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
              <strong>{t('logs.inspector')}</strong>
              <span className={`pill-badge ${sel.status_code === 200 ? 'b-ok' : 'b-err'}`}>{sel.status_label}</span>
            </div>
            <div className="insp-kv">
              <span className="insp-k">{t('logs.requestId')}</span><span className="insp-v">{sel.id}</span>
              <span className="insp-k">{t('common.model')}</span><span className="insp-v">{sel.model}</span>
              <span className="insp-k">{t('common.channel')}</span><span className="insp-v">{sel.channel_name || '—'}</span>
              <span className="insp-k">{t('common.protocol')}</span><span className="insp-v">{sel.inbound_protocol}</span>
              <span className="insp-k">{t('logs.apiKey')}</span><span className="insp-v">{sel.api_key_name}</span>
              <span className="insp-k">{t('logs.ttftTotal')}</span><span className="insp-v">{sel.ttft_ms} ms / {sel.duration_ms} ms</span>
              <span className="insp-k">{t('logs.cacheRead')}</span><span className="insp-v" style={{ color: 'var(--n-green)', fontWeight: 600 }}>{sel.cache_read_tokens} tok</span>
              <span className="insp-k">{t('logs.cacheWrite')}</span><span className="insp-v">{sel.cache_write_tokens} tok</span>
              <span className="insp-k">{t('logs.billedCost')}</span><span className="insp-v" style={{ fontWeight: 700 }}>${sel.cost_usd.toFixed(6)}</span>
              {sel.error_summary && (
                <>
                  <span className="insp-k">{t('logs.error')}</span><span className="insp-v">{sel.error_summary}</span>
                </>
              )}
            </div>
          </aside>
        )}
      </div>
    </>
  );
}
