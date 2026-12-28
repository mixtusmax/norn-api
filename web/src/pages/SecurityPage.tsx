import { FormEvent, useEffect, useState } from 'react';
import { api, SecurityOverview } from '../api/client';
import { useToast } from '../components/Toast';
import { useI18n } from '../i18n';

export function SecurityPage() {
  const { t, trErr, formatDate, formatDateTime } = useI18n();
  const toast = useToast();
  const [data, setData] = useState<SecurityOverview | null>(null);
  const [pending, setPending] = useState<{ secret: string; otpauth_uri: string } | null>(null);
  const [verifyCode, setVerifyCode] = useState('');
  const [disablePass, setDisablePass] = useState('');
  const [err, setErr] = useState('');
  const [okMsg, setOkMsg] = useState('');

  const load = () => {
    api.security().then(setData).catch((e) => setErr(trErr(e.message)));
  };
  useEffect(() => { load(); }, []);

  const startEnroll = async () => {
    setErr('');
    setOkMsg('');
    try {
      const res = await api.totpEnroll();
      setPending(res);
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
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
      const msg = t('security.toastTotpEnabled');
      setOkMsg(msg);
      toast.success(msg);
      load();
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
    }
  };

  const disableTOTP = async (e: FormEvent) => {
    e.preventDefault();
    setErr('');
    setOkMsg('');
    try {
      await api.totpDisable({ password: disablePass });
      setDisablePass('');
      const msg = t('security.toastTotpDisabled');
      setOkMsg(msg);
      toast.info(msg);
      load();
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
    }
  };

  const revokeSession = async (id: string) => {
    setErr('');
    setOkMsg('');
    try {
      await api.revokeSession(id);
      const msg = t('security.toastSessionRevoked', { id });
      setOkMsg(msg);
      toast.info(msg);
      load();
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
    }
  };

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">{t('nav.security')}</h1>
          <p className="page-desc">{t('security.desc')}</p>
        </div>
        <span className={`pill-badge ${data?.totp_enabled ? 'b-ok' : 'b-warn'}`}>
          {data?.totp_enabled ? t('security.protected') : t('security.recommended')}
        </span>
      </div>

      {err && <div className="err-banner">{err}</div>}
      {okMsg && <div className="ok-banner">{okMsg}</div>}

      <div className="two-col">
        <div className="card card-body">
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 12 }}>
            <h2 className="card-title">{t('security.totpCard')}</h2>
            <span className="pill-badge b-neutral mono">AES-256-GCM</span>
          </div>

          {!data?.totp_enabled ? (
            !pending ? (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                <p style={{ fontSize: 13, color: 'var(--n-label-2)' }}>{t('security.totpIntro')}</p>
                <div>
                  <button className="btn btn-primary" onClick={startEnroll}>{t('security.enableBtn')}</button>
                </div>
              </div>
            ) : (
              <form onSubmit={confirmTOTP} style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                <div className="otp-box">
                  <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>{t('security.secretHint')}</div>
                  <div className="mono" style={{ fontSize: 14, fontWeight: 700, letterSpacing: '0.08em', wordBreak: 'break-all' }}>{pending.secret}</div>
                  <div className="mono" style={{ fontSize: 11, color: 'var(--n-label-3)', wordBreak: 'break-all' }}>{pending.otpauth_uri}</div>
                </div>
                <div style={{ display: 'flex', gap: 8 }}>
                  <input
                    className="input mono"
                    style={{ flex: 1 }}
                    placeholder={t('security.codePlaceholder')}
                    maxLength={6}
                    value={verifyCode}
                    onChange={(e) => setVerifyCode(e.target.value)}
                    required
                  />
                  <button className="btn btn-primary" type="submit">{t('security.verifyActivate')}</button>
                  <button className="btn" type="button" onClick={() => setPending(null)}>{t('common.cancel')}</button>
                </div>
              </form>
            )
          ) : (
            <form onSubmit={disableTOTP} style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
              <p style={{ fontSize: 13, color: 'var(--n-label-2)' }}>{t('security.enabledDesc')}</p>
              <div style={{ display: 'flex', gap: 8 }}>
                <input
                  className="input"
                  type="password"
                  style={{ flex: 1 }}
                  placeholder={t('security.currentPassPlaceholder')}
                  value={disablePass}
                  onChange={(e) => setDisablePass(e.target.value)}
                  required
                />
                <button className="btn" type="submit">{t('security.disableBtn')}</button>
              </div>
            </form>
          )}
        </div>

        <div className="card">
          <div className="card-head">
            <span className="card-title">{t('security.sessionsTitle')}</span>
            <span className="pill-badge b-neutral mono">{t('security.activeCount', { count: data?.sessions.length ?? 0 })}</span>
          </div>
          <table className="data-table">
            <thead>
              <tr>
                <th>{t('security.colClientIp')}</th>
                <th>{t('security.colCreated')}</th>
                <th>{t('common.actions')}</th>
              </tr>
            </thead>
            <tbody>
              {(data?.sessions || []).map((ses) => (
                <tr key={ses.id}>
                  <td>
                    <div style={{ fontSize: 12.5, fontWeight: 500, maxWidth: 220, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                      {ses.user_agent || t('security.browserSession')}
                    </div>
                    <div className="mono" style={{ fontSize: 11.5, color: 'var(--n-label-3)' }}>{ses.ip_addr}</div>
                  </td>
                  <td className="mono" style={{ fontSize: 11.5 }}>{formatDate(ses.created_at)}</td>
                  <td>
                    {ses.current ? (
                      <span className="pill-badge b-ok">{t('security.current')}</span>
                    ) : (
                      <button className="btn btn-sm" onClick={() => revokeSession(ses.id)}>{t('common.revoke')}</button>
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
          <span className="card-title">{t('security.auditTitle')}</span>
          <span className="pill-badge b-neutral mono">{t('security.piiRedacted')}</span>
        </div>
        <table className="data-table">
          <thead>
            <tr>
              <th>{t('common.timestamp')}</th>
              <th>{t('security.colActor')}</th>
              <th>{t('security.colCategory')}</th>
              <th>{t('security.colAction')}</th>
              <th>{t('security.colDetail')}</th>
              <th>IP</th>
            </tr>
          </thead>
          <tbody>
            {(data?.audit_logs || []).map((a) => (
              <tr key={a.id}>
                <td className="mono" style={{ fontSize: 11.5, whiteSpace: 'nowrap' }}>{formatDateTime(a.created_at)}</td>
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
                  {t('security.emptyAudit')}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </>
  );
}
