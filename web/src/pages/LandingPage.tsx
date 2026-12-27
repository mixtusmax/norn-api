import { useState } from 'react';
import { NornMark } from '../components/Atmosphere';
import { ScreenId } from '../components/Shell';

const PROTOCOLS = {
  chat: {
    endpoint: 'POST /v1/chat/completions',
    req: `curl http://localhost:3080/v1/chat/completions \\\n  -H "Authorization: Bearer sk-norn-••••" \\\n  -H "Content-Type: application/json" \\\n  -d '{"model":"claude-sonnet-4-6","stream":true,"messages":[{"role":"user","content":"Audit failover"}]}'`,
  },
  responses: {
    endpoint: 'POST /v1/responses',
    req: `curl http://localhost:3080/v1/responses \\\n  -H "Authorization: Bearer sk-norn-••••" \\\n  -d '{"model":"gpt-5.2-codex","input":"Generate migration SQL"}'`,
  },
  messages: {
    endpoint: 'POST /v1/messages',
    req: `curl http://localhost:3080/v1/messages \\\n  -H "x-api-key: sk-norn-••••" \\\n  -H "anthropic-version: 2023-06-01" \\\n  -d '{"model":"claude-opus-4-6","max_tokens":1024,"messages":[{"role":"user","content":"Review diff"}]}'`,
  },
  gemini: {
    endpoint: 'POST /v1beta/models/gemini-2.5-pro:generateContent',
    req: `curl http://localhost:3080/v1beta/models/gemini-2.5-pro:generateContent \\\n  -H "x-goog-api-key: sk-norn-••••" \\\n  -d '{"contents":[{"parts":[{"text":"Summarize telemetry"}]}]}'`,
  },
};

export function LandingPage({
  authenticated,
  onEnterConsole,
  onNav,
  onToggleMode,
}: {
  authenticated: boolean;
  onEnterConsole: () => void;
  onNav: (s: ScreenId) => void;
  onToggleMode: () => void;
}) {
  const [proto, setProto] = useState<keyof typeof PROTOCOLS>('chat');
  const p = PROTOCOLS[proto];

  return (
    <div className="pub-wrap">
      <header className="pub-islands">
        <div className="pub-island glass">
          <NornMark />
          <span className="brand-title">Norn API</span>
        </div>

        <nav className="pub-island glass" style={{ gap: 20 }}>
          <button className="pub-link-btn active" onClick={() => onNav('landing')}>Home</button>
          <button className="pub-link-btn" onClick={onEnterConsole}>Console</button>
          <button className="pub-link-btn" onClick={() => onNav(authenticated ? 'models' : 'auth')}>Models</button>
          <button className="pub-link-btn" onClick={() => onNav(authenticated ? 'playground' : 'auth')}>Playground</button>
        </nav>

        <div className="pub-island glass" style={{ padding: '0 8px 0 14px', gap: 10 }}>
          <button className="celestial-toggle" onClick={onToggleMode} aria-label="Toggle Day/Night">
            <span className="celestial-thumb" />
          </button>
          <button className="btn btn-primary btn-sm" onClick={onEnterConsole}>
            {authenticated ? 'Open Console →' : 'Sign in →'}
          </button>
        </div>
      </header>

      <section className="pub-hero">
        <div>
          <div className="pill-badge b-neutral glass" style={{ marginBottom: 18 }}>
            <span className="beacon b-dot-ok" />
            <span>AI Gateway Infrastructure · Clean-Room AGPLv3</span>
          </div>
          <h1 className="hero-h1">
            Weave Every Model.
            <br />
            One Cosmic Gateway.
          </h1>
          <p className="hero-p">
            Route OpenAI, Anthropic, Gemini, and self-hosted pools through one deterministic orbit
            with AES-256-GCM credential protection, SSRF isolation, cache-aware micro-dollar
            accounting, and bounded pre-first-byte failover.
          </p>
          <div className="hero-cta">
            <button className="btn btn-primary" style={{ height: 40, padding: '0 20px' }} onClick={onEnterConsole}>
              Deploy Your Gateway →
            </button>
            <button className="btn glass" style={{ height: 40, padding: '0 18px' }} onClick={() => onNav(authenticated ? 'models' : 'auth')}>
              Explore Models
            </button>
          </div>
          <div className="hero-stats">
            <div className="hero-stat"><span className="hero-stat-val">4 Native</span><span className="hero-stat-lbl">RelayKit Protocols</span></div>
            <div className="hero-stat"><span className="hero-stat-val">AES-GCM</span><span className="hero-stat-lbl">Encrypted Secrets</span></div>
            <div className="hero-stat"><span className="hero-stat-val">0 Drift</span><span className="hero-stat-lbl">Micro-USD Ledger</span></div>
          </div>
        </div>

        <div className="smoked-console">
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', padding: '10px 14px', borderBottom: '0.5px solid rgba(255,255,255,0.1)' }}>
            <div style={{ display: 'flex', gap: 6 }}>
              {(['chat', 'responses', 'messages', 'gemini'] as const).map((k) => (
                <button
                  key={k}
                  onClick={() => setProto(k)}
                  style={{
                    border: 'none', borderRadius: 999, padding: '5px 11px', fontSize: 11.5, cursor: 'pointer',
                    fontFamily: 'var(--n-mono)', background: proto === k ? '#fafafa' : 'transparent',
                    color: proto === k ? '#09090b' : '#a1a1aa', fontWeight: proto === k ? 600 : 500,
                  }}
                >
                  {k}
                </button>
              ))}
            </div>
            <span className="pill-badge b-ok mono">200 OK</span>
          </div>
          <div className="smoked-body">{`// ${p.endpoint}\n${p.req}`}</div>
        </div>
      </section>

      <section className="cap-grid">
        {[
          ['4 Native Protocols', 'Lossless forwarding & cross-protocol translation across Chat, Responses, Messages & Gemini.'],
          ['Hardened Security', 'Argon2id passwords, SHA-256 keys, AES-256-GCM channel encryption, and TCP-dial SSRF guard.'],
          ['Pre-First-Byte Failover', 'Exponential backoff cooldown with HRW sticky routing; active streams are never corrupted mid-flight.'],
          ['Exact Cache Ledger', 'Integer micro-dollar prompt-cache read/write billing with atomic spend-cap reservations.'],
        ].map(([title, desc]) => (
          <div key={title} className="kpi-card">
            <div style={{ fontSize: 15, fontWeight: 600 }}>{title}</div>
            <div style={{ fontSize: 13, color: 'var(--n-label-2)' }}>{desc}</div>
          </div>
        ))}
      </section>
    </div>
  );
}
