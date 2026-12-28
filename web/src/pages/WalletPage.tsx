import { FormEvent, useEffect, useState } from 'react';
import { api, InviteCodeItem, PaymentOrderItem, WalletOverview } from '../api/client';

const GROUP_MULT: Record<string, string> = {
  default: '1.00× standard rate',
  pro: '0.90× developer discount',
  enterprise: '0.80× enterprise tier',
  vip: '0.75× VIP tier',
};

const TOPUP_PRESETS = [10, 25, 50, 100];

export function WalletPage() {
  const [data, setData] = useState<WalletOverview | null>(null);
  const [orders, setOrders] = useState<PaymentOrderItem[]>([]);
  const [stripeEnabled, setStripeEnabled] = useState(false);
  const [invites, setInvites] = useState<InviteCodeItem[]>([]);
  const [topupAmount, setTopupAmount] = useState(25);
  const [inviteMaxUses, setInviteMaxUses] = useState(5);
  const [code, setCode] = useState('');
  const [copied, setCopied] = useState('');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const [okMsg, setOkMsg] = useState('');

  const load = () => {
    api.wallet().then(setData).catch((e) => setErr(e.message));
    api.billingOrders()
      .then((r) => {
        setOrders(r.orders);
        setStripeEnabled(r.stripe_enabled);
      })
      .catch(() => {});
    api.invites().then((r) => setInvites(r.items)).catch(() => {});
  };
  useEffect(() => { load(); }, []);

  const handleRedeem = async (e: FormEvent) => {
    e.preventDefault();
    if (!code.trim()) return;
    setErr('');
    setOkMsg('');
    setBusy(true);
    try {
      const res = await api.redeemVoucher(code.trim());
      setCode('');
      setOkMsg(`Redeemed ${res.transaction.reference} (+$${res.transaction.delta_usd.toFixed(2)}). New balance: $${res.balance_usd.toFixed(2)}.`);
      load();
    } catch (ex) {
      setErr((ex as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const handleTopup = async (e: FormEvent) => {
    e.preventDefault();
    setErr('');
    setOkMsg('');
    setBusy(true);
    try {
      const res = await api.createCheckout(Number(topupAmount));
      if (res.checkout_url) {
        window.location.href = res.checkout_url;
        return;
      }
      setOkMsg(`Created pending order ${res.order.id} ($${res.order.amount_usd.toFixed(2)}). Settle via signed payment webhook.`);
      load();
    } catch (ex) {
      setErr((ex as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const handleCreateInvite = async () => {
    setErr('');
    setOkMsg('');
    try {
      const inv = await api.createInvite(Number(inviteMaxUses) || 1);
      setOkMsg(`Generated invite code ${inv.code} (up to ${inv.max_uses} uses).`);
      load();
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  const copyText = (val: string) => {
    navigator.clipboard?.writeText(val).catch(() => {});
    setCopied(val);
    setTimeout(() => setCopied(''), 1400);
  };

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">Wallet & Billing</h1>
          <p className="page-desc">Prepaid micro-dollar balance, online top-up checkout, referral invites, and immutable credit ledger.</p>
        </div>
        <div className="head-actions">
          <a className="btn" style={{ textDecoration: 'none' }} href="/api/v1/wallet/export?format=csv" download="norn-wallet-ledger.csv">
            Export CSV
          </a>
          <a className="btn" style={{ textDecoration: 'none' }} href="/api/v1/wallet/export?format=json" download="norn-wallet-ledger.json">
            Export JSON
          </a>
          <button className="btn" onClick={load}>Refresh Ledger</button>
        </div>
      </div>

      {err && <div className="err-banner">{err}</div>}
      {okMsg && <div className="ok-banner">{okMsg}</div>}

      <div className="kpi-grid">
        <div className="kpi-card">
          <span className="kpi-label">Available Balance</span>
          <span className="kpi-val">${(data?.balance_usd ?? 0).toFixed(2)}</span>
          <span className="kpi-sub">Atomic micro-USD credit</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">Cumulative Spend</span>
          <span className="kpi-val">${(data?.spent_usd ?? 0).toFixed(4)}</span>
          <span className="kpi-sub">Settled gateway invocations</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">Monthly Quota Cap</span>
          <span className="kpi-val">{data && data.quota_usd > 0 ? `$${data.quota_usd.toFixed(2)}` : 'Unlimited'}</span>
          <span className="kpi-sub">Account spend ceiling</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">Tenant Group Tier</span>
          <span className="kpi-val" style={{ textTransform: 'capitalize' }}>{data?.tenant_group || 'default'}</span>
          <span className="kpi-sub">{GROUP_MULT[data?.tenant_group || 'default'] || '1.00× standard rate'}</span>
        </div>
      </div>

      <div className="two-col">
        <form onSubmit={handleTopup} className="card card-body" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
            <h2 className="card-title">Online Credit Top-Up</h2>
            <span className={`pill-badge ${stripeEnabled ? 'b-ok' : 'b-neutral'} mono`}>
              {stripeEnabled ? 'Stripe Live' : 'Webhook Mode'}
            </span>
          </div>
          <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
            {TOPUP_PRESETS.map((amt) => (
              <button
                type="button"
                key={amt}
                className={`btn btn-sm ${topupAmount === amt ? 'btn-primary' : ''}`}
                onClick={() => setTopupAmount(amt)}
              >
                ${amt}
              </button>
            ))}
          </div>
          <div style={{ display: 'flex', gap: 8 }}>
            <input
              className="input mono"
              type="number"
              min={1}
              max={10000}
              step="1"
              style={{ flex: 1 }}
              value={topupAmount}
              onChange={(e) => setTopupAmount(Number(e.target.value))}
            />
            <button className="btn btn-primary" type="submit" disabled={busy}>
              {stripeEnabled ? `Pay $${topupAmount}` : `Create $${topupAmount} Order`}
            </button>
          </div>
          {orders.length > 0 && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6, paddingTop: 8, borderTop: '0.5px solid var(--n-sep)' }}>
              <span style={{ fontSize: 11.5, color: 'var(--n-label-3)' }}>Recent Payment Orders</span>
              {orders.slice(0, 4).map((o) => (
                <div key={o.id} style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', fontSize: 12 }}>
                  <span className="mono">{o.id} · ${o.amount_usd.toFixed(2)}</span>
                  <span className={`pill-badge ${o.status === 'paid' ? 'b-ok' : 'b-warn'}`}>{o.status}</span>
                </div>
              ))}
            </div>
          )}
        </form>

        <div className="card card-body" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
            <h2 className="card-title">Referral & Invite Codes</h2>
            <span className="pill-badge b-neutral mono">{invites.length} codes</span>
          </div>
          <div style={{ display: 'flex', gap: 8 }}>
            <input
              className="input mono"
              type="number"
              min={1}
              max={100}
              style={{ width: 96 }}
              value={inviteMaxUses}
              onChange={(e) => setInviteMaxUses(Number(e.target.value))}
              title="Max uses"
            />
            <button type="button" className="btn btn-primary" style={{ flex: 1 }} onClick={handleCreateInvite}>
              + Generate Invite Code
            </button>
          </div>
          {invites.slice(0, 4).map((inv) => (
            <div key={inv.code} style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, fontSize: 12 }}>
              <div>
                <span className="mono" style={{ fontWeight: 600 }}>{inv.code}</span>
                <span className="mono" style={{ color: 'var(--n-label-3)', marginLeft: 8 }}>
                  {inv.used_count}/{inv.max_uses}
                </span>
              </div>
              <div style={{ display: 'flex', gap: 6 }}>
                <button className="btn btn-sm" onClick={() => copyText(inv.code)}>{copied === inv.code ? 'Copied' : 'Copy'}</button>
                {inv.active && (
                  <button className="btn btn-sm" onClick={async () => { await api.revokeInvite(inv.code); load(); }}>Revoke</button>
                )}
              </div>
            </div>
          ))}
        </div>
      </div>

      <form onSubmit={handleRedeem} className="card card-body">
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 12, flexWrap: 'wrap', gap: 8 }}>
          <div>
            <h2 className="card-title">Redeem Prepaid Voucher</h2>
            <p style={{ fontSize: 12.5, color: 'var(--n-label-3)' }}>Enter a single-use voucher code generated by your administrator. Whitespace and case are normalized automatically.</p>
          </div>
          <span className="pill-badge b-neutral mono">ACID Single-Use</span>
        </div>
        <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap' }}>
          <input
            className="input mono"
            style={{ flex: 1, minWidth: 220 }}
            value={code}
            onChange={(e) => setCode(e.target.value)}
            placeholder="NORN-PRO-XXXX-XXXX-XXXX"
            required
          />
          <button className="btn btn-primary" type="submit" disabled={busy}>
            {busy ? 'Redeeming...' : 'Redeem Code'}
          </button>
        </div>
      </form>

      <div className="card">
        <div className="card-head">
          <span className="card-title">Immutable Billing Ledger</span>
          <span className="pill-badge b-neutral mono">{data?.transactions.length ?? 0} entries</span>
        </div>
        <table className="data-table">
          <thead>
            <tr>
              <th>Timestamp</th>
              <th>Type</th>
              <th>Reference</th>
              <th>Delta</th>
              <th>Resulting Balance</th>
            </tr>
          </thead>
          <tbody>
            {(data?.transactions || []).map((tx) => (
              <tr key={tx.id}>
                <td className="mono" style={{ fontSize: 12 }}>{new Date(tx.created_at).toLocaleString()}</td>
                <td>
                  <span className={`pill-badge ${tx.delta_usd >= 0 ? 'b-ok' : 'b-neutral'}`}>
                    {tx.tx_type.replace('_', ' ')}
                  </span>
                </td>
                <td className="mono">{tx.reference}</td>
                <td className="mono" style={{ fontWeight: 600, color: tx.delta_usd >= 0 ? 'var(--n-green)' : 'var(--n-label)' }}>
                  {tx.delta_usd >= 0 ? `+$${tx.delta_usd.toFixed(2)}` : `-$${Math.abs(tx.delta_usd).toFixed(4)}`}
                </td>
                <td className="mono">${tx.balance_usd.toFixed(2)}</td>
              </tr>
            ))}
            {(!data || data.transactions.length === 0) && (
              <tr>
                <td colSpan={5} style={{ textAlign: 'center', color: 'var(--n-label-3)', padding: 28 }}>
                  No wallet transactions recorded yet. Redeem a voucher or complete an online top-up.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </>
  );
}
