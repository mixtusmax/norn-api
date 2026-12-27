import { FormEvent, useEffect, useState } from 'react';
import { api, SecurityOverview } from '../api/client';

export function SecurityPage() {
  const [data, setData] = useState<SecurityOverview | null>(null);
  const [pending, setPending] = useState<{ secret: string; otpauth_uri: string } | null>(null);
  const [verifyCode, setVerifyCode] = useState('');
  const [disablePass, setDisablePass] = useState('');
  const [err, setErr] = useState('');
  const [okMsg, setOkMsg] = useState('');

  const load = () => {
    api.security().then(setData).catch((e) => setErr(e.message));
  };
  useEffect(() => { load(); }, []);

  const startEnroll = async () => {
    setErr('');
    setOkMsg('');
    try {
      const res = await api.totpEnroll();
      setPending(res);
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  const confirmTOTP = async (e: FormEvent) => {
    e.preventDefault();
    setErr('');
    setOkMsg('');
    try {
      await api.totpVerify(verifyCode.trim());
      setPending(null);
      setVerifyCode('');
      setOkMsg('Two-factor authentication (RFC 6238 TOTP) is now active.');
      load();
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  const disableTOTP = async (e: FormEvent) => {
    e.preventDefault();
    setErr('');
    setOkMsg('');
    try {
      await api.totpDisable({ password: disablePass });
      setDisablePass('');
      setOkMsg('Two-factor authentication has been disabled.');
      load();
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  const revokeSession = async (id: string) => {
    setErr('');
    setOkMsg('');
    try {
      await api.revokeSession(id);
      setOkMsg(`Revoked session ${id}.`);
      load();
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">Account Security</h1>
          <p className="page-desc">RFC 6238 TOTP two-factor authentication, active session revocation, and immutable security audit trail.</p>
        </div>
        <span className={`pill-badge ${data?.totp_enabled ? 'b-ok' : 'b-warn'}`}>
          {data?.totp_enabled ? '2FA Protected' : '2FA Recommended'}
        </span>
      </div>

      {err && <div className="err-banner">{err}</div>}
      {okMsg && <div className="ok-banner">{okMsg}</div>}

      <div className="two-col">
        <div className="card card-body">
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 12 }}>
            <h2 className="card-title">Authenticator App (TOTP 2FA)</h2>
            <span className="pill-badge b-neutral mono">AES-256-GCM</span>
          </div>

          {!data?.totp_enabled ? (
            !pending ? (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                <p style={{ fontSize: 13, color: 'var(--n-label-2)' }}>
                  Protect your console account with time-based one-time passwords (RFC 6238). Secrets are encrypted at rest and protected against code replay and brute force.
                </p>
                <div>
                  <button className="btn btn-primary" onClick={startEnroll}>Enable TOTP 2FA</button>
                </div>
              </div>
            ) : (
              <form onSubmit={confirmTOTP} style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                <div className="otp-box">
                  <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>Manual Base32 Secret (Add to 1Password / Apple Passwords / Authy)</div>
                  <div className="mono" style={{ fontSize: 14, fontWeight: 700, letterSpacing: '0.08em', wordBreak: 'break-all' }}>{pending.secret}</div>
                  <div className="mono" style={{ fontSize: 11, color: 'var(--n-label-3)', wordBreak: 'break-all' }}>{pending.otpauth_uri}</div>
                </div>
                <div style={{ display: 'flex', gap: 8 }}>
                  <input
                    className="input mono"
                    style={{ flex: 1 }}
                    placeholder="Enter 6-digit code"
                    maxLength={6}
                    value={verifyCode}
                    onChange={(e) => setVerifyCode(e.target.value)}
                    required
                  />
                  <button className="btn btn-primary" type="submit">Verify & Activate</button>
                  <button className="btn" type="button" onClick={() => setPending(null)}>Cancel</button>
                </div>
              </form>
            )
          ) : (
            <form onSubmit={disableTOTP} style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
              <p style={{ fontSize: 13, color: 'var(--n-label-2)' }}>
                TOTP verification is enforced on every console sign-in. Re-enter your current account password below to disable 2FA.
              </p>
              <div style={{ display: 'flex', gap: 8 }}>
                <input
                  className="input"
                  type="password"
                  style={{ flex: 1 }}
                  placeholder="Current password to confirm"
                  value={disablePass}
                  onChange={(e) => setDisablePass(e.target.value)}
                  required
                />
                <button className="btn" type="submit">Disable 2FA</button>
              </div>
            </form>
          )}
        </div>

        <div className="card">
          <div className="card-head">
            <span className="card-title">Active Sessions</span>
            <span className="pill-badge b-neutral mono">{data?.sessions.length ?? 0} active</span>
          </div>
          <table className="data-table">
            <thead>
              <tr>
                <th>Client / IP</th>
                <th>Created</th>
                <th>Action</th>
              </tr>
            </thead>
            <tbody>
              {(data?.sessions || []).map((ses) => (
                <tr key={ses.id}>
                  <td>
                    <div style={{ fontSize: 12.5, fontWeight: 500, maxWidth: 220, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                      {ses.user_agent || 'Browser Session'}
                    </div>
                    <div className="mono" style={{ fontSize: 11.5, color: 'var(--n-label-3)' }}>{ses.ip_addr}</div>
                  </td>
                  <td className="mono" style={{ fontSize: 11.5 }}>{new Date(ses.created_at).toLocaleDateString()}</td>
                  <td>
                    {ses.current ? (
                      <span className="pill-badge b-ok">Current</span>
                    ) : (
                      <button className="btn btn-sm" onClick={() => revokeSession(ses.id)}>Revoke</button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>

      <div className="card">
        <div className="card-head">
          <span className="card-title">Immutable Security Audit Log</span>
          <span className="pill-badge b-neutral mono">PII Redacted</span>
        </div>
        <table className="data-table">
          <thead>
            <tr>
              <th>Timestamp</th>
              <th>Actor</th>
              <th>Category</th>
              <th>Action</th>
              <th>Detail</th>
              <th>IP</th>
            </tr>
          </thead>
          <tbody>
            {(data?.audit_logs || []).map((a) => (
              <tr key={a.id}>
                <td className="mono" style={{ fontSize: 11.5, whiteSpace: 'nowrap' }}>{new Date(a.created_at).toLocaleString()}</td>
                <td className="mono" style={{ fontWeight: 600 }}>{a.actor_name}</td>
                <td><span className="pill-badge b-neutral">{a.category}</span></td>
                <td className="mono">{a.action}</td>
                <td style={{ fontSize: 12.5, color: 'var(--n-label-2)' }}>{a.detail}</td>
                <td className="mono" style={{ fontSize: 11.5 }}>{a.ip_addr}</td>
              </tr>
            ))}
            {(!data || data.audit_logs.length === 0) && (
              <tr>
                <td colSpan={6} style={{ textAlign: 'center', color: 'var(--n-label-3)', padding: 24 }}>
                  No audit events recorded yet.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </>
  );
}
