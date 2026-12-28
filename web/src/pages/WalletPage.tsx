import { FormEvent, useEffect, useState } from 'react';
import { api, InviteCodeItem, PaymentOrderItem, WalletOverview } from '../api/client';
import { useToast } from '../components/Toast';
import { MessageKey, useI18n } from '../i18n';

const GROUP_RATE_KEYS: Record<string, MessageKey> = {
  default: 'wallet.rate.default',
  pro: 'wallet.rate.pro',
  enterprise: 'wallet.rate.enterprise',
  vip: 'wallet.rate.vip',
};

const TOPUP_PRESETS = [10, 25, 50, 100];

export function WalletPage() {
  const { t, trErr, formatDateTime } = useI18n();
  const toast = useToast();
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
    api.wallet().then(setData).catch((e) => setErr(trErr(e.message)));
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
      const msg = t('wallet.toastRedeemed', {
        ref: res.transaction.reference,
        delta: res.transaction.delta_usd.toFixed(2),
        bal: res.balance_usd.toFixed(2),
      });
      setOkMsg(msg);
      toast.success(msg);
      load();
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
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
      const msg = t('wallet.toastOrderCreated', {
        id: res.order.id,
        amount: res.order.amount_usd.toFixed(2),
      });
      setOkMsg(msg);
      toast.success(msg);
      load();
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
    } finally {
      setBusy(false);
    }
  };

  const handleCreateInvite = async () => {
    setErr('');
    setOkMsg('');
    try {
      const inv = await api.createInvite(Number(inviteMaxUses) || 1);
      const msg = t('wallet.toastInviteCreated', { code: inv.code, max: inv.max_uses });
      setOkMsg(msg);
      toast.success(msg);
      load();
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
    }
  };

  const handleRevokeInvite = async (invCode: string) => {
    try {
      await api.revokeInvite(invCode);
      toast.info(t('wallet.toastInviteRevoked', { code: invCode }));
      load();
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
    }
  };

  const copyText = (val: string) => {
    navigator.clipboard?.writeText(val).catch(() => {});
    setCopied(val);
    toast.success(t('common.copiedToast'), 2200);
    setTimeout(() => setCopied(''), 1400);
  };

  const groupKey = GROUP_RATE_KEYS[data?.tenant_group || 'default'] || 'wallet.rate.default';

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">{t('nav.wallet')}</h1>
          <p className="page-desc">{t('wallet.desc')}</p>
        </div>
        <div className="head-actions">
          <a className="btn" style={{ textDecoration: 'none' }} href="/api/v1/wallet/export?format=csv" download="norn-wallet-ledger.csv">
            {t('common.exportCsv')}
          </a>
          <a className="btn" style={{ textDecoration: 'none' }} href="/api/v1/wallet/export?format=json" download="norn-wallet-ledger.json">
            {t('common.exportJson')}
          </a>
          <button className="btn" onClick={load}>{t('wallet.refreshLedger')}</button>
        </div>
      </div>

      {err && <div className="err-banner">{err}</div>}
      {okMsg && <div className="ok-banner">{okMsg}</div>}

      <div className="kpi-grid">
        <div className="kpi-card">
          <span className="kpi-label">{t('wallet.availableBalance')}</span>
          <span className="kpi-val">${(data?.balance_usd ?? 0).toFixed(2)}</span>
          <span className="kpi-sub">{t('wallet.atomicCredit')}</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">{t('wallet.cumulativeSpend')}</span>
          <span className="kpi-val">${(data?.spent_usd ?? 0).toFixed(4)}</span>
          <span className="kpi-sub">{t('wallet.settledCalls')}</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">{t('wallet.monthlyCap')}</span>
          <span className="kpi-val">{data && data.quota_usd > 0 ? `$${data.quota_usd.toFixed(2)}` : t('common.unlimited')}</span>
          <span className="kpi-sub">{t('wallet.spendCeiling')}</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">{t('wallet.tenantTier')}</span>
          <span className="kpi-val" style={{ textTransform: 'capitalize' }}>{data?.tenant_group || 'default'}</span>
          <span className="kpi-sub">{t(groupKey)}</span>
        </div>
      </div>

      <div className="two-col">
        <form onSubmit={handleTopup} className="card card-body" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
            <h2 className="card-title">{t('wallet.onlineTopup')}</h2>
            <span className={`pill-badge ${stripeEnabled ? 'b-ok' : 'b-neutral'} mono`}>
              {stripeEnabled ? t('wallet.stripeLive') : t('wallet.webhookMode')}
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
              {stripeEnabled
                ? t('wallet.payBtn', { amount: topupAmount })
                : t('wallet.createOrderBtn', { amount: topupAmount })}
            </button>
          </div>
          {orders.length > 0 && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6, paddingTop: 8, borderTop: '0.5px solid var(--n-sep)' }}>
              <span style={{ fontSize: 11.5, color: 'var(--n-label-3)' }}>{t('wallet.recentOrders')}</span>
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
            <h2 className="card-title">{t('wallet.invitesTitle')}</h2>
            <span className="pill-badge b-neutral mono">{t('wallet.codesCount', { count: invites.length })}</span>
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
            />
            <button type="button" className="btn btn-primary" style={{ flex: 1 }} onClick={handleCreateInvite}>
              {t('wallet.genInvite')}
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
                <button className="btn btn-sm" onClick={() => copyText(inv.code)}>
                  {copied === inv.code ? t('common.copied') : t('common.copy')}
                </button>
                {inv.active && (
                  <button className="btn btn-sm" onClick={() => handleRevokeInvite(inv.code)}>{t('common.revoke')}</button>
                )}
              </div>
            </div>
          ))}
        </div>
      </div>

      <form onSubmit={handleRedeem} className="card card-body">
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 12, flexWrap: 'wrap', gap: 8 }}>
          <div>
            <h2 className="card-title">{t('wallet.redeemTitle')}</h2>
            <p style={{ fontSize: 12.5, color: 'var(--n-label-3)' }}>{t('wallet.redeemDesc')}</p>
          </div>
          <span className="pill-badge b-neutral mono">{t('wallet.acidBadge')}</span>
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
            {busy ? t('wallet.redeeming') : t('wallet.redeemBtn')}
          </button>
        </div>
      </form>

      <div className="card">
        <div className="card-head">
          <span className="card-title">{t('wallet.ledgerTitle')}</span>
          <span className="pill-badge b-neutral mono">{t('wallet.entriesCount', { count: data?.transactions.length ?? 0 })}</span>
        </div>
        <table className="data-table">
          <thead>
            <tr>
              <th>{t('common.timestamp')}</th>
              <th>{t('wallet.colType')}</th>
              <th>{t('wallet.colRef')}</th>
              <th>{t('wallet.colDelta')}</th>
              <th>{t('wallet.colBalance')}</th>
            </tr>
          </thead>
          <tbody>
            {(data?.transactions || []).map((tx) => (
              <tr key={tx.id}>
                <td className="mono" style={{ fontSize: 12 }}>{formatDateTime(tx.created_at)}</td>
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
                  {t('wallet.emptyLedger')}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </>
  );
}
