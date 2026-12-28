import { FormEvent, useState } from 'react';
import { api, ApiError, SetupStatus, UserProfile } from '../api/client';
import { NornMark } from '../components/Atmosphere';
import { LocaleSwitcher } from '../components/LocaleSwitcher';
import { useToast } from '../components/Toast';
import { useI18n } from '../i18n';

export function AuthSetupPage({
  setupInfo,
  onAuthenticated,
  onBackLanding,
}: {
  setupInfo: SetupStatus;
  onAuthenticated: (u: UserProfile, isSetup?: boolean) => void;
  onBackLanding: () => void;
}) {
  const { t, trErr } = useI18n();
  const toast = useToast();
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
        onAuthenticated(res.user, true);
      } else if (tab === 'register') {
        const res = await api.register({
          username,
          email,
          password,
          ...(inviteCode.trim() ? { invite_code: inviteCode.trim() } : {}),
        });
        onAuthenticated(res.user, false);
      } else {
        const res = await api.login(login, password, totpRequired ? totpCode.trim() : undefined);
        onAuthenticated(res.user, false);
      }
    } catch (ex) {
      if (ex instanceof ApiError && ex.totpRequired) {
        setTotpRequired(true);
        const msg = t('auth.totpPrompt');
        setErr(msg);
        toast.info(msg);
      } else {
        const msg = trErr((ex as Error).message);
        setErr(msg);
        toast.error(msg);
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <div style={{ minHeight: '100vh', position: 'relative', display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center', padding: 24 }}>
      <div style={{ position: 'fixed', top: 18, right: 20, zIndex: 40 }}>
        <LocaleSwitcher />
      </div>

      <form
        onSubmit={handleSubmit}
        className="glass glass-thick"
        style={{ width: '100%', maxWidth: 450, borderRadius: 24, padding: 28, display: 'flex', flexDirection: 'column', gap: 16 }}
      >
        <div style={{ textAlign: 'center', display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 8 }}>
          <NornMark />
          <h1 style={{ fontSize: 22, fontWeight: 700 }}>
            {!initialized
              ? t('auth.initTitle')
              : tab === 'register'
              ? t('auth.registerTitle')
              : totpRequired
              ? t('auth.totpTitle')
              : t('auth.signInTitle', { site: setupInfo.site_name || 'Norn API' })}
          </h1>
          <p style={{ fontSize: 13, color: 'var(--n-label-2)' }}>
            {!initialized
              ? t('auth.initDesc')
              : tab === 'register'
              ? t('auth.registerDesc')
              : totpRequired
              ? t('auth.totpDesc')
              : t('auth.signInDesc')}
          </p>
        </div>

        {initialized && setupInfo.allow_self_registration && !totpRequired && (
          <div style={{ display: 'flex', justifyContent: 'center' }}>
            <div className="segmented">
              <button type="button" className={`seg-btn ${tab === 'login' ? 'active' : ''}`} onClick={() => { setTab('login'); setErr(''); }}>
                {t('auth.tabSignIn')}
              </button>
              <button type="button" className={`seg-btn ${tab === 'register' ? 'active' : ''}`} onClick={() => { setTab('register'); setErr(''); }}>
                {t('auth.tabRegister')}
              </button>
            </div>
          </div>
        )}

        {err && <div className="err-banner">{err}</div>}

        {!initialized ? (
          <>
            <div className="field">
              <label className="field-label">{t('auth.workspaceName')}</label>
              <input className="input" required value={siteName} onChange={(e) => setSiteName(e.target.value)} />
            </div>
            <div className="field">
              <label className="field-label">{t('auth.rootUsername')}</label>
              <input className="input" required minLength={3} value={username} onChange={(e) => setUsername(e.target.value)} />
            </div>
            <div className="field">
              <label className="field-label">{t('auth.adminEmail')}</label>
              <input className="input" type="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
            </div>
            <div className="field">
              <label className="field-label">{t('auth.masterPassword')}</label>
              <input className="input" type="password" required minLength={8} value={password} onChange={(e) => setPassword(e.target.value)} />
            </div>
          </>
        ) : tab === 'register' ? (
          <>
            <div className="field">
              <label className="field-label">{t('auth.username')}</label>
              <input className="input" required minLength={3} value={username} onChange={(e) => setUsername(e.target.value)} placeholder="developer" />
            </div>
            <div className="field">
              <label className="field-label">{t('auth.email')}</label>
              <input className="input" type="email" required value={email} onChange={(e) => setEmail(e.target.value)} placeholder="you@company.dev" />
            </div>
            <div className="field">
              <label className="field-label">{t('auth.password8')}</label>
              <input className="input" type="password" required minLength={8} value={password} onChange={(e) => setPassword(e.target.value)} />
            </div>
            <div className="field">
              <label className="field-label">
                {t('auth.inviteCode')} {setupInfo.require_invite_code ? t('auth.required') : t('auth.optional')}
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
              <label className="field-label">{t('auth.loginLabel')}</label>
              <input className="input" required value={login} onChange={(e) => setLogin(e.target.value)} placeholder="admin@norn.dev" />
            </div>
            <div className="field">
              <label className="field-label">{t('auth.password')}</label>
              <input className="input" type="password" required value={password} onChange={(e) => setPassword(e.target.value)} />
            </div>
            {totpRequired && (
              <div className="field">
                <label className="field-label">{t('auth.totpCode')}</label>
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
            ? t('auth.authenticating')
            : !initialized
            ? t('auth.createRootBtn')
            : tab === 'register'
            ? t('auth.createAccountBtn')
            : totpRequired
            ? t('auth.verifyCodeBtn')
            : t('auth.continueConsole')}
        </button>

        {initialized && setupInfo.oauth_providers && setupInfo.oauth_providers.length > 0 && !totpRequired && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8, paddingTop: 6, borderTop: '0.5px solid var(--n-sep)' }}>
            <div style={{ textAlign: 'center', fontSize: 11.5, color: 'var(--n-label-3)' }}>{t('auth.orSSO')}</div>
            {setupInfo.oauth_providers.map((p) => (
              <a
                key={p.id}
                className="btn"
                href={`/api/v1/auth/oauth/${p.id}/start`}
                style={{ width: '100%', textDecoration: 'none', height: 36 }}
              >
                {t('auth.continueWith', { provider: p.label })}
              </a>
            ))}
          </div>
        )}

        <div style={{ textAlign: 'center', fontSize: 12, color: 'var(--n-label-3)' }}>
          Argon2id · RFC 6238 TOTP · HttpOnly Session ·{' '}
          <button type="button" onClick={onBackLanding} style={{ border: 'none', background: 'none', color: 'var(--n-label)', fontWeight: 600, cursor: 'pointer' }}>
            {t('common.publicPortal')}
          </button>
        </div>
      </form>
    </div>
  );
}
