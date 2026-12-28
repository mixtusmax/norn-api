import { useEffect, useState } from 'react';
import { api, WorkspaceSettings } from '../api/client';
import { useToast } from '../components/Toast';
import { useI18n } from '../i18n';

export function SettingsPage() {
  const { t, trErr } = useI18n();
  const toast = useToast();
  const [ws, setWs] = useState<WorkspaceSettings | null>(null);
  const [saved, setSaved] = useState(false);
  const [err, setErr] = useState('');

  useEffect(() => { api.settings().then(setWs).catch((e) => setErr(trErr(e.message))); }, [trErr]);
  if (!ws) return err ? <div className="err-banner">{err}</div> : null;

  const save = async () => {
    setErr('');
    try {
      const updated = await api.saveSettings(ws);
      setWs(updated);
      setSaved(true);
      toast.success(t('settings.toastSaved'));
      setTimeout(() => setSaved(false), 1500);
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
          <h1 className="page-title">{t('nav.settings')}</h1>
          <p className="page-desc">{t('settings.desc')}</p>
        </div>
        <button className="btn btn-primary" onClick={save}>{saved ? t('common.saved') : t('common.saveChanges')}</button>
      </div>

      {err && <div className="err-banner">{err}</div>}

      <div className="card card-body">
        <div className="form-grid">
          <div className="field">
            <label className="field-label">{t('auth.workspaceName')}</label>
            <input className="input" value={ws.site_name} onChange={(e) => setWs({ ...ws, site_name: e.target.value })} />
          </div>
          <div className="field">
            <label className="field-label">{t('settings.publicOrigin')}</label>
            <input className="input mono" value={ws.public_origin} onChange={(e) => setWs({ ...ws, public_origin: e.target.value })} />
          </div>
          <div className="field">
            <label className="field-label">{t('settings.retryBudget')}</label>
            <input className="input mono" type="number" min={0} max={5} value={ws.retry_budget} onChange={(e) => setWs({ ...ws, retry_budget: Number(e.target.value) })} />
          </div>
          <div className="field">
            <label className="field-label">{t('settings.stickyWindow')}</label>
            <input className="input mono" type="number" min={0} value={ws.sticky_window_sec} onChange={(e) => setWs({ ...ws, sticky_window_sec: Number(e.target.value) })} />
          </div>
        </div>
      </div>

      <div className="card card-body">
        <div className="setting-row">
          <div>
            <strong>{t('settings.failoverTitle')}</strong>
            <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>{t('settings.failoverDesc')}</div>
          </div>
          <button className={`ios-switch ${ws.enable_failover ? 'on' : ''}`} onClick={() => setWs({ ...ws, enable_failover: !ws.enable_failover })} />
        </div>
        <div className="setting-row">
          <div>
            <strong>{t('settings.cacheBpTitle')}</strong>
            <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>{t('settings.cacheBpDesc')}</div>
          </div>
          <button className={`ios-switch ${ws.preserve_cache_breakpoints ? 'on' : ''}`} onClick={() => setWs({ ...ws, preserve_cache_breakpoints: !ws.preserve_cache_breakpoints })} />
        </div>
      </div>

      <div className="card card-body" style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
        <strong style={{ fontSize: 14.5 }}>{t('settings.commercialTitle')}</strong>
        <div className="setting-row" style={{ paddingTop: 4 }}>
          <div>
            <strong>{t('settings.selfRegTitle')}</strong>
            <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>{t('settings.selfRegDesc')}</div>
          </div>
          <button
            className={`ios-switch ${ws.allow_self_registration ? 'on' : ''}`}
            aria-label={t('settings.selfRegTitle')}
            onClick={() => setWs({ ...ws, allow_self_registration: !ws.allow_self_registration })}
          />
        </div>
        <div className="setting-row">
          <div>
            <strong>{t('settings.inviteReqTitle')}</strong>
            <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>{t('settings.inviteReqDesc')}</div>
          </div>
          <button
            className={`ios-switch ${ws.require_invite_code ? 'on' : ''}`}
            aria-label={t('settings.inviteReqTitle')}
            onClick={() => setWs({ ...ws, require_invite_code: !ws.require_invite_code })}
          />
        </div>
        <div className="form-grid">
          <div className="field">
            <label className="field-label">{t('settings.signupBonus')}</label>
            <input className="input mono" type="number" min={0} step="0.5" value={ws.signup_bonus_usd} onChange={(e) => setWs({ ...ws, signup_bonus_usd: Number(e.target.value) })} />
          </div>
          <div className="field">
            <label className="field-label">{t('settings.referralBonus')}</label>
            <input className="input mono" type="number" min={0} step="0.5" value={ws.referral_bonus_usd} onChange={(e) => setWs({ ...ws, referral_bonus_usd: Number(e.target.value) })} />
          </div>
        </div>
      </div>
    </>
  );
}
