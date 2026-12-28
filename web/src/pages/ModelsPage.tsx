import { FormEvent, useEffect, useState } from 'react';
import { api, ModelPricing } from '../api/client';

export function ModelsPage({
  isAdmin,
  onTryModel,
}: {
  isAdmin: boolean;
  onTryModel: (id: string) => void;
}) {
  const [models, setModels] = useState<ModelPricing[]>([]);
  const [prov, setProv] = useState('All');
  const [selId, setSelId] = useState('');
  const [showForm, setShowForm] = useState<'none' | 'create' | 'edit'>('none');
  const [err, setErr] = useState('');
  const [okMsg, setOkMsg] = useState('');

  const [mId, setMId] = useState('');
  const [mProv, setMProv] = useState('Custom');
  const [mCtx, setMCtx] = useState('128K');
  const [mIn, setMIn] = useState('1.00');
  const [mOut, setMOut] = useState('3.00');
  const [mCR, setMCR] = useState('0.10');
  const [mCW, setMCW] = useState('1.25');
  const [mCaps, setMCaps] = useState('Tools, Vision');
  const [mProtos, setMProtos] = useState('OpenAI Chat');

  const load = () => {
    api.models()
      .then((r) => {
        setModels(r.items);
        if (!selId && r.items.length > 0) setSelId(r.items[0].id);
      })
      .catch((e) => setErr(e.message));
  };
  useEffect(() => { load(); }, []);

  const providers = ['All', ...Array.from(new Set(models.map((m) => m.provider)))];
  const filtered = models.filter((m) => prov === 'All' || m.provider === prov);
  const sel = filtered.find((m) => m.id === selId) || filtered[0];

  const openCreate = () => {
    setErr('');
    setOkMsg('');
    setMId('');
    setMProv('Custom');
    setMCtx('128K');
    setMIn('1.00');
    setMOut('3.00');
    setMCR('0.10');
    setMCW('1.25');
    setMCaps('Tools, Vision');
    setMProtos('OpenAI Chat');
    setShowForm('create');
  };

  const openEdit = (m: ModelPricing) => {
    setErr('');
    setOkMsg('');
    setMId(m.id);
    setMProv(m.provider);
    setMCtx(m.context_window);
    setMIn(String(m.input_per_1m_usd));
    setMOut(String(m.output_per_1m_usd));
    setMCR(String(m.cache_read_per_1m_usd));
    setMCW(String(m.cache_write_per_1m_usd));
    setMCaps(m.capabilities.join(', '));
    setMProtos(m.protocols.join(', '));
    setShowForm('edit');
  };

  const submitForm = async (e: FormEvent) => {
    e.preventDefault();
    setErr('');
    setOkMsg('');
    const payload = {
      provider: mProv.trim(),
      context_window: mCtx.trim() || '128K',
      input_per_1m_usd: Number(mIn) || 0,
      output_per_1m_usd: Number(mOut) || 0,
      cache_read_per_1m_usd: Number(mCR) || 0,
      cache_write_per_1m_usd: Number(mCW) || 0,
      capabilities: mCaps.split(',').map((s) => s.trim()).filter(Boolean),
      protocols: mProtos.split(',').map((s) => s.trim()).filter(Boolean),
    };
    try {
      if (showForm === 'create') {
        const created = await api.createModel({ id: mId.trim(), ...payload });
        setSelId(created.id);
        setOkMsg(`Added custom model ${created.id}.`);
      } else {
        const updated = await api.updateModel(mId, payload);
        setSelId(updated.id);
        setOkMsg(`Updated pricing for ${updated.id}.`);
      }
      setShowForm('none');
      load();
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  const handleDelete = async (id: string) => {
    setErr('');
    setOkMsg('');
    try {
      await api.deleteModel(id);
      setOkMsg(`Deleted model ${id}.`);
      if (selId === id) setSelId('');
      load();
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">Models & Pricing</h1>
          <p className="page-desc">Published model catalog with dynamic admin pricing and exact micro-dollar prompt-cache multipliers.</p>
        </div>
        <div className="head-actions">
          <div className="segmented">
            {providers.map((p) => (
              <button key={p} className={`seg-btn ${prov === p ? 'active' : ''}`} onClick={() => setProv(p)}>{p}</button>
            ))}
          </div>
          {isAdmin && (
            <button className="btn btn-primary" onClick={() => (showForm === 'none' ? openCreate() : setShowForm('none'))}>
              {showForm === 'none' ? '+ Add Model' : 'Cancel'}
            </button>
          )}
        </div>
      </div>

      {err && <div className="err-banner">{err}</div>}
      {okMsg && <div className="ok-banner">{okMsg}</div>}

      {isAdmin && showForm !== 'none' && (
        <form onSubmit={submitForm} className="card card-body" style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <strong>{showForm === 'create' ? 'Add Custom Model & Pricing' : `Edit Pricing: ${mId}`}</strong>
          <div className="form-grid">
            <div className="field">
              <label className="field-label">Model ID</label>
              <input className="input mono" required disabled={showForm === 'edit'} value={mId} onChange={(e) => setMId(e.target.value)} placeholder="qwen-3-coder-32b" />
            </div>
            <div className="field">
              <label className="field-label">Provider</label>
              <input className="input" required value={mProv} onChange={(e) => setMProv(e.target.value)} placeholder="Alibaba / vLLM / Custom" />
            </div>
            <div className="field">
              <label className="field-label">Input / Output ($ per 1M tokens)</label>
              <div style={{ display: 'flex', gap: 8 }}>
                <input className="input mono" type="number" step="0.01" min={0} value={mIn} onChange={(e) => setMIn(e.target.value)} style={{ width: '50%' }} placeholder="Input" />
                <input className="input mono" type="number" step="0.01" min={0} value={mOut} onChange={(e) => setMOut(e.target.value)} style={{ width: '50%' }} placeholder="Output" />
              </div>
            </div>
            <div className="field">
              <label className="field-label">Cache Read / Cache Write ($ per 1M)</label>
              <div style={{ display: 'flex', gap: 8 }}>
                <input className="input mono" type="number" step="0.01" min={0} value={mCR} onChange={(e) => setMCR(e.target.value)} style={{ width: '50%' }} placeholder="Read" />
                <input className="input mono" type="number" step="0.01" min={0} value={mCW} onChange={(e) => setMCW(e.target.value)} style={{ width: '50%' }} placeholder="Write" />
              </div>
            </div>
            <div className="field">
              <label className="field-label">Context Window</label>
              <input className="input mono" value={mCtx} onChange={(e) => setMCtx(e.target.value)} placeholder="128K" />
            </div>
            <div className="field">
              <label className="field-label">Capabilities (comma-separated)</label>
              <input className="input" value={mCaps} onChange={(e) => setMCaps(e.target.value)} placeholder="Tools, Vision, Reasoning, Cache" />
            </div>
          </div>
          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
            <button type="button" className="btn" onClick={() => setShowForm('none')}>Cancel</button>
            <button type="submit" className="btn btn-primary">{showForm === 'create' ? 'Save Model' : 'Update Pricing'}</button>
          </div>
        </form>
      )}

      <div className="logs-split">
        <div className="card">
          <table className="data-table">
            <thead><tr><th>Model ID</th><th>Provider</th><th>Context</th><th>Input/1M</th><th>Cache Read</th><th>Output/1M</th></tr></thead>
            <tbody>
              {filtered.map((m) => (
                <tr key={m.id} className={sel?.id === m.id ? 'selected' : ''} style={{ cursor: 'pointer' }} onClick={() => setSelId(m.id)}>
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
            {!sel.capabilities.includes('Embeddings') && (
              <button className="btn btn-primary" style={{ width: '100%' }} onClick={() => onTryModel(sel.id)}>
                Open in Playground →
              </button>
            )}
            {isAdmin && (
              <div style={{ display: 'flex', gap: 8 }}>
                <button className="btn" style={{ flex: 1 }} onClick={() => openEdit(sel)}>Edit Pricing</button>
                <button className="btn" onClick={() => handleDelete(sel.id)}>Delete</button>
              </div>
            )}
          </aside>
        )}
      </div>
    </>
  );
}
