import { FormEvent, useEffect, useState } from 'react';
import { api, Channel } from '../api/client';

export function ChannelsPage() {
  const [items, setItems] = useState<Channel[]>([]);
  const [showAdd, setShowAdd] = useState(false);
  const [probing, setProbing] = useState<Record<string, boolean>>({});
  const [probingAll, setProbingAll] = useState(false);
  const [okMsg, setOkMsg] = useState('');
  const [err, setErr] = useState('');

  const [name, setName] = useState('');
  const [provider, setProvider] = useState('openai');
  const [protocol, setProtocol] = useState('openai_chat');
  const [baseUrl, setBaseUrl] = useState('https://api.openai.com');
  const [apiKey, setApiKey] = useState('');
  const [models, setModels] = useState('gpt-*');
  const [groups, setGroups] = useState('enterprise, default');
  const [priority, setPriority] = useState(10);
  const [weight, setWeight] = useState(100);

  const load = () => api.channels().then((r) => setItems(r.items)).catch((e) => setErr(e.message));
  useEffect(() => { load(); }, []);

  const create = async (e: FormEvent) => {
    e.preventDefault();
    setErr('');
    try {
      await api.createChannel({
        name,
        provider,
        protocol,
        base_url: baseUrl,
        api_key: apiKey,
        groups: groups.split(',').map((s) => s.trim()).filter(Boolean),
        models: models.split(',').map((s) => s.trim()).filter(Boolean),
        priority,
        weight,
      });
      setName('');
      setApiKey('');
      setShowAdd(false);
      load();
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  const probe = async (id: string) => {
    setProbing((p) => ({ ...p, [id]: true }));
    try {
      const updated = await api.probeChannel(id);
      setItems((prev) => prev.map((c) => (c.id === id ? updated : c)));
    } catch (ex) {
      setErr((ex as Error).message);
    } finally {
      setProbing((p) => ({ ...p, [id]: false }));
    }
  };

  const probeAll = async () => {
    setErr('');
    setOkMsg('');
    setProbingAll(true);
    try {
      const res = await api.probeAllChannels();
      setItems(res.items);
      setOkMsg(`Probed ${res.probed} active channel(s).`);
    } catch (ex) {
      setErr((ex as Error).message);
    } finally {
      setProbingAll(false);
    }
  };

  const toggleDisable = async (ch: Channel) => {
    const nextStatus = ch.status === 'disabled' ? 'healthy' : 'disabled';
    await api.updateChannel(ch.id, { ...ch, status: nextStatus, api_key: '' });
    load();
  };

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">Channels & Routing</h1>
          <p className="page-desc">AES-256-GCM encrypted upstream providers with SSRF-protected live health probes.</p>
        </div>
        <div className="head-actions">
          <button className="btn" disabled={probingAll} onClick={probeAll}>
            {probingAll ? 'Probing All...' : 'Probe All'}
          </button>
          <button className="btn btn-primary" onClick={() => setShowAdd((v) => !v)}>
            {showAdd ? 'Cancel' : '+ Add Channel'}
          </button>
        </div>
      </div>

      {err && <div className="err-banner">{err}</div>}
      {okMsg && <div className="ok-banner">{okMsg}</div>}

      {showAdd && (
        <form onSubmit={create} className="card card-body" style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <strong>New Upstream Channel</strong>
          <div className="form-grid">
            <div className="field"><label className="field-label">Name</label><input className="input" required value={name} onChange={(e) => setName(e.target.value)} placeholder="openai-primary" /></div>
            <div className="field">
              <label className="field-label">Protocol</label>
              <select className="select-input" value={protocol} onChange={(e) => { setProtocol(e.target.value); setProvider(e.target.value.split('_')[0]); }}>
                <option value="openai_chat">OpenAI Chat (/v1/chat/completions)</option>
                <option value="openai_responses">OpenAI Responses (/v1/responses)</option>
                <option value="anthropic_messages">Anthropic Messages (/v1/messages)</option>
                <option value="gemini_native">Gemini Native (/v1beta/models/*)</option>
              </select>
            </div>
            <div className="field"><label className="field-label">Base URL</label><input className="input mono" required value={baseUrl} onChange={(e) => setBaseUrl(e.target.value)} /></div>
            <div className="field"><label className="field-label">Upstream API Key (stored encrypted)</label><input className="input mono" type="password" required value={apiKey} onChange={(e) => setApiKey(e.target.value)} /></div>
            <div className="field"><label className="field-label">Model Patterns (comma-separated)</label><input className="input mono" value={models} onChange={(e) => setModels(e.target.value)} /></div>
            <div className="field"><label className="field-label">Tenant Groups</label><input className="input mono" value={groups} onChange={(e) => setGroups(e.target.value)} /></div>
            <div className="field"><label className="field-label">Priority</label><input className="input mono" type="number" value={priority} onChange={(e) => setPriority(Number(e.target.value))} /></div>
            <div className="field"><label className="field-label">Weight</label><input className="input mono" type="number" min={1} value={weight} onChange={(e) => setWeight(Number(e.target.value))} /></div>
          </div>
          <div><button className="btn btn-primary" type="submit">Save Channel</button></div>
        </form>
      )}

      <div className="card">
        <table className="data-table">
          <thead><tr><th>Channel</th><th>Protocol</th><th>Key</th><th>Models</th><th>Status</th><th>P / W</th><th>TTFT</th><th>Actions</th></tr></thead>
          <tbody>
            {items.map((r) => (
              <tr key={r.id}>
                <td style={{ fontWeight: 600 }}>{r.name}</td>
                <td className="mono" style={{ fontSize: 12 }}>{r.protocol}</td>
                <td className="mono" style={{ fontSize: 12, color: 'var(--n-label-2)' }}>{r.key_hint}</td>
                <td className="mono" style={{ fontSize: 12 }}>{r.models.join(', ')}</td>
                <td><span className={`pill-badge ${r.status === 'healthy' ? 'b-ok' : r.status === 'degraded' ? 'b-warn' : 'b-neutral'}`}>{r.status_detail}</span></td>
                <td className="mono">P{r.priority} · W{r.weight}</td>
                <td className="mono">{r.median_ttft_ms} ms</td>
                <td style={{ display: 'flex', gap: 6 }}>
                  <button className="btn btn-sm" disabled={probing[r.id]} onClick={() => probe(r.id)}>{probing[r.id] ? 'Probing...' : 'Test'}</button>
                  <button className="btn btn-sm" onClick={() => toggleDisable(r)}>{r.status === 'disabled' ? 'Enable' : 'Disable'}</button>
                  <button className="btn btn-sm" onClick={async () => { await api.deleteChannel(r.id); load(); }}>Delete</button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  );
}
