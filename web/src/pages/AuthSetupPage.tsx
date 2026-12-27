import { FormEvent, useState } from 'react';
import { api, ApiError, UserProfile } from '../api/client';
import { NornMark } from '../components/Atmosphere';

export function AuthSetupPage({
  initialized,
  onAuthenticated,
  onBackLanding,
}: {
  initialized: boolean;
  onAuthenticated: (u: UserProfile) => void;
  onBackLanding: () => void;
}) {
  const [login, setLogin] = useState('');
  const [username, setUsername] = useState('admin');
  const [email, setEmail] = useState('admin@norn.dev');
  const [password, setPassword] = useState('');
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
            {initialized ? (totpRequired ? 'Two-Factor Verification' : 'Sign in to Norn API') : 'Initialize Norn API'}
          </h1>
          <p style={{ fontSize: 13, color: 'var(--n-label-2)' }}>
            {initialized
              ? totpRequired
                ? 'This account is protected by RFC 6238 TOTP.'
                : 'Authenticate with your administrator or developer account.'
              : 'Create the one-time root administrator account. This setup locks permanently once completed.'}
          </p>
        </div>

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
          {busy ? 'Authenticating...' : initialized ? (totpRequired ? 'Verify Code' : 'Continue to Console') : 'Create Root Account'}
        </button>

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
