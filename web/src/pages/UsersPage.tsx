import { FormEvent, useEffect, useState } from 'react';
import { api, UserProfile } from '../api/client';
import { useToast } from '../components/Toast';
import { MessageKey, useI18n } from '../i18n';

const GROUP_CARDS: Array<{ id: string; name: string; mult: string; descKey: MessageKey }> = [
  { id: 'default', name: 'Default', mult: '1.00×', descKey: 'wallet.rate.default' },
  { id: 'pro', name: 'Pro', mult: '0.90×', descKey: 'wallet.rate.pro' },
  { id: 'enterprise', name: 'Enterprise', mult: '0.85×', descKey: 'wallet.rate.enterprise' },
  { id: 'vip', name: 'VIP', mult: '0.75×', descKey: 'wallet.rate.vip' },
];

export function UsersPage() {
  const { t, trErr } = useI18n();
  const toast = useToast();
  const [users, setUsers] = useState<UserProfile[]>([]);
  const [showCreate, setShowCreate] = useState(false);
  const [grantTarget, setGrantTarget] = useState<string | null>(null);
  const [grantAmount, setGrantAmount] = useState('50');
  const [grantRef, setGrantRef] = useState('manual_topup');

  const [username, setUsername] = useState('');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [role, setRole] = useState('developer');
  const [group, setGroup] = useState('pro');
  const [quotaUSD, setQuotaUSD] = useState('250');
  const [initBal, setInitBal] = useState('25');

  const [err, setErr] = useState('');
  const [okMsg, setOkMsg] = useState('');

  const load = () => {
    api.users().then((r) => setUsers(r.items)).catch((e) => setErr(trErr(e.message)));
  };
  useEffect(() => { load(); }, []);

  const handleCreate = async (e: FormEvent) => {
    e.preventDefault();
    setErr('');
    setOkMsg('');
    try {
      const u = await api.createUser({
        username,
        email,
        password,
        role,
        tenant_group: group,
        quota_usd: Number(quotaUSD) || 0,
        initial_balance_usd: Number(initBal) || 0,
      });
      setUsername('');
      setEmail('');
      setPassword('');
      setShowCreate(false);
      const msg = t('users.toastCreated', { user: u.username, role: u.role, group: u.tenant_group });
      setOkMsg(msg);
      toast.success(msg);
      load();
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
    }
  };

  const toggleActive = async (u: UserProfile) => {
    setErr('');
    setOkMsg('');
    try {
      const updated = await api.updateUser(u.id, {
        role: u.role,
        tenant_group: u.tenant_group,
        quota_usd: u.quota_usd,
        active: !u.active,
      });
      const msg = updated.active
        ? t('users.toastReactivated', { user: updated.username })
        : t('users.toastSuspended', { user: updated.username });
      setOkMsg(msg);
      toast.info(msg);
      load();
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
    }
  };

  const handleGrant = async (id: string) => {
    setErr('');
    setOkMsg('');
    try {
      const res = await api.grantUserCredit(id, Number(grantAmount), grantRef || 'admin_credit_grant');
      setGrantTarget(null);
      const msg = t('users.toastGranted', {
        delta: res.transaction.delta_usd.toFixed(2),
        user: res.user.username,
        bal: res.user.balance_usd.toFixed(2),
      });
      setOkMsg(msg);
      toast.success(msg);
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
          <h1 className="page-title">{t('nav.users')}</h1>
          <p className="page-desc">{t('users.desc')}</p>
        </div>
        <button className="btn btn-primary" onClick={() => setShowCreate((v) => !v)}>
          {showCreate ? t('common.closeForm') : t('users.newUser')}
        </button>
      </div>

      {err && <div className="err-banner">{err}</div>}
      {okMsg && <div className="ok-banner">{okMsg}</div>}

      <div className="group-grid">
        {GROUP_CARDS.map((g) => (
          <div key={g.id} className="kpi-card">
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <span className="kpi-label" style={{ fontWeight: 600 }}>{g.name}</span>
              <span className="pill-badge b-neutral mono">{g.mult}</span>
            </div>
            <span className="kpi-val">{users.filter((u) => u.tenant_group === g.id).length}</span>
            <span className="kpi-sub">{t(g.descKey)}</span>
          </div>
        ))}
      </div>

      {showCreate && (
        <form onSubmit={handleCreate} className="card card-body">
          <h2 className="card-title" style={{ marginBottom: 14 }}>{t('users.createTitle')}</h2>
          <div className="form-grid">
            <div className="field">
              <label className="field-label">{t('auth.username')}</label>
              <input className="input" required minLength={3} value={username} onChange={(e) => setUsername(e.target.value)} placeholder="alice" />
            </div>
            <div className="field">
              <label className="field-label">{t('auth.email')}</label>
              <input className="input" type="email" required value={email} onChange={(e) => setEmail(e.target.value)} placeholder="alice@company.dev" />
            </div>
            <div className="field">
              <label className="field-label">{t('auth.masterPassword')}</label>
              <input className="input" type="password" required minLength={8} value={password} onChange={(e) => setPassword(e.target.value)} />
            </div>
            <div className="field">
              <label className="field-label">{t('users.role')}</label>
              <select className="select-input" value={role} onChange={(e) => setRole(e.target.value)}>
                <option value="developer">{t('users.roleDeveloper')}</option>
                <option value="admin">{t('users.roleAdmin')}</option>
                <option value="root_admin">{t('users.roleRoot')}</option>
              </select>
            </div>
            <div className="field">
              <label className="field-label">{t('users.tenantGroup')}</label>
              <select className="select-input" value={group} onChange={(e) => setGroup(e.target.value)}>
                <option value="default">Default (1.00×)</option>
                <option value="pro">Pro (0.90×)</option>
                <option value="enterprise">Enterprise (0.85×)</option>
                <option value="vip">VIP (0.75×)</option>
              </select>
            </div>
            <div className="field">
              <label className="field-label">{t('users.initCreditQuota')}</label>
              <div style={{ display: 'flex', gap: 8 }}>
                <input className="input mono" type="number" min={0} step="1" value={initBal} onChange={(e) => setInitBal(e.target.value)} style={{ width: '50%' }} />
                <input className="input mono" type="number" min={0} step="1" value={quotaUSD} onChange={(e) => setQuotaUSD(e.target.value)} style={{ width: '50%' }} />
              </div>
            </div>
          </div>
          <div style={{ display: 'flex', justifyContent: 'flex-end', marginTop: 14 }}>
            <button className="btn btn-primary" type="submit">{t('users.createBtn')}</button>
          </div>
        </form>
      )}

      <div className="card">
        <div className="card-head">
          <span className="card-title">{t('users.registeredTitle')}</span>
          <span className="pill-badge b-neutral mono">{t('users.totalCount', { count: users.length })}</span>
        </div>
        <table className="data-table">
          <thead>
            <tr>
              <th>{t('users.colAccount')}</th>
              <th>{t('users.colRoleGroup')}</th>
              <th>{t('users.colBalSpent')}</th>
              <th>{t('users.col2fa')}</th>
              <th>{t('users.colActive')}</th>
              <th>{t('users.colCredit')}</th>
            </tr>
          </thead>
          <tbody>
            {users.map((u) => (
              <tr key={u.id}>
                <td>
                  <div style={{ fontWeight: 600 }}>{u.username}</div>
                  <div className="mono" style={{ fontSize: 11.5, color: 'var(--n-label-3)' }}>{u.email}</div>
                </td>
                <td>
                  <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                    <span className="pill-badge b-neutral mono">{u.role}</span>
                    <span className="pill-badge b-neutral mono">{u.tenant_group}</span>
                  </div>
                </td>
                <td className="mono">
                  <div style={{ fontWeight: 600 }}>${u.balance_usd.toFixed(2)}</div>
                  <div style={{ fontSize: 11.5, color: 'var(--n-label-3)' }}>{t('users.spentPrefix', { val: u.spent_usd.toFixed(4) })}</div>
                </td>
                <td>
                  <span className={`pill-badge ${u.totp_enabled ? 'b-ok' : 'b-neutral'}`}>
                    {u.totp_enabled ? t('users.totpOn') : t('users.off')}
                  </span>
                </td>
                <td>
                  <button
                    className={`ios-switch ${u.active ? 'on' : ''}`}
                    aria-label={u.username}
                    onClick={() => toggleActive(u)}
                  />
                </td>
                <td>
                  {grantTarget === u.id ? (
                    <div style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
                      <input className="input mono" type="number" min={1} style={{ width: 76, height: 28 }} value={grantAmount} onChange={(e) => setGrantAmount(e.target.value)} />
                      <input className="input" style={{ width: 110, height: 28 }} value={grantRef} onChange={(e) => setGrantRef(e.target.value)} placeholder="ref" />
                      <button className="btn btn-sm btn-primary" onClick={() => handleGrant(u.id)}>{t('common.add')}</button>
                      <button className="btn btn-sm" onClick={() => setGrantTarget(null)}>×</button>
                    </div>
                  ) : (
                    <button className="btn btn-sm" onClick={() => setGrantTarget(u.id)}>{t('users.creditBtn')}</button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  );
}
