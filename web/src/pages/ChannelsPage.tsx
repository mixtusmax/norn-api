import { FormEvent, useEffect, useMemo, useState } from 'react';
import { api, Channel, ProviderCategory, ProviderPreset } from '../api/client';

export function ChannelsPage({ initialProviderId = '' }: { initialProviderId?: string }) {
  const [items, setItems] = useState<Channel[]>([]);
  const [providers, setProviders] = useState<ProviderPreset[]>([]);
  const [categories, setCategories] = useState<ProviderCategory[]>([]);

  const [formMode, setFormMode] = useState<'none' | 'create' | 'edit'>('none');
  const [editId, setEditId] = useState('');
  const [selectedPreset, setSelectedPreset] = useState<ProviderPreset | null>(null);
  const [provCat, setProvCat] = useState('all');
  const [provSearch, setProvSearch] = useState('');

  const [filterStatus, setFilterStatus] = useState<'all' | 'healthy' | 'degraded' | 'disabled'>('all');
  const [filterQuery, setFilterQuery] = useState('');

  const [probing, setProbing] = useState<Record<string, boolean>>({});
  const [probingAll, setProbingAll] = useState(false);
  const [okMsg, setOkMsg] = useState('');
  const [err, setErr] = useState('');

  const [name, setName] = useState('');
  const [provider, setProvider] = useState('openai');
  const [protocol, setProtocol] = useState('openai_chat');
  const [baseUrl, setBaseUrl] = useState('https://api.openai.com/v1');
  const [apiKey, setApiKey] = useState('');
  const [models, setModels] = useState('gpt-5, gpt-4.1, gpt-*');
  const [groups, setGroups] = useState('enterprise, default');
  const [priority, setPriority] = useState(10);
  const [weight, setWeight] = useState(100);

  const load = () => {
    api.channels().then((r) => setItems(r.items)).catch((e) => setErr(e.message));
  };

  useEffect(() => {
    load();
    api.providers()
      .then((res) => {
        setProviders(res.items);
        setCategories(res.categories);
        if (initialProviderId) {
          const hit = res.items.find((p) => p.id === initialProviderId);
          if (hit) {
            applyPreset(hit);
            setFormMode('create');
          }
        }
      })
      .catch(() => {});
  }, [initialProviderId]);

  const applyPreset = (p: ProviderPreset) => {
    setSelectedPreset(p);
    setProvider(p.id);
    setProtocol(p.protocol);
    setBaseUrl(p.default_base_url);
    setModels(p.default_models.join(', '));
    setName(`${p.id}-primary`);
  };

  const openCreate = () => {
    setErr('');
    setOkMsg('');
    setEditId('');
    setApiKey('');
    setPriority(10);
    setWeight(100);
    setGroups('enterprise, default');
    if (providers.length > 0 && !selectedPreset) {
      applyPreset(providers[0]);
    }
    setFormMode('create');
  };

  const openEdit = (ch: Channel) => {
    setErr('');
    setOkMsg('');
    setEditId(ch.id);
    setName(ch.name);
    setProvider(ch.provider);
    setProtocol(ch.protocol);
    setBaseUrl(ch.base_url);
    setApiKey('');
    setModels(ch.models.join(', '));
    setGroups(ch.groups.join(', '));
    setPriority(ch.priority);
    setWeight(ch.weight);
    setSelectedPreset(providers.find((p) => p.id === ch.provider) || null);
    setFormMode('edit');
  };

  const submitForm = async (e: FormEvent) => {
    e.preventDefault();
    setErr('');
    setOkMsg('');
    const parsedGroups = groups.split(',').map((s) => s.trim()).filter(Boolean);
    const parsedModels = models.split(',').map((s) => s.trim()).filter(Boolean);
    try {
      if (formMode === 'create') {
        await api.createChannel({
          name,
          provider,
          protocol,
          base_url: baseUrl,
          api_key: apiKey,
          groups: parsedGroups,
          models: parsedModels,
          priority,
          weight,
        });
        setOkMsg(`Created upstream channel "${name}" (${provider}).`);
      } else {
        const existing = items.find((c) => c.id === editId);
        await api.updateChannel(editId, {
          name,
          provider,
          protocol,
          base_url: baseUrl,
          api_key: apiKey,
          groups: parsedGroups,
          models: parsedModels,
          status: existing?.status || 'healthy',
          priority,
          weight,
        });
        setOkMsg(`Updated channel "${name}".`);
      }
      setApiKey('');
      setFormMode('none');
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

  const filteredProviders = useMemo(() => {
    const q = provSearch.trim().toLowerCase();
    return providers.filter((p) => {
      if (provCat !== 'all' && p.category !== provCat) return false;
      if (!q) return true;
      return (
        p.name.toLowerCase().includes(q) ||
        (p.alias || '').toLowerCase().includes(q) ||
        p.id.toLowerCase().includes(q) ||
        p.default_models.some((m) => m.toLowerCase().includes(q))
      );
    });
  }, [providers, provCat, provSearch]);

  const filteredChannels = useMemo(() => {
    const q = filterQuery.trim().toLowerCase();
    return items.filter((c) => {
      if (filterStatus !== 'all' && c.status !== filterStatus) return false;
      if (!q) return true;
      return (
        c.name.toLowerCase().includes(q) ||
        c.provider.toLowerCase().includes(q) ||
        c.base_url.toLowerCase().includes(q) ||
        c.models.some((m) => m.toLowerCase().includes(q))
      );
    });
  }, [items, filterStatus, filterQuery]);

  const healthyCount = items.filter((c) => c.status === 'healthy').length;
  const degradedCount = items.filter((c) => c.status === 'degraded').length;
  const disabledCount = items.filter((c) => c.status === 'disabled').length;

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">All Channels &amp; Routing</h1>
          <p className="page-desc">
            Connect {providers.length || 40} curated AI providers &amp; relays with AES-256-GCM credential encryption, SSRF protection, and load-aware HRW routing.
          </p>
        </div>
        <div className="head-actions">
          <button className="btn" disabled={probingAll} onClick={probeAll}>
            {probingAll ? 'Probing All...' : 'Probe All'}
          </button>
          <button className="btn btn-primary" onClick={() => (formMode === 'none' ? openCreate() : setFormMode('none'))}>
            {formMode === 'none' ? '+ Add Channel' : 'Close Form'}
          </button>
        </div>
      </div>

      <div className="kpi-grid">
        <div className="kpi-card">
          <span className="kpi-label">Configured Channels</span>
          <span className="kpi-val">{items.length}</span>
          <span className="kpi-sub">O(1) compiled route index</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">Healthy Upstreams</span>
          <span className="kpi-val" style={{ color: 'var(--n-green)' }}>{healthyCount}</span>
          <span className="kpi-sub">{degradedCount} degraded · {disabledCount} disabled</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">Supported Providers</span>
          <span className="kpi-val">{providers.length || 40}</span>
          <span className="kpi-sub">Global · China · Cloud · Relays · Local</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">Native Protocols</span>
          <span className="kpi-val">4</span>
          <span className="kpi-sub">Chat · Responses · Messages · Gemini</span>
        </div>
      </div>

      {err && <div className="err-banner">{err}</div>}
      {okMsg && <div className="ok-banner">{okMsg}</div>}

      {formMode !== 'none' && (
        <form onSubmit={submitForm} className="card card-body" style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}>
            <strong>{formMode === 'create' ? '1. Pick an Upstream Provider Preset (40 Supported)' : `Edit Channel: ${name}`}</strong>
            {selectedPreset && (
              <span className="pill-badge b-ok mono">Selected: {selectedPreset.name} ({selectedPreset.protocol})</span>
            )}
          </div>

          {formMode === 'create' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div className="plaza-toolbar">
                <input
                  className="input plaza-search"
                  value={provSearch}
                  onChange={(e) => setProvSearch(e.target.value)}
                  placeholder="Quick search provider (OpenAI, Anthropic, DeepSeek, Qwen, GLM, Kimi, Azure, Ollama...)"
                />
                <div className="vendor-rail">
                  {categories.map((c) => (
                    <button type="button" key={c.id} className={`vendor-pill ${provCat === c.id ? 'active' : ''}`} onClick={() => setProvCat(c.id)}>
                      {c.label}
                    </button>
                  ))}
                </div>
              </div>
              <div className="provider-grid" style={{ maxHeight: 280, overflowY: 'auto', padding: 2 }}>
                {filteredProviders.map((p) => (
                  <button
                    type="button"
                    key={p.id}
                    className={`provider-card ${selectedPreset?.id === p.id ? 'selected' : ''}`}
                    onClick={() => applyPreset(p)}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
                      <div style={{ display: 'flex', alignItems: 'center', gap: 7, minWidth: 0 }}>
                        <span className="provider-dot" style={{ background: p.accent }} />
                        <strong style={{ fontSize: 12.5, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{p.name}</strong>
                      </div>
                      <span className="mono" style={{ fontSize: 10, color: 'var(--n-label-3)' }}>{p.protocol.split('_')[0]}</span>
                    </div>
                    {p.alias && <span style={{ fontSize: 11, color: 'var(--n-label-3)' }}>{p.alias}</span>}
                    <span className="mono" style={{ fontSize: 10.5, color: 'var(--n-label-2)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                      {p.default_base_url}
                    </span>
                  </button>
                ))}
              </div>
            </div>
          )}

          {selectedPreset && (
            <div style={{ padding: '10px 14px', borderRadius: 12, background: 'var(--n-fill-2)', border: '0.5px solid var(--n-sep)', fontSize: 12.5, display: 'flex', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}>
              <span>
                <strong>{selectedPreset.name}</strong>: {selectedPreset.description}
              </span>
              <span className="mono" style={{ fontSize: 11.5, color: 'var(--n-label-3)' }}>
                Auth: {selectedPreset.auth_header}
                {selectedPreset.requires_private_cidr ? ' · Requires NORN_ALLOW_PRIVATE_UPSTREAMS' : ''}
              </span>
            </div>
          )}

          <strong>{formMode === 'create' ? '2. Channel Credentials & Routing Rules' : 'Channel Configuration'}</strong>
          <div className="form-grid">
            <div className="field">
              <label className="field-label">Channel Name</label>
              <input className="input" required value={name} onChange={(e) => setName(e.target.value)} placeholder="deepseek-primary" />
            </div>
            <div className="field">
              <label className="field-label">Provider ID &amp; Native Protocol</label>
              <div style={{ display: 'flex', gap: 8 }}>
                <input className="input mono" required value={provider} onChange={(e) => setProvider(e.target.value)} style={{ width: '44%' }} placeholder="deepseek" />
                <select className="select-input" value={protocol} onChange={(e) => setProtocol(e.target.value)} style={{ width: '56%' }}>
                  <option value="openai_chat">OpenAI Chat (/chat/completions)</option>
                  <option value="openai_responses">OpenAI Responses (/responses)</option>
                  <option value="anthropic_messages">Anthropic Messages (/messages)</option>
                  <option value="gemini_native">Gemini Native (/v1beta/models/*)</option>
                </select>
              </div>
            </div>
            <div className="field">
              <label className="field-label">Base URL</label>
              <input className="input mono" required value={baseUrl} onChange={(e) => setBaseUrl(e.target.value)} />
            </div>
            <div className="field">
              <label className="field-label">
                {formMode === 'create' ? 'Upstream API Key (AES-256-GCM encrypted)' : 'New API Key (leave blank to preserve existing)'}
              </label>
              <input className="input mono" type="password" required={formMode === 'create'} value={apiKey} onChange={(e) => setApiKey(e.target.value)} placeholder={formMode === 'edit' ? '•••••••• (unchanged)' : 'sk-...'} />
            </div>
            <div className="field">
              <label className="field-label">Model Patterns (comma-separated, supports *)</label>
              <input className="input mono" value={models} onChange={(e) => setModels(e.target.value)} />
            </div>
            <div className="field">
              <label className="field-label">Tenant Groups</label>
              <input className="input mono" value={groups} onChange={(e) => setGroups(e.target.value)} />
            </div>
            <div className="field">
              <label className="field-label">Priority (higher routes first)</label>
              <input className="input mono" type="number" value={priority} onChange={(e) => setPriority(Number(e.target.value))} />
            </div>
            <div className="field">
              <label className="field-label">Weight (HRW traffic share)</label>
              <input className="input mono" type="number" min={1} value={weight} onChange={(e) => setWeight(Number(e.target.value))} />
            </div>
          </div>
          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
            <button type="button" className="btn" onClick={() => setFormMode('none')}>Cancel</button>
            <button className="btn btn-primary" type="submit">{formMode === 'create' ? 'Save Channel' : 'Update Channel'}</button>
          </div>
        </form>
      )}

      <div className="plaza-toolbar">
        <input
          className="input plaza-search"
          value={filterQuery}
          onChange={(e) => setFilterQuery(e.target.value)}
          placeholder="Filter configured channels by name, provider, model..."
        />
        <div className="segmented">
          {(['all', 'healthy', 'degraded', 'disabled'] as const).map((st) => (
            <button key={st} className={`seg-btn ${filterStatus === st ? 'active' : ''}`} onClick={() => setFilterStatus(st)}>
              {st === 'all' ? `All (${items.length})` : st.charAt(0).toUpperCase() + st.slice(1)}
            </button>
          ))}
        </div>
      </div>

      <div className="card">
        <table className="data-table">
          <thead><tr><th>Channel</th><th>Provider</th><th>Key</th><th>Models</th><th>Status</th><th>P / W</th><th>TTFT</th><th>Actions</th></tr></thead>
          <tbody>
            {filteredChannels.length === 0 ? (
              <tr>
                <td colSpan={8} style={{ textAlign: 'center', padding: '32px 16px', color: 'var(--n-label-2)' }}>
                  No upstream channels configured yet. Click <strong>+ Add Channel</strong> to pick from 40 built-in provider presets.
                </td>
              </tr>
            ) : (
              filteredChannels.map((r) => (
                <tr key={r.id}>
                  <td style={{ maxWidth: 210 }}>
                    <div style={{ fontWeight: 600 }}>{r.name}</div>
                    <div className="mono" style={{ fontSize: 11, color: 'var(--n-label-3)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{r.base_url}</div>
                  </td>
                  <td style={{ whiteSpace: 'nowrap' }}>
                    <span className="pill-badge b-neutral mono">{r.provider}</span>
                    <div className="mono" style={{ fontSize: 10.5, color: 'var(--n-label-3)', marginTop: 3 }}>{r.protocol.replace('_messages', '').replace('_native', '')}</div>
                  </td>
                  <td className="mono" style={{ fontSize: 12, color: 'var(--n-label-2)', whiteSpace: 'nowrap' }}>{r.key_hint}</td>
                  <td className="mono" style={{ fontSize: 12, maxWidth: 168, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={r.models.join(', ')}>{r.models.join(', ')}</td>
                  <td style={{ whiteSpace: 'nowrap' }}><span className={`pill-badge ${r.status === 'healthy' ? 'b-ok' : r.status === 'degraded' ? 'b-warn' : 'b-neutral'}`}>{r.status_detail}</span></td>
                  <td className="mono" style={{ whiteSpace: 'nowrap', fontSize: 12 }}>P{r.priority} · W{r.weight}</td>
                  <td className="mono" style={{ whiteSpace: 'nowrap', fontSize: 12 }}>{r.median_ttft_ms} ms</td>
                  <td style={{ whiteSpace: 'nowrap' }}>
                    <div style={{ display: 'inline-flex', gap: 5 }}>
                      <button className="btn btn-sm" disabled={probing[r.id]} onClick={() => probe(r.id)}>{probing[r.id] ? '...' : 'Test'}</button>
                      <button className="btn btn-sm" onClick={() => openEdit(r)}>Edit</button>
                      <button className="btn btn-sm" onClick={() => toggleDisable(r)}>{r.status === 'disabled' ? 'Enable' : 'Disable'}</button>
                      <button className="btn btn-sm" onClick={async () => { await api.deleteChannel(r.id); load(); }}>Delete</button>
                    </div>
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>
    </>
  );
}
