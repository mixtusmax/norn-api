import { useEffect, useState } from 'react';
import { api } from '../api/client';
import { ScreenId } from '../components/Shell';
import { useI18n } from '../i18n';

export function OverviewPage({ onNav }: { onNav: (s: ScreenId) => void }) {
  const { t, locale } = useI18n();
  const [data, setData] = useState<Awaited<ReturnType<typeof api.overview>> | null>(null);
  useEffect(() => { api.overview().then(setData).catch(() => {}); }, []);

  const formatStatus = (status: string, detail: string) => {
    const low = (detail || status || '').toLowerCase();
    if (low === 'healthy') return t('common.healthy');
    if (low === 'degraded') return t('common.degraded');
    if (low === 'disabled') return t('common.disabled');
    return detail || status;
  };

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">{t('nav.overview')}</h1>
          <p className="page-desc">{t('overview.desc')}</p>
        </div>
        <div className="head-actions">
          <button className="btn" onClick={() => onNav('channels')}>{t('overview.manageChannels')}</button>
          <button className="btn btn-primary" onClick={() => onNav('keys')}>{t('overview.createKey')}</button>
        </div>
      </div>

      <div className="kpi-grid">
        <div className="kpi-card">
          <span className="kpi-label">{t('overview.spend24h')}</span>
          <span className="kpi-val">${(data?.spend_24h_usd ?? 0).toFixed(4)}</span>
          <span className="kpi-sub">{t('overview.spendSub')}</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">{t('overview.requests24h')}</span>
          <span className="kpi-val">{(data?.requests_24h ?? 0).toLocaleString(locale)}</span>
          <span className="kpi-sub">{t('overview.delivered', { rate: (data?.success_rate ?? 100).toFixed(2) })}</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">{t('overview.medianTtft')}</span>
          <span className="kpi-val">{data?.median_ttft_ms ?? 0} ms</span>
          <span className="kpi-sub">
            {t('overview.channelsHealthy', { healthy: data?.healthy_count ?? 0, total: data?.channel_count ?? 0 })}
          </span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">{t('overview.activeKeys')}</span>
          <span className="kpi-val">{data?.key_count ?? 0}</span>
          <span className="kpi-sub">{t('overview.modelsPriced', { count: data?.model_count ?? 0 })}</span>
        </div>
      </div>

      <div className="card">
        <div className="card-head">
          <span className="card-title">{t('overview.upstreamChannels', { count: data?.channel_count ?? 0 })}</span>
          <button className="btn btn-sm" onClick={() => onNav('channels')}>{t('overview.configure')}</button>
        </div>
        {data && data.channels.length === 0 ? (
          <div className="card-body" style={{ color: 'var(--n-label-2)' }}>
            {t('overview.emptyChannels')}
          </div>
        ) : (
          <table className="data-table">
            <thead>
              <tr>
                <th>{t('common.channel')}</th>
                <th>{t('common.provider')}</th>
                <th>{t('common.protocol')}</th>
                <th>{t('common.status')}</th>
                <th>{t('overview.priorityWeight')}</th>
                <th>TTFT</th>
              </tr>
            </thead>
            <tbody>
              {(data?.channels ?? []).map((ch) => (
                <tr key={ch.id}>
                  <td style={{ fontWeight: 600 }}>{ch.name}</td>
                  <td><span className="pill-badge b-neutral">{ch.provider}</span></td>
                  <td className="mono" style={{ fontSize: 12 }}>{ch.protocol}</td>
                  <td>
                    <span className={`pill-badge ${ch.status === 'healthy' ? 'b-ok' : ch.status === 'degraded' ? 'b-warn' : 'b-neutral'}`}>
                      {formatStatus(ch.status, ch.status_detail)}
                    </span>
                  </td>
                  <td className="mono" style={{ whiteSpace: 'nowrap' }}>P{ch.priority} · W{ch.weight}</td>
                  <td className="mono" style={{ whiteSpace: 'nowrap' }}>{ch.median_ttft_ms} ms</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </>
  );
}
