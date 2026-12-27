import { useEffect, useState } from 'react';
import { api, ModelPricing } from '../api/client';

export function ModelsPage({ onTryModel }: { onTryModel: (id: string) => void }) {
  const [models, setModels] = useState<ModelPricing[]>([]);
  const [prov, setProv] = useState('All');
  const [selIdx, setSelIdx] = useState(0);
  useEffect(() => { api.models().then((r) => setModels(r.items)).catch(() => {}); }, []);

  const filtered = models.filter((m) => prov === 'All' || m.provider === prov);
  const sel = filtered[selIdx] || filtered[0];

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">Models & Pricing</h1>
          <p className="page-desc">Published model catalog with exact micro-dollar prompt-cache read/write multipliers.</p>
        </div>
        <div className="segmented">
          {['All', 'Anthropic', 'OpenAI', 'Google', 'DeepSeek'].map((p) => (
            <button key={p} className={`seg-btn ${prov === p ? 'active' : ''}`} onClick={() => { setProv(p); setSelIdx(0); }}>{p}</button>
          ))}
        </div>
      </div>

      <div className="logs-split">
        <div className="card">
          <table className="data-table">
            <thead><tr><th>Model ID</th><th>Provider</th><th>Context</th><th>Input/1M</th><th>Cache Read</th><th>Output/1M</th></tr></thead>
            <tbody>
              {filtered.map((m, i) => (
                <tr key={m.id} className={sel?.id === m.id ? 'selected' : ''} style={{ cursor: 'pointer' }} onClick={() => setSelIdx(i)}>
                  <td className="mono" style={{ fontWeight: 600 }}>{m.id}</td>
                  <td><span className="pill-badge b-neutral">{m.provider}</span></td>
                  <td className="mono">{m.context_window}</td>
                  <td className="mono">${m.input_per_1m_usd.toFixed(2)}</td>
                  <td className="mono" style={{ color: 'var(--n-green)', fontWeight: 600 }}>${m.cache_read_per_1m_usd.toFixed(2)}</td>
                  <td className="mono" style={{ fontWeight: 600 }}>${m.output_per_1m_usd.toFixed(2)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        {sel && (
          <aside className="inspector-sheet">
            <div className="sheet-grabber" />
            <strong className="mono">{sel.id}</strong>
            <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
              {sel.capabilities.map((c) => <span key={c} className="pill-badge b-neutral">{c}</span>)}
            </div>
            <div className="insp-kv">
              <span className="insp-k">Context</span><span className="insp-v">{sel.context_window}</span>
              <span className="insp-k">Cache Write</span><span className="insp-v">${sel.cache_write_per_1m_usd.toFixed(2)} / 1M</span>
              <span className="insp-k">Protocols</span><span className="insp-v">{sel.protocols.join(' · ')}</span>
            </div>
            <button className="btn btn-primary" style={{ width: '100%' }} onClick={() => onTryModel(sel.id)}>
              Open in Playground →
            </button>
          </aside>
        )}
      </div>
    </>
  );
}
