import { FormEvent, useEffect, useMemo, useState } from 'react';
import { api, Channel, ProviderCategory, ProviderPreset } from '../api/client';
import { useToast } from '../components/Toast';
import { MessageKey, useI18n } from '../i18n';

const CAT_KEYS: Record<string, MessageKey> = {
  all: 'cat.all',
  global: 'cat.global',
  china: 'cat.china',
  cloud: 'cat.cloud',
  inference: 'cat.inference',
  coding_relay: 'cat.coding_relay',
  self_hosted: 'cat.self_hosted',
};

export function ChannelsPage({ initialProviderId = '' }: { initialProviderId?: string }) {
  const { t, trErr } = useI18n();
  const toast = useToast();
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

  const catLabel = (id: string, fallback: string) => (CAT_KEYS[id] ? t(CAT_KEYS[id]) : fallback);
  const statusLabel = (st: string, detail?: string) => {
    const low = (detail || st || '').toLowerCase();
    if (low === 'healthy') return t('common.healthy');
    if (low === 'degraded') return t('common.degraded');
    if (low === 'disabled') return t('common.disabled');
    return detail || st;
  };

  const load = () => {
    api.channels().then((r) => setItems(r.items)).catch((e) => setErr(trErr(e.message)));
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
        const msg = t('channels.toastCreated', { name, provider });
        setOkMsg(msg);
        toast.success(msg);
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
        const msg = t('channels.toastUpdated', { name });
        setOkMsg(msg);
        toast.success(msg);
      }
      setApiKey('');
      setFormMode('none');
      load();
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
    }
  };

  const probe = async (id: string) => {
    setProbing((p) => ({ ...p, [id]: true }));
    try {
      const updated = await api.probeChannel(id);
      setItems((prev) => prev.map((c) => (c.id === id ? updated : c)));
      toast.info(
        t('channels.toastProbedOne', {
          name: updated.name,
          status: statusLabel(updated.status, updated.status_detail),
          ttft: updated.median_ttft_ms,
        }),
      );
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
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
      const msg = t('channels.toastProbedAll', { count: res.probed });
      setOkMsg(msg);
      toast.success(msg);
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
    } finally {
      setProbingAll(false);
    }
  };

  const toggleDisable = async (ch: Channel) => {
    try {
      const nextStatus = ch.status === 'disabled' ? 'healthy' : 'disabled';
      await api.updateChannel(ch.id, { ...ch, status: nextStatus, api_key: '' });
      toast.info(t('channels.toastUpdated', { name: ch.name }));
      load();
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
    }
  };

  const removeChannel = async (ch: Channel) => {
    try {
      await api.deleteChannel(ch.id);
      toast.info(t('channels.toastDeleted', { name: ch.name }));
      load();
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
    }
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
          <h1 className="page-title">{t('nav.channelsTitle')}</h1>
          <p className="page-desc">{t('channels.desc', { count: providers.length || 40 })}</p>
        </div>
        <div className="head-actions">
          <button className="btn" disabled={probingAll} onClick={probeAll}>
            {probingAll ? t('channels.probingAll') : t('channels.probeAll')}
          </button>
          <button className="btn btn-primary" onClick={() => (formMode === 'none' ? openCreate() : setFormMode('none'))}>
            {formMode === 'none' ? t('channels.addChannel') : t('common.closeForm')}
          </button>
        </div>
      </div>

      <div className="kpi-grid">
        <div className="kpi-card">
          <span className="kpi-label">{t('channels.kpiConfigured')}</span>
          <span className="kpi-val">{items.length}</span>
          <span className="kpi-sub">{t('channels.kpiConfiguredSub')}</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">{t('channels.kpiHealthy')}</span>
          <span className="kpi-val" style={{ color: 'var(--n-green)' }}>{healthyCount}</span>
          <span className="kpi-sub">{t('channels.kpiHealthySub', { degraded: degradedCount, disabled: disabledCount })}</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">{t('channels.kpiProviders')}</span>
          <span className="kpi-val">{providers.length || 40}</span>
          <span className="kpi-sub">{t('plaza.kpiProvidersSub')}</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">{t('channels.kpiProtocols')}</span>
          <span className="kpi-val">4</span>
          <span className="kpi-sub">Chat · Responses · Messages · Gemini</span>
        </div>
      </div>

      {err && <div className="err-banner">{err}</div>}
      {okMsg && <div className="ok-banner">{okMsg}</div>}

      {formMode !== 'none' && (
        <form onSubmit={submitForm} className="card card-body" style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}>
            <strong>
              {formMode === 'create'
                ? t('channels.step1', { count: providers.length || 40 })
                : t('channels.editTitle', { name })}
            </strong>
            {selectedPreset && (
              <span className="pill-badge b-ok mono">
                {t('channels.selectedPreset', { name: selectedPreset.name, proto: selectedPreset.protocol })}
              </span>
            )}
          </div>

          {formMode === 'create' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div className="plaza-toolbar">
                <input
                  className="input plaza-search"
                  value={provSearch}
                  onChange={(e) => setProvSearch(e.target.value)}
                  placeholder={t('channels.searchPresets')}
                />
                <div className="vendor-rail">
                  {categories.map((c) => (
                    <button type="button" key={c.id} className={`vendor-pill ${provCat === c.id ? 'active' : ''}`} onClick={() => setProvCat(c.id)}>
                      {catLabel(c.id, c.label)}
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
                {t('channels.authPrefix')}: {selectedPreset.auth_header}
                {selectedPreset.requires_private_cidr ? ` · ${t('channels.privateCidrNote')}` : ''}
              </span>
            </div>
          )}

          <strong>{formMode === 'create' ? t('channels.step2') : t('channels.configTitle')}</strong>
          <div className="form-grid">
            <div className="field">
              <label className="field-label">{t('channels.name')}</label>
              <input className="input" required value={name} onChange={(e) => setName(e.target.value)} placeholder="deepseek-primary" />
            </div>
            <div className="field">
              <label className="field-label">{t('channels.providerProto')}</label>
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
              <label className="field-label">{t('channels.baseUrl')}</label>
              <input className="input mono" required value={baseUrl} onChange={(e) => setBaseUrl(e.target.value)} />
            </div>
            <div className="field">
              <label className="field-label">
                {formMode === 'create' ? t('channels.apiKeyCreate') : t('channels.apiKeyEdit')}
              </label>
              <input
                className="input mono"
                type="password"
                required={formMode === 'create'}
                value={apiKey}
                onChange={(e) => setApiKey(e.target.value)}
                placeholder={formMode === 'edit' ? t('channels.apiKeyUnchanged') : 'sk-...'}
              />
            </div>
            <div className="field">
              <label className="field-label">{t('channels.modelPatterns')}</label>
              <input className="input mono" value={models} onChange={(e) => setModels(e.target.value)} />
            </div>
            <div className="field">
              <label className="field-label">{t('channels.tenantGroups')}</label>
              <input className="input mono" value={groups} onChange={(e) => setGroups(e.target.value)} />
            </div>
            <div className="field">
              <label className="field-label">{t('channels.priority')}</label>
              <input className="input mono" type="number" value={priority} onChange={(e) => setPriority(Number(e.target.value))} />
            </div>
            <div className="field">
              <label className="field-label">{t('channels.weight')}</label>
              <input className="input mono" type="number" min={1} value={weight} onChange={(e) => setWeight(Number(e.target.value))} />
            </div>
          </div>
          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
            <button type="button" className="btn" onClick={() => setFormMode('none')}>{t('common.cancel')}</button>
            <button className="btn btn-primary" type="submit">{formMode === 'create' ? t('channels.saveChannel') : t('channels.updateChannel')}</button>
          </div>
        </form>
      )}

      <div className="plaza-toolbar">
        <input
          className="input plaza-search"
          value={filterQuery}
          onChange={(e) => setFilterQuery(e.target.value)}
          placeholder={t('channels.filterPlaceholder')}
        />
        <div className="segmented">
          {(['all', 'healthy', 'degraded', 'disabled'] as const).map((st) => (
            <button key={st} className={`seg-btn ${filterStatus === st ? 'active' : ''}`} onClick={() => setFilterStatus(st)}>
              {st === 'all' ? `${t('common.all')} (${items.length})` : statusLabel(st)}
            </button>
          ))}
        </div>
      </div>

      <div className="card">
        <table className="data-table channels-table">
          <thead>
            <tr>
              <th>{t('common.channel')}</th>
              <th>{t('common.provider')}</th>
              <th>{t('channels.keyCol')}</th>
              <th>{t('common.models')}</th>
              <th>{t('common.status')}</th>
              <th>P / W</th>
              <th>TTFT</th>
              <th>{t('common.actions')}</th>
            </tr>
          </thead>
          <tbody>
            {filteredChannels.length === 0 ? (
              <tr>
                <td colSpan={8} style={{ textAlign: 'center', padding: '32px 16px', color: 'var(--n-label-2)' }}>
                  {t('channels.empty')}
                </td>
              </tr>
            ) : (
              filteredChannels.map((r) => (
                <tr key={r.id}>
                  <td style={{ maxWidth: 176 }}>
                    <div style={{ fontWeight: 600 }}>{r.name}</div>
                    <div className="mono" style={{ fontSize: 11, color: 'var(--n-label-3)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{r.base_url}</div>
                  </td>
                  <td style={{ whiteSpace: 'nowrap' }}>
                    <span className="pill-badge b-neutral mono">{r.provider}</span>
                    <div className="mono" style={{ fontSize: 10.5, color: 'var(--n-label-3)', marginTop: 3 }}>{r.protocol.replace('_messages', '').replace('_native', '')}</div>
                  </td>
                  <td className="mono" style={{ fontSize: 11.5, color: 'var(--n-label-2)', whiteSpace: 'nowrap' }}>{r.key_hint}</td>
                  <td className="mono" style={{ fontSize: 11.5, maxWidth: 132, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={r.models.join(', ')}>{r.models.join(', ')}</td>
                  <td style={{ whiteSpace: 'nowrap' }}>
                    <span className={`pill-badge ${r.status === 'healthy' ? 'b-ok' : r.status === 'degraded' ? 'b-warn' : 'b-neutral'}`}>
                      {statusLabel(r.status, r.status_detail)}
                    </span>
                  </td>
                  <td className="mono" style={{ whiteSpace: 'nowrap', fontSize: 12 }}>P{r.priority} · W{r.weight}</td>
                  <td className="mono" style={{ whiteSpace: 'nowrap', fontSize: 12 }}>{r.median_ttft_ms} ms</td>
                  <td style={{ whiteSpace: 'nowrap' }}>
                    <div style={{ display: 'inline-flex', gap: 5 }}>
                      <button className="btn btn-sm" disabled={probing[r.id]} onClick={() => probe(r.id)}>{probing[r.id] ? '...' : t('common.test')}</button>
                      <button className="btn btn-sm" onClick={() => openEdit(r)}>{t('common.edit')}</button>
                      <button className="btn btn-sm" onClick={() => toggleDisable(r)}>{r.status === 'disabled' ? t('common.enable') : t('common.disable')}</button>
                      <button className="btn btn-sm" onClick={() => removeChannel(r)}>{t('common.delete')}</button>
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
