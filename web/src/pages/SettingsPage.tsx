import { useEffect, useState } from 'react';
import { api, WorkspaceSettings } from '../api/client';

export function SettingsPage() {
  const [ws, setWs] = useState<WorkspaceSettings | null>(null);
  const [saved, setSaved] = useState(false);
  const [err, setErr] = useState('');

  useEffect(() => { api.settings().then(setWs).catch((e) => setErr(e.message)); }, []);
  if (!ws) return err ? <div className="err-banner">{err}</div> : null;

  const save = async () => {
    setErr('');
    try {
      const updated = await api.saveSettings(ws);
      setWs(updated);
      setSaved(true);
      setTimeout(() => setSaved(false), 1500);
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">System Settings</h1>
          <p className="page-desc">Workspace identity, public gateway origin, and pre-first-byte failover policies.</p>
        </div>
        <button className="btn btn-primary" onClick={save}>{saved ? 'Saved ✓' : 'Save Changes'}</button>
      </div>

      {err && <div className="err-banner">{err}</div>}

      <div className="card card-body">
        <div className="form-grid">
          <div className="field">
            <label className="field-label">Workspace Name</label>
            <input className="input" value={ws.site_name} onChange={(e) => setWs({ ...ws, site_name: e.target.value })} />
          </div>
          <div className="field">
            <label className="field-label">Public Gateway Origin</label>
            <input className="input mono" value={ws.public_origin} onChange={(e) => setWs({ ...ws, public_origin: e.target.value })} />
          </div>
          <div className="field">
            <label className="field-label">Pre-First-Byte Retry Budget (0-5)</label>
            <input className="input mono" type="number" min={0} max={5} value={ws.retry_budget} onChange={(e) => setWs({ ...ws, retry_budget: Number(e.target.value) })} />
          </div>
          <div className="field">
            <label className="field-label">Sticky Session Window (sec)</label>
            <input className="input mono" type="number" min={0} value={ws.sticky_window_sec} onChange={(e) => setWs({ ...ws, sticky_window_sec: Number(e.target.value) })} />
          </div>
        </div>
      </div>

      <div className="card card-body">
        <div className="setting-row">
          <div>
            <strong>Bounded Pre-First-Byte Failover</strong>
            <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>Switch to the next healthy channel on 429/5xx strictly before emitting output bytes.</div>
          </div>
          <button className={`ios-switch ${ws.enable_failover ? 'on' : ''}`} onClick={() => setWs({ ...ws, enable_failover: !ws.enable_failover })} />
        </div>
        <div className="setting-row">
          <div>
            <strong>Preserve Prompt-Cache Breakpoints</strong>
            <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>Keep cache read/write accounting boundaries across protocol conversions.</div>
          </div>
          <button className={`ios-switch ${ws.preserve_cache_breakpoints ? 'on' : ''}`} onClick={() => setWs({ ...ws, preserve_cache_breakpoints: !ws.preserve_cache_breakpoints })} />
        </div>
      </div>

      <div className="card card-body" style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
        <strong style={{ fontSize: 14.5 }}>Commercialization & Onboarding</strong>
        <div className="setting-row" style={{ paddingTop: 4 }}>
          <div>
            <strong>Allow Public Self-Registration</strong>
            <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>Enable Create Account tab and OAuth auto-provisioning for developer accounts.</div>
          </div>
          <button
            className={`ios-switch ${ws.allow_self_registration ? 'on' : ''}`}
            aria-label="Toggle Allow Public Self-Registration"
            onClick={() => setWs({ ...ws, allow_self_registration: !ws.allow_self_registration })}
          />
        </div>
        <div className="setting-row">
          <div>
            <strong>Require Invite Code for Registration</strong>
            <div style={{ fontSize: 12, color: 'var(--n-label-3)' }}>Gate self-registration behind single-use or multi-use referral invite codes.</div>
          </div>
          <button
            className={`ios-switch ${ws.require_invite_code ? 'on' : ''}`}
            aria-label="Toggle Require Invite Code"
            onClick={() => setWs({ ...ws, require_invite_code: !ws.require_invite_code })}
          />
        </div>
        <div className="form-grid">
          <div className="field">
            <label className="field-label">Welcome Signup Bonus (USD)</label>
            <input className="input mono" type="number" min={0} step="0.5" value={ws.signup_bonus_usd} onChange={(e) => setWs({ ...ws, signup_bonus_usd: Number(e.target.value) })} />
          </div>
          <div className="field">
            <label className="field-label">Referrer Invite Bonus (USD)</label>
            <input className="input mono" type="number" min={0} step="0.5" value={ws.referral_bonus_usd} onChange={(e) => setWs({ ...ws, referral_bonus_usd: Number(e.target.value) })} />
          </div>
        </div>
      </div>
    </>
  );
}
