import { useEffect, useState } from 'react';
import { api, ModelPricing } from '../api/client';
import { useToast } from '../components/Toast';
import { useI18n } from '../i18n';

interface ToolCallView {
  id: string;
  name: string;
  arguments: string;
}

interface ChatEntry {
  role: 'user' | 'assistant';
  text: string;
  imageUrl?: string;
  reasoning?: string;
  toolCalls?: ToolCallView[];
  meta?: string;
}

const SAMPLE_TOOLS_JSON = JSON.stringify(
  [
    {
      name: 'get_weather',
      description: 'Fetch current weather conditions for a city',
      parameters: {
        type: 'object',
        properties: {
          city: { type: 'string', description: 'City name, e.g. Tokyo' },
        },
        required: ['city'],
      },
    },
  ],
  null,
  2,
);

export function PlaygroundPage({ initialModel }: { initialModel: string }) {
  const { t, trErr } = useI18n();
  const toast = useToast();
  const [models, setModels] = useState<ModelPricing[]>([]);
  const [model, setModel] = useState(initialModel || 'claude-sonnet-4-6');
  const [temp, setTemp] = useState(0.7);
  const [maxTokens, setMaxTokens] = useState(1024);
  const [systemPrompt, setSystemPrompt] = useState(() => t('pg.defaultSystem'));
  const [imageUrl, setImageUrl] = useState('');
  const [enableTools, setEnableTools] = useState(false);
  const [toolsJson, setToolsJson] = useState(SAMPLE_TOOLS_JSON);
  const [prompt, setPrompt] = useState('');
  const [sending, setSending] = useState(false);
  const [err, setErr] = useState('');
  const [messages, setMessages] = useState<ChatEntry[]>([]);

  useEffect(() => { api.models().then((r) => setModels(r.items)).catch(() => {}); }, []);
  useEffect(() => { if (initialModel) setModel(initialModel); }, [initialModel]);

  const send = async () => {
    const clean = prompt.trim();
    if (!clean || sending) return;
    setErr('');

    let parsedTools: Array<{ name: string; description?: string; parameters?: Record<string, unknown> }> | undefined;
    if (enableTools && toolsJson.trim()) {
      try {
        const v = JSON.parse(toolsJson);
        if (!Array.isArray(v)) throw new Error('JSON array required');
        parsedTools = v;
      } catch (ex) {
        const msg = t('pg.invalidTools', { err: (ex as Error).message });
        setErr(msg);
        toast.error(msg);
        return;
      }
    }

    const attachedImg = imageUrl.trim() || undefined;
    setPrompt('');
    setMessages((m) => [...m, { role: 'user', text: clean, imageUrl: attachedImg }]);
    setSending(true);
    try {
      const res = await api.invokePlayground({
        model,
        prompt: clean,
        system_prompt: systemPrompt,
        image_url: attachedImg,
        tools: parsedTools,
        temperature: temp,
        max_tokens: maxTokens,
      });
      const msg = res.choices?.[0]?.message;
      const text = msg?.content || (msg?.tool_calls?.length ? '' : t('pg.emptyResp'));
      const reasoning = msg?.reasoning_content || undefined;
      const toolCalls = msg?.tool_calls?.map((tc) => ({
        id: tc.id,
        name: tc.function.name,
        arguments: tc.function.arguments,
      }));
      const u = res.usage;
      const meta = u
        ? `${model} · in ${u.prompt_tokens ?? 0} (cache ${u.prompt_tokens_details?.cached_tokens ?? 0}) · out ${u.completion_tokens ?? 0}`
        : model;
      setMessages((m) => [...m, { role: 'assistant', text, reasoning, toolCalls, meta }]);
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
    } finally {
      setSending(false);
    }
  };

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">{t('nav.playground')}</h1>
          <p className="page-desc">{t('pg.desc')}</p>
        </div>
        <div className="head-actions">
          <select className="select-input mono" value={model} onChange={(e) => setModel(e.target.value)}>
            {(models.length ? models.filter((m) => !m.capabilities?.includes('Embeddings')) : [{ id: 'claude-sonnet-4-6' }]).map((m) => (
              <option key={m.id} value={m.id}>{m.id}</option>
            ))}
          </select>
          <button className="btn" onClick={() => setMessages([])}>{t('common.clear')}</button>
        </div>
      </div>

      {err && <div className="err-banner">{err}</div>}

      <div className="pg-split">
        <div className="card" style={{ display: 'flex', flexDirection: 'column' }}>
          <div className="chat-stream">
            {messages.length === 0 && (
              <div style={{ color: 'var(--n-label-3)', fontSize: 13 }}>
                {t('pg.empty', { model })}
              </div>
            )}
            {messages.map((m, i) => (
              <div key={i} className={`msg-bubble ${m.role === 'user' ? 'msg-user' : 'msg-assistant'}`}>
                {m.imageUrl && (
                  <div className="mono" style={{ fontSize: 11, opacity: 0.78, marginBottom: 6, wordBreak: 'break-all' }}>
                    [image] {m.imageUrl.slice(0, 72)}{m.imageUrl.length > 72 ? '...' : ''}
                  </div>
                )}
                {m.reasoning && (
                  <details style={{ marginBottom: 8, padding: '8px 10px', borderRadius: 10, background: 'var(--n-fill-2)', border: '0.5px solid var(--n-sep)' }}>
                    <summary className="mono" style={{ cursor: 'pointer', fontSize: 11.5, fontWeight: 600, color: 'var(--n-label-2)' }}>
                      {t('pg.thinkingTrace')}
                    </summary>
                    <div className="mono" style={{ fontSize: 12, color: 'var(--n-label-2)', marginTop: 6, whiteSpace: 'pre-wrap' }}>
                      {m.reasoning}
                    </div>
                  </details>
                )}
                {m.text && <div>{m.text}</div>}
                {m.toolCalls && m.toolCalls.length > 0 && (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 6, marginTop: m.text ? 8 : 0 }}>
                    {m.toolCalls.map((tc) => (
                      <div key={tc.id} style={{ padding: '8px 10px', borderRadius: 10, background: 'var(--n-surface)', border: '0.5px solid var(--n-sep)' }}>
                        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
                          <span className="mono" style={{ fontSize: 12, fontWeight: 600 }}>fn {tc.name}()</span>
                          <span className="pill-badge b-neutral mono" style={{ fontSize: 10.5 }}>{tc.id}</span>
                        </div>
                        <pre className="mono" style={{ fontSize: 11.5, color: 'var(--n-label-2)', marginTop: 5, whiteSpace: 'pre-wrap', wordBreak: 'break-all' }}>
                          {tc.arguments}
                        </pre>
                      </div>
                    ))}
                  </div>
                )}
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
              placeholder={t('pg.placeholder')}
            />
            <button className="btn btn-primary" disabled={sending} onClick={send}>
              {sending ? t('pg.routing') : t('pg.send')}
            </button>
          </div>
        </div>

        <aside className="inspector-sheet">
          <div className="sheet-grabber" />
          <strong>{t('pg.params')}</strong>
          <div className="field">
            <label className="field-label">{t('pg.temp', { val: temp })}</label>
            <input type="range" min={0} max={1} step={0.1} value={temp} onChange={(e) => setTemp(Number(e.target.value))} />
          </div>
          <div className="field">
            <label className="field-label">{t('pg.maxTokens', { val: maxTokens })}</label>
            <input type="range" min={128} max={4096} step={128} value={maxTokens} onChange={(e) => setMaxTokens(Number(e.target.value))} />
          </div>
          <div className="field">
            <label className="field-label">{t('pg.systemPrompt')}</label>
            <input className="input" value={systemPrompt} onChange={(e) => setSystemPrompt(e.target.value)} />
          </div>
          <div className="field">
            <label className="field-label">{t('pg.visionUrl')}</label>
            <input
              className="input mono"
              value={imageUrl}
              onChange={(e) => setImageUrl(e.target.value)}
              placeholder="https://... or data:image/png;base64,..."
            />
          </div>
          <div className="setting-row" style={{ padding: '6px 0' }}>
            <div>
              <strong style={{ fontSize: 13 }}>{t('pg.toolsTitle')}</strong>
              <div style={{ fontSize: 11.5, color: 'var(--n-label-3)' }}>{t('pg.toolsSub')}</div>
            </div>
            <button
              type="button"
              className={`ios-switch ${enableTools ? 'on' : ''}`}
              aria-label={t('pg.toolsTitle')}
              onClick={() => setEnableTools((v) => !v)}
            />
          </div>
          {enableTools && (
            <div className="field">
              <label className="field-label">{t('pg.toolsJson')}</label>
              <textarea
                className="input mono"
                style={{ height: 150, padding: 10, resize: 'vertical', lineHeight: 1.45, fontSize: 11.5 }}
                value={toolsJson}
                onChange={(e) => setToolsJson(e.target.value)}
              />
            </div>
          )}
        </aside>
      </div>
    </>
  );
}
