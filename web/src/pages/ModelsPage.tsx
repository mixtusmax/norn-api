import { FormEvent, useEffect, useMemo, useState } from 'react';
import { api, PlazaModelItem, PlazaResponse, ProviderPreset } from '../api/client';
import { NornMark } from '../components/Atmosphere';
import { ScreenId } from '../components/Shell';

const CAPABILITY_FILTERS = ['All', 'Reasoning', 'Vision', 'Tools', 'Coding', 'Cache', 'Embeddings', 'Search'];

const VENDOR_ACCENTS: Record<string, string> = {
  Anthropic: '#d97757',
  OpenAI: '#10a37f',
  Google: '#4285f4',
  DeepSeek: '#4d6bfe',
  xAI: '#71717a',
  Alibaba: '#6366f1',
  ByteDance: '#3b82f6',
  Zhipu: '#2563eb',
  Moonshot: '#0ea5e9',
  MiniMax: '#ec4899',
  Mistral: '#f97316',
  Perplexity: '#22b8cf',
  Meta: '#0284c7',
  Cohere: '#14b8a6',
  Jina: '#06b6d4',
};

function parseContextTokens(ctx: string): number {
  const s = ctx.trim().toUpperCase();
  const num = parseFloat(s) || 0;
  if (s.endsWith('M')) return num * 1_000_000;
  if (s.endsWith('K')) return num * 1_000;
  return num;
}

function vendorMonogram(vendor: string): string {
  const clean = vendor.replace(/[^A-Za-z0-9]/g, '');
  if (!clean) return 'AI';
  return clean.slice(0, 2).toUpperCase();
}

function formatPrice(usd: number): string {
  if (usd <= 0) return '$0.00';
  if (usd < 0.1) return `$${usd.toFixed(3)}`;
  return `$${usd.toFixed(2)}`;
}

function shortProtocolLabel(proto: string): string {
  switch (proto) {
    case 'openai_chat':
      return 'OpenAI';
    case 'openai_responses':
      return 'Responses';
    case 'anthropic_messages':
      return 'Anthropic';
    case 'gemini_native':
      return 'Gemini';
    default:
      return proto;
  }
}

function buildQuickstartCurl(origin: string, m: PlazaModelItem): string {
  const base = origin || 'http://localhost:3080';
  if (m.capabilities.includes('Embeddings')) {
    return `curl ${base}/v1/embeddings \\\n  -H "Authorization: Bearer sk-norn-••••" \\\n  -H "Content-Type: application/json" \\\n  -d '{"model":"${m.id}","input":"Norn API vector search"}'`;
  }
  if (m.protocols.some((p) => p.toLowerCase().includes('anthropic'))) {
    return `curl ${base}/v1/messages \\\n  -H "x-api-key: sk-norn-••••" \\\n  -H "anthropic-version: 2023-06-01" \\\n  -H "Content-Type: application/json" \\\n  -d '{"model":"${m.id}","max_tokens":1024,"messages":[{"role":"user","content":"Hello"}]}'`;
  }
  if (m.protocols.some((p) => p.toLowerCase().includes('gemini'))) {
    return `curl ${base}/v1beta/models/${m.id}:generateContent \\\n  -H "x-goog-api-key: sk-norn-••••" \\\n  -H "Content-Type: application/json" \\\n  -d '{"contents":[{"parts":[{"text":"Hello"}]}]}'`;
  }
  return `curl ${base}/v1/chat/completions \\\n  -H "Authorization: Bearer sk-norn-••••" \\\n  -H "Content-Type: application/json" \\\n  -d '{"model":"${m.id}","stream":true,"messages":[{"role":"user","content":"Hello"}]}'`;
}

