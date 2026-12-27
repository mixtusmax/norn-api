import { useEffect, useState } from 'react';
import { api, ModelPricing } from '../api/client';

export function PlaygroundPage({ initialModel }: { initialModel: string }) {
  const [models, setModels] = useState<ModelPricing[]>([]);
  const [model, setModel] = useState(initialModel || 'claude-sonnet-4-6');
  const [temp, setTemp] = useState(0.7);
  const [maxTokens, setMaxTokens] = useState(1024);
  const [systemPrompt, setSystemPrompt] = useState('You are a concise, accurate assistant.');
  const [prompt, setPrompt] = useState('');
  const [sending, setSending] = useState(false);
  const [err, setErr] = useState('');
  const [messages, setMessages] = useState<Array<{ role: 'user' | 'assistant'; text: string; meta?: string }>>([]);

  useEffect(() => { api.models().then((r) => setModels(r.items)).catch(() => {}); }, []);
  useEffect(() => { if (initialModel) setModel(initialModel); }, [initialModel]);

  const send = async () => {
    const clean = prompt.trim();
    if (!clean || sending) return;
    setErr('');
    setPrompt('');
    setMessages((m) => [...m, { role: 'user', text: clean }]);
    setSending(true);
    try {
      const res = await api.invokePlayground({ model, prompt: clean, system_prompt: systemPrompt, temperature: temp, max_tokens: maxTokens });
      const text = res.choices?.[0]?.message?.content || '(empty response)';
      const u = res.usage;
      const meta = u ? `${model} · in ${u.prompt_tokens ?? 0} (cache ${u.prompt_tokens_details?.cached_tokens ?? 0}) · out ${u.completion_tokens ?? 0}` : model;
      setMessages((m) => [...m, { role: 'assistant', text, meta }]);
    } catch (ex) {
      setErr((ex as Error).message);
    } finally {
      setSending(false);
    }
  };

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">Playground</h1>
          <p className="page-desc">Send real prompts through configured upstream channels and record traces directly into Usage Logs.</p>
        </div>
        <div className="head-actions">
          <select className="select-input mono" value={model} onChange={(e) => setModel(e.target.value)}>
            {(models.length ? models : [{ id: 'claude-sonnet-4-6' }]).map((m) => (
              <option key={m.id} value={m.id}>{m.id}</option>
            ))}
          </select>
          <button className="btn" onClick={() => setMessages([])}>Clear</button>
        </div>
      </div>

      {err && <div className="err-banner">{err}</div>}

      <div className="pg-split">
        <div className="card" style={{ display: 'flex', flexDirection: 'column' }}>
          <div className="chat-stream">
            {messages.length === 0 && (
              <div style={{ color: 'var(--n-label-3)', fontSize: 13 }}>
                Configure at least one upstream channel for {model}, then send a prompt below to test live routing.
              </div>
            )}
            {messages.map((m, i) => (
              <div key={i} className={`msg-bubble ${m.role === 'user' ? 'msg-user' : 'msg-assistant'}`}>
                <div>{m.text}</div>
                {m.meta && <div className="mono" style={{ fontSize: 11, color: 'var(--n-label-3)', marginTop: 8 }}>{m.meta}</div>}
              </div>
            ))}
          </div>
          <div style={{ display: 'flex', gap: 10, padding: 14, borderTop: '0.5px solid var(--n-sep)', background: 'var(--n-surface-2)' }}>
            <input
              className="input"
              style={{ flex: 1 }}
              value={prompt}
              onChange={(e) => setPrompt(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && send()}
              placeholder="Send a prompt through Norn API..."
            />
            <button className="btn btn-primary" disabled={sending} onClick={send}>
              {sending ? 'Routing...' : 'Send'}
            </button>
          </div>
        </div>

        <aside className="inspector-sheet">
          <div className="sheet-grabber" />
          <strong>Parameters</strong>
          <div className="field">
            <label className="field-label">Temperature ({temp})</label>
            <input type="range" min={0} max={1} step={0.1} value={temp} onChange={(e) => setTemp(Number(e.target.value))} />
          </div>
          <div className="field">
            <label className="field-label">Max Tokens ({maxTokens})</label>
            <input type="range" min={128} max={4096} step={128} value={maxTokens} onChange={(e) => setMaxTokens(Number(e.target.value))} />
          </div>
          <div className="field">
            <label className="field-label">System Prompt</label>
            <input className="input" value={systemPrompt} onChange={(e) => setSystemPrompt(e.target.value)} />
          </div>
        </aside>
      </div>
    </>
  );
}
