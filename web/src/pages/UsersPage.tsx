import { FormEvent, useEffect, useState } from 'react';
import { api, UserProfile } from '../api/client';

const GROUP_CARDS = [
  { id: 'default', name: 'Default', mult: '1.00×', desc: 'Standard pay-as-you-go rate' },
  { id: 'pro', name: 'Pro', mult: '0.90×', desc: '10% volume developer tier' },
  { id: 'enterprise', name: 'Enterprise', mult: '0.80×', desc: '20% dedicated cluster tier' },
  { id: 'vip', name: 'VIP', mult: '0.75×', desc: '25% strategic partner tier' },
];

export function UsersPage() {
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
    api.users().then((r) => setUsers(r.items)).catch((e) => setErr(e.message));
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
      setOkMsg(`Created user @${u.username} (${u.role}, ${u.tenant_group}).`);
      load();
    } catch (ex) {
      setErr((ex as Error).message);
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
      setOkMsg(updated.active ? `Reactivated @${updated.username}.` : `Suspended @${updated.username}; all sessions & API keys immediately blocked.`);
      load();
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  const handleGrant = async (id: string) => {
    setErr('');
    setOkMsg('');
    try {
      const res = await api.grantUserCredit(id, Number(grantAmount), grantRef || 'admin_credit_grant');
      setGrantTarget(null);
      setOkMsg(`Granted +$${res.transaction.delta_usd.toFixed(2)} to @${res.user.username} (Balance: $${res.user.balance_usd.toFixed(2)}).`);
      load();
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">Users & Groups</h1>
          <p className="page-desc">Tenant billing multipliers, role governance, instant suspension kill-switch, and credit grants.</p>
        </div>
        <button className="btn btn-primary" onClick={() => setShowCreate((v) => !v)}>
          {showCreate ? 'Close Form' : '+ New User'}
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
            <span className="kpi-sub">{g.desc}</span>
          </div>
        ))}
      </div>

      {showCreate && (
        <form onSubmit={handleCreate} className="card card-body">
          <h2 className="card-title" style={{ marginBottom: 14 }}>Create Workspace Account</h2>
          <div className="form-grid">
            <div className="field">
              <label className="field-label">Username</label>
              <input className="input" required minLength={3} value={username} onChange={(e) => setUsername(e.target.value)} placeholder="alice" />
            </div>
            <div className="field">
              <label className="field-label">Email</label>
              <input className="input" type="email" required value={email} onChange={(e) => setEmail(e.target.value)} placeholder="alice@company.dev" />
            </div>
            <div className="field">
              <label className="field-label">Password (8+ chars, Argon2id)</label>
              <input className="input" type="password" required minLength={8} value={password} onChange={(e) => setPassword(e.target.value)} />
            </div>
            <div className="field">
              <label className="field-label">Role</label>
              <select className="select-input" value={role} onChange={(e) => setRole(e.target.value)}>
                <option value="developer">Developer</option>
                <option value="admin">Admin</option>
                <option value="root_admin">Root Admin</option>
              </select>
            </div>
            <div className="field">
              <label className="field-label">Tenant Group</label>
              <select className="select-input" value={group} onChange={(e) => setGroup(e.target.value)}>
                <option value="default">Default (1.00×)</option>
                <option value="pro">Pro (0.90×)</option>
                <option value="enterprise">Enterprise (0.80×)</option>
                <option value="vip">VIP (0.75×)</option>
              </select>
            </div>
            <div className="field">
              <label className="field-label">Initial Credit / Monthly Quota (USD)</label>
              <div style={{ display: 'flex', gap: 8 }}>
                <input className="input mono" type="number" min={0} step="1" value={initBal} onChange={(e) => setInitBal(e.target.value)} placeholder="Balance" style={{ width: '50%' }} />
                <input className="input mono" type="number" min={0} step="1" value={quotaUSD} onChange={(e) => setQuotaUSD(e.target.value)} placeholder="Quota" style={{ width: '50%' }} />
              </div>
            </div>
          </div>
          <div style={{ display: 'flex', justifyContent: 'flex-end', marginTop: 14 }}>
            <button className="btn btn-primary" type="submit">Create Account</button>
          </div>
        </form>
      )}

      <div className="card">
        <div className="card-head">
          <span className="card-title">Registered Accounts</span>
          <span className="pill-badge b-neutral mono">{users.length} total</span>
        </div>
        <table className="data-table">
          <thead>
            <tr>
              <th>Account</th>
              <th>Role / Group</th>
              <th>Balance / Spent</th>
              <th>2FA</th>
              <th>Active</th>
              <th>Credit</th>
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
                  <div style={{ fontSize: 11.5, color: 'var(--n-label-3)' }}>Spent ${u.spent_usd.toFixed(4)}</div>
                </td>
                <td>
                  <span className={`pill-badge ${u.totp_enabled ? 'b-ok' : 'b-neutral'}`}>
                    {u.totp_enabled ? 'TOTP On' : 'Off'}
                  </span>
                </td>
                <td>
                  <button
                    className={`ios-switch ${u.active ? 'on' : ''}`}
                    aria-label={`Toggle active for ${u.username}`}
                    onClick={() => toggleActive(u)}
                  />
                </td>
                <td>
                  {grantTarget === u.id ? (
                    <div style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
                      <input className="input mono" type="number" min={1} style={{ width: 76, height: 28 }} value={grantAmount} onChange={(e) => setGrantAmount(e.target.value)} />
                      <input className="input" style={{ width: 110, height: 28 }} value={grantRef} onChange={(e) => setGrantRef(e.target.value)} placeholder="ref" />
                      <button className="btn btn-sm btn-primary" onClick={() => handleGrant(u.id)}>Add</button>
                      <button className="btn btn-sm" onClick={() => setGrantTarget(null)}>×</button>
                    </div>
                  ) : (
                    <button className="btn btn-sm" onClick={() => setGrantTarget(u.id)}>+ Credit</button>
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
