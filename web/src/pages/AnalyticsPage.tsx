import { useEffect, useState } from 'react';
import { AnalyticsReport, api, DailySpendPoint } from '../api/client';
import { useI18n } from '../i18n';

const SERIES_COLORS = {
  claude: 'var(--n-label)',
  gpt: 'var(--n-label-2)',
  gemini: '#71717a',
  deepseek: '#a1a1aa',
  other: 'var(--n-fill)',
};

function fmtCompact(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return String(n);
}

export function AnalyticsPage() {
  const { t, trErr, locale } = useI18n();
  const [range, setRange] = useState<'24H' | '7D' | '30D'>('7D');
  const [data, setData] = useState<AnalyticsReport | null>(null);
  const [hovered, setHovered] = useState<DailySpendPoint | null>(null);
  const [err, setErr] = useState('');

  useEffect(() => {
    setErr('');
    api.analytics(range).then(setData).catch((e) => setErr(trErr(e.message)));
  }, [range, trErr]);

  const series = data?.daily_series || [];
  const maxDay = Math.max(0.01, ...series.map((d) => d.total_usd));

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">{t('nav.analytics')}</h1>
          <p className="page-desc">{t('analytics.desc')}</p>
        </div>
        <div className="segmented" role="tablist" aria-label="Time window">
          {(['24H', '7D', '30D'] as const).map((r) => (
            <button key={r} className={`seg-btn ${range === r ? 'active' : ''}`} onClick={() => setRange(r)}>
              {r}
            </button>
          ))}
        </div>
      </div>

      {err && <div className="err-banner">{err}</div>}

      <div className="kpi-grid">
        <div className="kpi-card">
          <span className="kpi-label">{t('analytics.totalTokens', { range })}</span>
          <span className="kpi-val">{fmtCompact(data?.total_tokens ?? 0)}</span>
          <span className="kpi-sub">{t('analytics.settledReqs', { count: data?.total_requests ?? 0 })}</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">{t('analytics.cacheRatio')}</span>
          <span className="kpi-val">{(data?.cache_hit_ratio ?? 0).toFixed(1)}%</span>
          <span className="kpi-sub">{t('analytics.cacheSub')}</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">{t('analytics.totalSpend', { range })}</span>
          <span className="kpi-val">${(data?.total_spend_usd ?? 0).toFixed(4)}</span>
          <span className="kpi-sub">{t('analytics.ledgerSub')}</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">{t('analytics.peakRpm')}</span>
          <span className="kpi-val">{data?.peak_rpm ?? 0} RPM</span>
          <span className="kpi-sub">{t('analytics.errSub', { rate: (data?.error_rate_pct ?? 0).toFixed(2) })}</span>
        </div>
      </div>

      <div className="card">
        <div className="card-head">
          <span className="card-title">{t('analytics.dailySpend')}</span>
          <div className="chart-legend">
            <span><span className="legend-dot" style={{ background: SERIES_COLORS.claude }} />Claude</span>
            <span><span className="legend-dot" style={{ background: SERIES_COLORS.gpt }} />GPT</span>
            <span><span className="legend-dot" style={{ background: SERIES_COLORS.gemini }} />Gemini</span>
            <span><span className="legend-dot" style={{ background: SERIES_COLORS.deepseek }} />DeepSeek</span>
          </div>
        </div>
        <div className="card-body">
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 10, minHeight: 22, gap: 10, flexWrap: 'wrap' }}>
            <span style={{ fontSize: 12, color: 'var(--n-label-3)' }}>
              {hovered
                ? t('analytics.hoverDetail', {
                    day: hovered.day,
                    total: hovered.total_usd.toFixed(4),
                    claude: hovered.claude.toFixed(4),
                    gpt: hovered.gpt.toFixed(4),
                    gemini: hovered.gemini.toFixed(4),
                    deepseek: hovered.deepseek.toFixed(4),
                  })
                : t('analytics.hoverHint')}
            </span>
            <span className="mono" style={{ fontSize: 11.5, color: 'var(--n-label-3)' }}>
              {t('analytics.peakDay', { val: maxDay.toFixed(4) })}
            </span>
          </div>
          <svg viewBox="0 0 720 190" style={{ width: '100%', height: 190, display: 'block' }} role="img" aria-label={t('analytics.dailySpend')}>
            {[0, 0.5, 1].map((g) => (
              <line key={g} x1={12} x2={708} y1={16 + g * 136} y2={16 + g * 136} stroke="currentColor" strokeOpacity={0.09} strokeDasharray="3 4" />
            ))}
            {series.map((pt, i) => {
              const slotW = 680 / Math.max(1, series.length);
              const barW = Math.min(42, slotW * 0.54);
              const x = 20 + i * slotW + (slotW - barW) / 2;
              const segs: Array<[number, string]> = [
                [pt.claude, SERIES_COLORS.claude],
                [pt.gpt, SERIES_COLORS.gpt],
                [pt.gemini, SERIES_COLORS.gemini],
                [pt.deepseek, SERIES_COLORS.deepseek],
                [pt.other, SERIES_COLORS.other],
              ];
              let yCur = 152;
              return (
                <g
                  key={pt.day}
                  onMouseEnter={() => setHovered(pt)}
                  onMouseLeave={() => setHovered(null)}
                  style={{ cursor: 'pointer' }}
                >
                  <rect x={x - 4} y={12} width={barW + 8} height={144} fill="transparent" />
                  {pt.total_usd <= 0 ? (
                    <rect x={x} y={148} width={barW} height={4} rx={2} fill="currentColor" fillOpacity={0.14} />
                  ) : (
                    segs.map(([val, color], idx) => {
                      if (val <= 0) return null;
                      const h = Math.max(3, (val / maxDay) * 130);
                      yCur -= h;
                      return <rect key={idx} x={x} y={yCur} width={barW} height={h} rx={3} fill={color} fillOpacity={hovered?.day === pt.day ? 1 : 0.85} />;
                    })
                  )}
                  <text x={x + barW / 2} y={174} textAnchor="middle" fill="currentColor" fillOpacity={0.55} fontSize="10.5" fontFamily="var(--n-mono)">
                    {pt.day}
                  </text>
                </g>
              );
            })}
          </svg>
        </div>
      </div>

      <div className="card">
        <div className="card-head">
          <span className="card-title">{t('analytics.breakdown')}</span>
          <span className="pill-badge b-neutral mono">
            {t('analytics.activeModels', { count: data?.model_breakdown.length ?? 0 })}
          </span>
        </div>
        <table className="data-table">
          <thead>
            <tr>
              <th>{t('common.model')}</th>
              <th>{t('common.requests')}</th>
              <th>{t('analytics.inputTokens')}</th>
              <th>{t('analytics.cacheRead')}</th>
              <th>{t('analytics.outputTokens')}</th>
              <th>{t('analytics.attributedSpend')}</th>
            </tr>
          </thead>
          <tbody>
            {(data?.model_breakdown || []).map((m) => (
              <tr key={m.model}>
                <td className="mono" style={{ fontWeight: 600 }}>{m.model}</td>
                <td className="mono">{m.requests}</td>
                <td className="mono">{m.input_tokens.toLocaleString(locale)}</td>
                <td className="mono">{m.cache_read_tokens.toLocaleString(locale)}</td>
                <td className="mono">{m.output_tokens.toLocaleString(locale)}</td>
                <td className="mono" style={{ fontWeight: 600 }}>${m.cost_usd.toFixed(5)}</td>
              </tr>
            ))}
            {(!data || data.model_breakdown.length === 0) && (
              <tr>
                <td colSpan={6} style={{ textAlign: 'center', color: 'var(--n-label-3)', padding: 28 }}>
                  {t('analytics.empty', { range })}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </>
  );
}