export function ModelsPage({
  isAdmin,
  publicView = false,
  authenticated = true,
  onTryModel,
  onConfigureProvider,
  onNav,
  onToggleMode,
}: {
  isAdmin: boolean;
  publicView?: boolean;
  authenticated?: boolean;
  onTryModel: (id: string) => void;
  onConfigureProvider?: (providerId: string) => void;
  onNav?: (s: ScreenId) => void;
  onToggleMode?: () => void;
}) {
  const [plaza, setPlaza] = useState<PlazaResponse | null>(null);
  const [tab, setTab] = useState<'models' | 'providers'>('models');
  const [viewMode, setViewMode] = useState<'cards' | 'table'>('cards');
  const [search, setSearch] = useState('');
  const [vendor, setVendor] = useState('All');
  const [cap, setCap] = useState('All');
  const [sortBy, setSortBy] = useState<'default' | 'in_asc' | 'out_asc' | 'ctx_desc' | 'name'>('default');
  const [groupId, setGroupId] = useState('default');
  const [onlyRouted, setOnlyRouted] = useState(false);
  const [provCat, setProvCat] = useState('all');
  const [provSearch, setProvSearch] = useState('');
  const [selId, setSelId] = useState('');
  const [copiedKey, setCopiedKey] = useState('');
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
    api.plaza()
      .then((res) => {
        setPlaza(res);
        setSelId((prev) => {
          if (prev && res.models.some((m) => m.id === prev)) return prev;
          return res.models.find((m) => m.routed)?.id || res.models[0]?.id || '';
        });
      })
      .catch((e) => setErr(e.message));
  };
  useEffect(() => { load(); }, []);

  const models = plaza?.models || [];
  const vendors = plaza?.vendors || [];
  const groups = plaza?.groups || [
    { id: 'default', label: 'Standard (1.0×)', multiplier: 1.0 },
    { id: 'enterprise', label: 'Enterprise (0.85×)', multiplier: 0.85 },
  ];
  const activeMult = groups.find((g) => g.id === groupId)?.multiplier ?? 1.0;

  const filteredModels = useMemo(() => {
    const q = search.trim().toLowerCase();
    const list = models.filter((m) => {
      if (vendor !== 'All' && m.provider !== vendor) return false;
      if (cap !== 'All' && !m.capabilities.includes(cap)) return false;
      if (onlyRouted && !m.routed) return false;
      if (!q) return true;
      return (
        m.id.toLowerCase().includes(q) ||
        m.provider.toLowerCase().includes(q) ||
        m.capabilities.some((c) => c.toLowerCase().includes(q)) ||
        m.protocols.some((p) => p.toLowerCase().includes(q))
      );
    });
    const out = [...list];
    switch (sortBy) {
      case 'in_asc':
        out.sort((a, b) => a.input_per_1m_usd - b.input_per_1m_usd);
        break;
      case 'out_asc':
        out.sort((a, b) => a.output_per_1m_usd - b.output_per_1m_usd);
        break;
      case 'ctx_desc':
        out.sort((a, b) => parseContextTokens(b.context_window) - parseContextTokens(a.context_window));
        break;
      case 'name':
        out.sort((a, b) => a.id.localeCompare(b.id));
        break;
      default:
        out.sort((a, b) => Number(b.routed) - Number(a.routed));
    }
    return out;
  }, [models, vendor, cap, onlyRouted, search, sortBy]);

  const filteredProviders = useMemo(() => {
    const q = provSearch.trim().toLowerCase();
    return (plaza?.providers || []).filter((p) => {
      if (provCat !== 'all' && p.category !== provCat) return false;
      if (!q) return true;
      return (
        p.name.toLowerCase().includes(q) ||
        (p.alias || '').toLowerCase().includes(q) ||
        p.id.toLowerCase().includes(q) ||
        p.description.toLowerCase().includes(q) ||
        p.default_models.some((m) => m.toLowerCase().includes(q))
      );
    });
  }, [plaza, provCat, provSearch]);

  const sel = filteredModels.find((m) => m.id === selId) || filteredModels[0];
  const cacheCapableCount = models.filter((m) => m.cache_read_per_1m_usd > 0).length;

  const copyText = (key: string, text: string) => {
    navigator.clipboard?.writeText(text).catch(() => {});
    setCopiedKey(key);
    window.setTimeout(() => setCopiedKey((cur) => (cur === key ? '' : cur)), 1600);
  };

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

  const openEdit = (m: PlazaModelItem) => {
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
        setOkMsg(`Added model ${created.id} to Model Plaza.`);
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

  const renderProviderCard = (p: ProviderPreset) => (
    <div key={p.id} className="provider-card" style={{ cursor: isAdmin && onConfigureProvider ? 'pointer' : 'default' }}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
          <span className="provider-dot" style={{ background: p.accent }} />
          <strong style={{ fontSize: 13.5, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{p.name}</strong>
        </div>
        <span className="pill-badge b-neutral mono" style={{ fontSize: 10.5 }}>{shortProtocolLabel(p.protocol)}</span>
      </div>
      {p.alias && <div style={{ fontSize: 11.5, color: 'var(--n-label-3)' }}>{p.alias}</div>}
      <div style={{ fontSize: 12, color: 'var(--n-label-2)', lineHeight: 1.45 }}>{p.description}</div>
      <div className="mono" style={{ fontSize: 11, color: 'var(--n-label-3)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
        {p.default_base_url}
      </div>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, marginTop: 'auto', paddingTop: 4 }}>
        <span className="mono" style={{ fontSize: 11, color: 'var(--n-label-3)' }}>{p.default_models.slice(0, 2).join(', ')}</span>
        {isAdmin && onConfigureProvider && (
          <button className="btn btn-sm" onClick={() => onConfigureProvider(p.id)}>Connect →</button>
        )}
      </div>
    </div>
  );

  const body = (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">Model Plaza & Channels</h1>
          <p className="page-desc">
            Explore {models.length} flagship models across {vendors.length} vendors &amp; {plaza?.providers.length || 40} supported upstream channels with live micro-USD pricing.
          </p>
        </div>
        <div className="head-actions">
          <div className="segmented">
            <button className={`seg-btn ${tab === 'models' ? 'active' : ''}`} onClick={() => setTab('models')}>
              Model Plaza ({models.length})
            </button>
            <button className={`seg-btn ${tab === 'providers' ? 'active' : ''}`} onClick={() => setTab('providers')}>
              All Channels ({plaza?.providers.length || 40})
            </button>
          </div>
          {isAdmin && tab === 'models' && (
            <button className="btn btn-primary" onClick={() => (showForm === 'none' ? openCreate() : setShowForm('none'))}>
              {showForm === 'none' ? '+ Add Model' : 'Cancel'}
            </button>
          )}
        </div>
      </div>

      <div className="kpi-grid">
        <div className="kpi-card">
          <span className="kpi-label">Catalog Models</span>
          <span className="kpi-val">{models.length}</span>
          <span className="kpi-sub">Across {vendors.length} AI vendors</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">Live Routed Models</span>
          <span className="kpi-val" style={{ color: (plaza?.routed_total || 0) > 0 ? 'var(--n-green)' : undefined }}>
            {plaza?.routed_total || 0}
          </span>
          <span className="kpi-sub">Backed by healthy channels</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">Supported Channels</span>
          <span className="kpi-val">{plaza?.providers.length || 40}</span>
          <span className="kpi-sub">Global · China · Cloud · Local</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">Prompt-Cache Billing</span>
          <span className="kpi-val">{cacheCapableCount}</span>
          <span className="kpi-sub">Up to 90% cache-read savings</span>
        </div>
      </div>

      {err && <div className="err-banner">{err}</div>}
      {okMsg && <div className="ok-banner">{okMsg}</div>}

      {isAdmin && showForm !== 'none' && tab === 'models' && (
        <form onSubmit={submitForm} className="card card-body" style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <strong>{showForm === 'create' ? 'Add Custom Model & Pricing' : `Edit Pricing: ${mId}`}</strong>
          <div className="form-grid">
            <div className="field">
              <label className="field-label">Model ID</label>
              <input className="input mono" required disabled={showForm === 'edit'} value={mId} onChange={(e) => setMId(e.target.value)} placeholder="qwen3-coder-32b" />
            </div>
            <div className="field">
              <label className="field-label">Vendor / Provider</label>
              <input className="input" required value={mProv} onChange={(e) => setMProv(e.target.value)} placeholder="Alibaba / DeepSeek / Custom" />
            </div>
            <div className="field">
              <label className="field-label">Input / Output ($ per 1M tokens)</label>
              <div style={{ display: 'flex', gap: 8 }}>
                <input className="input mono" type="number" step="0.001" min={0} value={mIn} onChange={(e) => setMIn(e.target.value)} style={{ width: '50%' }} placeholder="Input" />
                <input className="input mono" type="number" step="0.001" min={0} value={mOut} onChange={(e) => setMOut(e.target.value)} style={{ width: '50%' }} placeholder="Output" />
              </div>
            </div>
            <div className="field">
              <label className="field-label">Cache Read / Cache Write ($ per 1M)</label>
              <div style={{ display: 'flex', gap: 8 }}>
                <input className="input mono" type="number" step="0.001" min={0} value={mCR} onChange={(e) => setMCR(e.target.value)} style={{ width: '50%' }} placeholder="Read" />
                <input className="input mono" type="number" step="0.001" min={0} value={mCW} onChange={(e) => setMCW(e.target.value)} style={{ width: '50%' }} placeholder="Write" />
              </div>
            </div>
            <div className="field">
              <label className="field-label">Context Window</label>
              <input className="input mono" value={mCtx} onChange={(e) => setMCtx(e.target.value)} placeholder="128K" />
            </div>
            <div className="field">
              <label className="field-label">Capabilities (comma-separated)</label>
              <input className="input" value={mCaps} onChange={(e) => setMCaps(e.target.value)} placeholder="Tools, Vision, Reasoning, Coding, Cache" />
            </div>
          </div>
          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
            <button type="button" className="btn" onClick={() => setShowForm('none')}>Cancel</button>
            <button type="submit" className="btn btn-primary">{showForm === 'create' ? 'Save Model' : 'Update Pricing'}</button>
          </div>
        </form>
      )}

      {tab === 'providers' ? (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <div className="plaza-toolbar">
            <input
              className="input plaza-search"
              value={provSearch}
              onChange={(e) => setProvSearch(e.target.value)}
              placeholder="Search 40 providers (DeepSeek, Qwen, GLM, Kimi, Ollama, Sub2API...)"
            />
            <div className="vendor-rail">
              {(plaza?.categories || []).map((c) => (
                <button key={c.id} className={`vendor-pill ${provCat === c.id ? 'active' : ''}`} onClick={() => setProvCat(c.id)}>
                  {c.label}
                </button>
              ))}
            </div>
          </div>
          <div className="provider-grid provider-grid-wide">{filteredProviders.map(renderProviderCard)}</div>
        </div>
      ) : (
        <>
          <div className="card card-body" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div className="plaza-toolbar">
              <input
                className="input plaza-search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Search model ID, vendor, reasoning, vision, embeddings..."
              />
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                <div className="segmented">
                  {groups.map((g) => (
                    <button key={g.id} className={`seg-btn ${groupId === g.id ? 'active' : ''}`} onClick={() => setGroupId(g.id)}>
                      {g.label}
                    </button>
                  ))}
                </div>
                <select className="select-input" value={sortBy} onChange={(e) => setSortBy(e.target.value as typeof sortBy)}>
                  <option value="default">Sort: Featured</option>
                  <option value="in_asc">Input Price ↑</option>
                  <option value="out_asc">Output Price ↑</option>
                  <option value="ctx_desc">Context Window ↓</option>
                  <option value="name">Model Name A–Z</option>
                </select>
                <button className={`btn btn-sm ${onlyRouted ? 'btn-primary' : ''}`} onClick={() => setOnlyRouted((v) => !v)}>
                  {onlyRouted ? '✓ Routed Only' : 'Routed Only'}
                </button>
                <div className="segmented">
                  <button className={`seg-btn ${viewMode === 'cards' ? 'active' : ''}`} onClick={() => setViewMode('cards')}>Cards</button>
                  <button className={`seg-btn ${viewMode === 'table' ? 'active' : ''}`} onClick={() => setViewMode('table')}>Table</button>
                </div>
              </div>
            </div>

            <div className="vendor-rail">
              <button className={`vendor-pill ${vendor === 'All' ? 'active' : ''}`} onClick={() => setVendor('All')}>
                <span>All Vendors</span>
                <span className="vendor-count">{models.length}</span>
              </button>
              {vendors.map((v) => (
                <button key={v.name} className={`vendor-pill ${vendor === v.name ? 'active' : ''}`} onClick={() => setVendor(v.name)}>
                  <span className="provider-dot" style={{ background: VENDOR_ACCENTS[v.name] || '#a1a1aa' }} />
                  <span>{v.name}</span>
                  <span className="vendor-count">{v.model_count}</span>
                </button>
              ))}
            </div>

            <div className="cap-chip-bar">
              {CAPABILITY_FILTERS.map((c) => (
                <button key={c} className={`cap-chip ${cap === c ? 'active' : ''}`} onClick={() => setCap(c)}>
                  {c}
                </button>
              ))}
            </div>
          </div>

          <div className="logs-split">
            {filteredModels.length === 0 ? (
              <div className="card card-body" style={{ textAlign: 'center', padding: '44px 20px', color: 'var(--n-label-2)' }}>
                No models match the current filter.{' '}
                <button className="btn btn-sm" style={{ marginLeft: 8 }} onClick={() => { setSearch(''); setVendor('All'); setCap('All'); setOnlyRouted(false); }}>
                  Reset Filters
                </button>
              </div>
            ) : viewMode === 'cards' ? (
              <div className="plaza-grid">
                {filteredModels.map((m) => {
                  const inP = m.input_per_1m_usd * activeMult;
                  const outP = m.output_per_1m_usd * activeMult;
                  const crP = m.cache_read_per_1m_usd * activeMult;
                  const accent = VENDOR_ACCENTS[m.provider] || '#94a3b8';
                  return (
                    <div key={m.id} className={`model-card ${sel?.id === m.id ? 'selected' : ''}`} onClick={() => setSelId(m.id)}>
                      <div className="model-card-top">
                        <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0 }}>
                          <div className="vendor-monogram" style={{ borderColor: accent + '55', color: accent }}>
                            {vendorMonogram(m.provider)}
                          </div>
                          <div style={{ minWidth: 0 }}>
                            <div className="mono" style={{ fontWeight: 600, fontSize: 13.5, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                              {m.id}
                            </div>
                            <div style={{ fontSize: 11.5, color: 'var(--n-label-3)' }}>
                              {m.provider} · {m.context_window}
                            </div>
                          </div>
                        </div>
                        <span className={`pill-badge ${m.routed ? 'b-ok' : 'b-neutral'}`} style={{ fontSize: 10.5 }}>
                          {m.routed ? (
                            <><span className="beacon b-dot-ok" />Live ({m.available_channels})</>
                          ) : 'Catalog'}
                        </span>
                      </div>

                      <div className="model-price-row">
                        <div className="model-price-cell">
                          <span className="model-price-lbl">Input / 1M</span>
                          <span className="model-price-val">{formatPrice(inP)}</span>
                        </div>
                        <div className="model-price-cell">
                          <span className="model-price-lbl">Cache Read</span>
                          <span className="model-price-val" style={{ color: crP > 0 ? 'var(--n-green)' : 'var(--n-label-3)' }}>
                            {crP > 0 ? formatPrice(crP) : '—'}
                          </span>
                        </div>
                        <div className="model-price-cell">
                          <span className="model-price-lbl">Output / 1M</span>
                          <span className="model-price-val">{outP > 0 ? formatPrice(outP) : '—'}</span>
                        </div>
                      </div>

                      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, flexWrap: 'wrap', marginTop: 'auto' }}>
                        <div style={{ display: 'flex', gap: 4, flexWrap: 'wrap' }}>
                          {m.capabilities.slice(0, 4).map((c) => (
                            <span key={c} className="pill-badge b-neutral" style={{ fontSize: 10.5, padding: '2px 7px' }}>{c}</span>
                          ))}
                        </div>
                        <button
                          className="btn btn-sm"
                          onClick={(e) => { e.stopPropagation(); copyText(`id:${m.id}`, m.id); }}
                        >
                          {copiedKey === `id:${m.id}` ? 'Copied ✓' : 'Copy ID'}
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            ) : (
              <div className="card">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>Model ID</th>
                      <th>Vendor</th>
                      <th>Status</th>
                      <th>Context</th>
                      <th>Input / 1M</th>
                      <th>Cache Read</th>
                      <th>Output / 1M</th>
                    </tr>
                  </thead>
                  <tbody>
                    {filteredModels.map((m) => (
                      <tr key={m.id} className={sel?.id === m.id ? 'selected' : ''} style={{ cursor: 'pointer' }} onClick={() => setSelId(m.id)}>
                        <td className="mono" style={{ fontWeight: 600 }}>{m.id}</td>
                        <td><span className="pill-badge b-neutral">{m.provider}</span></td>
                        <td>
                          <span className={`pill-badge ${m.routed ? 'b-ok' : 'b-neutral'}`}>
                            {m.routed ? `Live (${m.available_channels})` : 'Catalog'}
                          </span>
                        </td>
                        <td className="mono">{m.context_window}</td>
                        <td className="mono">{formatPrice(m.input_per_1m_usd * activeMult)}</td>
                        <td className="mono" style={{ color: m.cache_read_per_1m_usd > 0 ? 'var(--n-green)' : 'var(--n-label-3)', fontWeight: 600 }}>
                          {m.cache_read_per_1m_usd > 0 ? formatPrice(m.cache_read_per_1m_usd * activeMult) : '—'}
                        </td>
                        <td className="mono" style={{ fontWeight: 600 }}>
                          {m.output_per_1m_usd > 0 ? formatPrice(m.output_per_1m_usd * activeMult) : '—'}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}

            {sel && (
              <aside className="inspector-sheet">
                <div className="sheet-grabber" />
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
                  <strong className="mono" style={{ fontSize: 14, overflowWrap: 'anywhere' }}>{sel.id}</strong>
                  <button className="btn btn-sm" onClick={() => copyText('insp-id', sel.id)}>
                    {copiedKey === 'insp-id' ? 'Copied ✓' : 'Copy'}
                  </button>
                </div>
                <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                  <span className={`pill-badge ${sel.routed ? 'b-ok' : 'b-neutral'}`}>
                    {sel.routed ? `${sel.available_channels} healthy channel(s)` : 'Catalog (no channel yet)'}
                  </span>
                  {sel.capabilities.map((c) => <span key={c} className="pill-badge b-neutral">{c}</span>)}
                </div>
                <div className="insp-kv">
                  <span className="insp-k">Vendor</span><span className="insp-v">{sel.provider}</span>
                  <span className="insp-k">Context</span><span className="insp-v">{sel.context_window}</span>
                  <span className="insp-k">Input / 1M</span><span className="insp-v">{formatPrice(sel.input_per_1m_usd * activeMult)}</span>
                  <span className="insp-k">Output / 1M</span><span className="insp-v">{sel.output_per_1m_usd > 0 ? formatPrice(sel.output_per_1m_usd * activeMult) : '—'}</span>
                  <span className="insp-k">Cache Read</span>
                  <span className="insp-v" style={{ color: 'var(--n-green)' }}>
                    {sel.cache_read_per_1m_usd > 0
                      ? `${formatPrice(sel.cache_read_per_1m_usd * activeMult)} (${Math.round((1 - sel.cache_read_per_1m_usd / Math.max(sel.input_per_1m_usd, 0.0001)) * 100)}% off)`
                      : '—'}
                  </span>
                  <span className="insp-k">Cache Write</span><span className="insp-v">{sel.cache_write_per_1m_usd > 0 ? formatPrice(sel.cache_write_per_1m_usd * activeMult) : '—'}</span>
                  <span className="insp-k">Protocols</span><span className="insp-v">{sel.protocols.join(' · ')}</span>
                  {sel.groups.length > 0 && (
                    <>
                      <span className="insp-k">Groups</span>
                      <span className="insp-v">{sel.groups.join(', ')}</span>
                    </>
                  )}
                </div>

                <div>
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6 }}>
                    <span className="field-label" style={{ fontSize: 12 }}>Quickstart cURL</span>
                    <button
                      className="btn btn-sm"
                      onClick={() => copyText('curl', buildQuickstartCurl(plaza?.public_origin || '', sel))}
                    >
                      {copiedKey === 'curl' ? 'Copied ✓' : 'Copy cURL'}
                    </button>
                  </div>
                  <div className="snippet-box">{buildQuickstartCurl(plaza?.public_origin || '', sel)}</div>
                </div>

                {!sel.capabilities.includes('Embeddings') && (
                  <button
                    className="btn btn-primary"
                    style={{ width: '100%' }}
                    onClick={() => (authenticated ? onTryModel(sel.id) : onNav?.('auth'))}
                  >
                    {authenticated ? 'Open in Playground →' : 'Sign in to Try in Playground →'}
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
      )}
    </>
  );

  if (!publicView) {
    return body;
  }

  return (
    <div className="pub-wrap" style={{ gap: 22 }}>
      <header className="pub-islands">
        <div className="pub-island glass" style={{ cursor: 'pointer' }} onClick={() => onNav?.('landing')}>
          <NornMark />
          <span className="brand-title">Norn API</span>
        </div>

        <nav className="pub-island glass" style={{ gap: 20 }}>
          <button className="pub-link-btn" onClick={() => onNav?.('landing')}>Home</button>
          <button className="pub-link-btn active" onClick={() => onNav?.('models')}>Model Plaza</button>
          <button className="pub-link-btn" onClick={() => onNav?.(authenticated ? 'overview' : 'auth')}>Console</button>
          <button className="pub-link-btn" onClick={() => onNav?.(authenticated ? 'playground' : 'auth')}>Playground</button>
        </nav>

        <div className="pub-island glass" style={{ padding: '0 8px 0 14px', gap: 10 }}>
          {onToggleMode && (
            <button className="celestial-toggle" onClick={onToggleMode} aria-label="Toggle Day/Night">
              <span className="celestial-thumb" />
            </button>
          )}
          <button className="btn btn-primary btn-sm" onClick={() => onNav?.(authenticated ? 'overview' : 'auth')}>
            {authenticated ? 'Open Console →' : 'Sign in →'}
          </button>
        </div>
      </header>
      {body}
    </div>
  );
}
