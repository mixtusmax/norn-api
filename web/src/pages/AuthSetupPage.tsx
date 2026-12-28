import { FormEvent, useState } from 'react';
import { api, ApiError, SetupStatus, UserProfile } from '../api/client';
import { NornMark } from '../components/Atmosphere';

export function AuthSetupPage({
  setupInfo,
  onAuthenticated,
  onBackLanding,
}: {
  setupInfo: SetupStatus;
  onAuthenticated: (u: UserProfile) => void;
  onBackLanding: () => void;
}) {
  const initialized = setupInfo.initialized;
  const [tab, setTab] = useState<'login' | 'register'>('login');
  const [login, setLogin] = useState('');
  const [username, setUsername] = useState(initialized ? '' : 'admin');
  const [email, setEmail] = useState(initialized ? '' : 'admin@norn.dev');
  const [password, setPassword] = useState('');
  const [inviteCode, setInviteCode] = useState('');
  const [totpCode, setTotpCode] = useState('');
  const [totpRequired, setTotpRequired] = useState(false);
  const [siteName, setSiteName] = useState('Norn API');
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setErr('');
    setBusy(true);
    try {
      if (!initialized) {
        const res = await api.setup({
          username,
          email,
          password,
          site_name: siteName,
          public_origin: window.location.origin,
        });
        onAuthenticated(res.user);
      } else if (tab === 'register') {
        const res = await api.register({
          username,
          email,
          password,
          ...(inviteCode.trim() ? { invite_code: inviteCode.trim() } : {}),
        });
        onAuthenticated(res.user);
      } else {
        const res = await api.login(login, password, totpRequired ? totpCode.trim() : undefined);
        onAuthenticated(res.user);
      }
    } catch (ex) {
      if (ex instanceof ApiError && ex.totpRequired) {
        setTotpRequired(true);
        setErr('Enter the 6-digit code from your authenticator app to complete sign-in.');
      } else {
        setErr((ex as Error).message);
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <div style={{ minHeight: '100vh', display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center', padding: 24 }}>
      <form
        onSubmit={handleSubmit}
        className="glass glass-thick"
        style={{ width: '100%', maxWidth: 450, borderRadius: 24, padding: 28, display: 'flex', flexDirection: 'column', gap: 16 }}
      >
        <div style={{ textAlign: 'center', display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 8 }}>
          <NornMark />
          <h1 style={{ fontSize: 22, fontWeight: 700 }}>
            {!initialized
              ? 'Initialize Norn API'
              : tab === 'register'
              ? 'Create Developer Account'
              : totpRequired
              ? 'Two-Factor Verification'
              : `Sign in to ${setupInfo.site_name || 'Norn API'}`}
          </h1>
          <p style={{ fontSize: 13, color: 'var(--n-label-2)' }}>
            {!initialized
              ? 'Create the one-time root administrator account. This setup locks permanently once completed.'
              : tab === 'register'
              ? 'Register for prepaid API access and instant key management.'
              : totpRequired
              ? 'This account is protected by RFC 6238 TOTP.'
              : 'Authenticate with your administrator or developer account.'}
          </p>
        </div>

        {initialized && setupInfo.allow_self_registration && !totpRequired && (
          <div style={{ display: 'flex', justifyContent: 'center' }}>
            <div className="segmented">
              <button type="button" className={`seg-btn ${tab === 'login' ? 'active' : ''}`} onClick={() => { setTab('login'); setErr(''); }}>
                Sign In
              </button>
              <button type="button" className={`seg-btn ${tab === 'register' ? 'active' : ''}`} onClick={() => { setTab('register'); setErr(''); }}>
                Create Account
              </button>
            </div>
          </div>
        )}

        {err && <div className="err-banner">{err}</div>}

        {!initialized ? (
          <>
            <div className="field">
              <label className="field-label">Workspace Name</label>
              <input className="input" required value={siteName} onChange={(e) => setSiteName(e.target.value)} />
            </div>
            <div className="field">
              <label className="field-label">Root Username</label>
              <input className="input" required minLength={3} value={username} onChange={(e) => setUsername(e.target.value)} />
            </div>
            <div className="field">
              <label className="field-label">Admin Email</label>
              <input className="input" type="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
            </div>
            <div className="field">
              <label className="field-label">Master Password (8+ chars, Argon2id)</label>
              <input className="input" type="password" required minLength={8} value={password} onChange={(e) => setPassword(e.target.value)} />
            </div>
          </>
        ) : tab === 'register' ? (
          <>
            <div className="field">
              <label className="field-label">Username</label>
              <input className="input" required minLength={3} value={username} onChange={(e) => setUsername(e.target.value)} placeholder="developer" />
            </div>
            <div className="field">
              <label className="field-label">Email</label>
              <input className="input" type="email" required value={email} onChange={(e) => setEmail(e.target.value)} placeholder="you@company.dev" />
            </div>
            <div className="field">
              <label className="field-label">Password (8+ chars)</label>
              <input className="input" type="password" required minLength={8} value={password} onChange={(e) => setPassword(e.target.value)} />
            </div>
            <div className="field">
              <label className="field-label">
                Invite Code {setupInfo.require_invite_code ? '(Required)' : '(Optional)'}
              </label>
              <input
                className="input mono"
                required={setupInfo.require_invite_code}
                value={inviteCode}
                onChange={(e) => setInviteCode(e.target.value)}
                placeholder="INV-XXXX-XXXX-XXXX"
              />
            </div>
          </>
        ) : (
          <>
            <div className="field">
              <label className="field-label">Username or Email</label>
              <input className="input" required value={login} onChange={(e) => setLogin(e.target.value)} placeholder="admin@norn.dev" />
            </div>
            <div className="field">
              <label className="field-label">Password</label>
              <input className="input" type="password" required value={password} onChange={(e) => setPassword(e.target.value)} />
            </div>
            {totpRequired && (
              <div className="field">
                <label className="field-label">6-Digit Authenticator Code</label>
                <input
                  className="input mono"
                  required
                  autoFocus
                  maxLength={6}
                  placeholder="123456"
                  value={totpCode}
                  onChange={(e) => setTotpCode(e.target.value)}
                />
              </div>
            )}
          </>
        )}

        <button className="btn btn-primary" type="submit" disabled={busy} style={{ width: '100%', height: 38 }}>
          {busy
            ? 'Authenticating...'
            : !initialized
            ? 'Create Root Account'
            : tab === 'register'
            ? 'Create Account'
            : totpRequired
            ? 'Verify Code'
            : 'Continue to Console'}
        </button>

        {initialized && setupInfo.oauth_providers && setupInfo.oauth_providers.length > 0 && !totpRequired && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8, paddingTop: 6, borderTop: '0.5px solid var(--n-sep)' }}>
            <div style={{ textAlign: 'center', fontSize: 11.5, color: 'var(--n-label-3)' }}>Or continue with SSO (PKCE S256)</div>
            {setupInfo.oauth_providers.map((p) => (
              <a
                key={p.id}
                className="btn"
                href={`/api/v1/auth/oauth/${p.id}/start`}
                style={{ width: '100%', textDecoration: 'none', height: 36 }}
              >
                Continue with {p.label}
              </a>
            ))}
          </div>
        )}

        <div style={{ textAlign: 'center', fontSize: 12, color: 'var(--n-label-3)' }}>
          Argon2id · RFC 6238 TOTP · HttpOnly Session ·{' '}
          <button type="button" onClick={onBackLanding} style={{ border: 'none', background: 'none', color: 'var(--n-label)', fontWeight: 600, cursor: 'pointer' }}>
            Public Portal
          </button>
        </div>
      </form>
    </div>
  );
}
