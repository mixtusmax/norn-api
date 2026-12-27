import { FormEvent, useEffect, useState } from 'react';
import { api, APIKeyItem } from '../api/client';

export function KeysPage() {
  const [items, setItems] = useState<APIKeyItem[]>([]);
  const [name, setName] = useState('');
  const [models, setModels] = useState('*');
  const [capUSD, setCapUSD] = useState(50);
  const [rpm, setRpm] = useState(120);
  const [rawSecret, setRawSecret] = useState('');
  const [err, setErr] = useState('');

  const load = () => api.keys().then((r) => setItems(r.items)).catch((e) => setErr(e.message));
  useEffect(() => { load(); }, []);

  const create = async (e: FormEvent) => {
    e.preventDefault();
    setErr('');
    try {
      const res = await api.createKey({
        name,
        tenant_group: 'enterprise',
        allowed_models: models.split(',').map((s) => s.trim()).filter(Boolean),
        cap_usd: capUSD,
        rpm_limit: rpm,
      });
      setRawSecret(res.raw_secret);
      setName('');
      load();
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">API Keys</h1>
          <p className="page-desc">SHA-256 hashed credentials with model allowlists, GCRA RPM limits, and atomic spend caps.</p>
        </div>
      </div>

      {err && <div className="err-banner">{err}</div>}

      {rawSecret && (
        <div className="card card-body" style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
          <div>
            <div style={{ fontSize: 12, color: 'var(--n-label-2)' }}>Copy this key now — it is hashed with SHA-256 and never shown again:</div>
            <div className="mono" style={{ fontWeight: 600, marginTop: 4 }}>{rawSecret}</div>
          </div>
          <button className="btn btn-sm" onClick={() => { navigator.clipboard?.writeText(rawSecret); setRawSecret(''); }}>Copy & Dismiss</button>
        </div>
      )}

      <form onSubmit={create} className="card card-body" style={{ display: 'flex', gap: 10, flexWrap: 'wrap', alignItems: 'flex-end' }}>
        <div className="field"><label className="field-label">Key Name</label><input className="input" required value={name} onChange={(e) => setName(e.target.value)} placeholder="prod-agents" /></div>
        <div className="field"><label className="field-label">Allowed Models</label><input className="input mono" value={models} onChange={(e) => setModels(e.target.value)} /></div>
        <div className="field"><label className="field-label">Cap (USD, 0=unlim)</label><input className="input mono" style={{ width: 130 }} type="number" min={0} step="0.01" value={capUSD} onChange={(e) => setCapUSD(Number(e.target.value))} /></div>
        <div className="field"><label className="field-label">RPM</label><input className="input mono" style={{ width: 90 }} type="number" min={1} value={rpm} onChange={(e) => setRpm(Number(e.target.value))} /></div>
        <button className="btn btn-primary" type="submit">+ Create API Key</button>
      </form>

      <div className="card">
        <table className="data-table">
          <thead><tr><th>Name</th><th>Prefix</th><th>Models</th><th>Spend / Cap</th><th>RPM</th><th>Status</th><th>Action</th></tr></thead>
          <tbody>
            {items.map((k) => (
              <tr key={k.id}>
                <td style={{ fontWeight: 600 }}>{k.name}</td>
                <td className="mono" style={{ fontSize: 12 }}>{k.prefix}</td>
                <td className="mono" style={{ fontSize: 12 }}>{k.allowed_models.join(', ')}</td>
                <td className="mono">${k.spent_usd.toFixed(4)} / {k.cap_usd > 0 ? `$${k.cap_usd.toFixed(2)}` : 'Unlimited'}</td>
                <td className="mono">{k.rpm_limit}</td>
                <td><span className={`pill-badge ${k.active ? 'b-ok' : 'b-neutral'}`}>{k.active ? 'Active' : 'Revoked'}</span></td>
                <td>{k.active && <button className="btn btn-sm" onClick={async () => { await api.revokeKey(k.id); load(); }}>Revoke</button>}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  );
}
