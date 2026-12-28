import { FormEvent, useEffect, useState } from 'react';
import { api, VoucherItem } from '../api/client';
import { useToast } from '../components/Toast';
import { MessageKey, useI18n } from '../i18n';

const PRESETS = [10, 50, 100, 500];

const STATUS_KEYS: Record<'all' | 'unused' | 'redeemed' | 'voided', MessageKey> = {
  all: 'redemption.filter.all',
  unused: 'redemption.filter.unused',
  redeemed: 'redemption.filter.redeemed',
  voided: 'redemption.filter.voided',
};

export function RedemptionPage() {
  const { t, trErr } = useI18n();
  const toast = useToast();
  const [status, setStatus] = useState<'all' | 'unused' | 'redeemed' | 'voided'>('all');
  const [items, setItems] = useState<VoucherItem[]>([]);
  const [prefix, setPrefix] = useState('NORN-PRO');
  const [valueUSD, setValueUSD] = useState(50);
  const [quantity, setQuantity] = useState(5);
  const [copied, setCopied] = useState('');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const [okMsg, setOkMsg] = useState('');

  const load = (st = status) => {
    api.vouchers(st).then((r) => setItems(r.items)).catch((e) => setErr(trErr(e.message)));
  };

  useEffect(() => { load(status); }, [status]);

  const handleGenerate = async (e: FormEvent) => {
    e.preventDefault();
    setErr('');
    setOkMsg('');
    setBusy(true);
    try {
      const res = await api.createVouchers({ prefix, value_usd: Number(valueUSD), quantity: Number(quantity) });
      const msg = t('redemption.toastGenerated', {
        count: res.items.length,
        val: Number(valueUSD).toFixed(2),
      });
      setOkMsg(msg);
      toast.success(msg);
      load(status);
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
    } finally {
      setBusy(false);
    }
  };

  const handleVoid = async (code: string) => {
    setErr('');
    try {
      await api.voidVoucher(code);
      toast.info(t('redemption.toastVoided', { code }));
      load(status);
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
    }
  };

  const copyCode = (code: string) => {
    navigator.clipboard?.writeText(code).catch(() => {});
    setCopied(code);
    toast.success(t('common.copiedToast'), 2200);
    setTimeout(() => setCopied(''), 1400);
  };

  const voucherStatusLabel = (st: string) => {
    if (st === 'unused') return t('redemption.filter.unused');
    if (st === 'redeemed') return t('redemption.filter.redeemed');
    if (st === 'voided') return t('redemption.filter.voided');
    return st;
  };

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">{t('nav.redemption')}</h1>
          <p className="page-desc">{t('redemption.desc')}</p>
        </div>
        <div className="segmented" role="tablist" aria-label={t('nav.redemption')}>
          {(['all', 'unused', 'redeemed', 'voided'] as const).map((s) => (
            <button key={s} className={`seg-btn ${status === s ? 'active' : ''}`} onClick={() => setStatus(s)}>
              {t(STATUS_KEYS[s])}
            </button>
          ))}
        </div>
      </div>

      {err && <div className="err-banner">{err}</div>}
      {okMsg && <div className="ok-banner">{okMsg}</div>}

      <form onSubmit={handleGenerate} className="card card-body">
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 14, flexWrap: 'wrap', gap: 10 }}>
          <h2 className="card-title">{t('redemption.batchTitle')}</h2>
          <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
            {PRESETS.map((p) => (
              <button
                type="button"
                key={p}
                className={`btn btn-sm ${valueUSD === p ? 'btn-primary' : ''}`}
                onClick={() => setValueUSD(p)}
              >
                ${p}
              </button>
            ))}
          </div>
        </div>
        <div className="form-grid">
          <div className="field">
            <label className="field-label">{t('redemption.prefix')}</label>
            <input className="input mono" value={prefix} onChange={(e) => setPrefix(e.target.value)} maxLength={16} required />
          </div>
          <div className="field">
            <label className="field-label">{t('redemption.denomination')}</label>
            <input className="input mono" type="number" min={0.01} step="0.01" max={100000} value={valueUSD} onChange={(e) => setValueUSD(Number(e.target.value))} required />
          </div>
          <div className="field">
            <label className="field-label">{t('redemption.quantity')}</label>
            <input className="input mono" type="number" min={1} max={50} value={quantity} onChange={(e) => setQuantity(Number(e.target.value))} required />
          </div>
          <div className="field" style={{ justifyContent: 'flex-end' }}>
            <button className="btn btn-primary" type="submit" disabled={busy} style={{ height: 36 }}>
              {busy ? t('redemption.generating') : t('redemption.generateBtn', { count: quantity })}
            </button>
          </div>
        </div>
      </form>

      <div className="card">
        <div className="card-head">
          <span className="card-title">{t('redemption.issuedTitle')}</span>
          <span className="pill-badge b-neutral mono">{t('redemption.shownCount', { count: items.length })}</span>
        </div>
        <table className="data-table">
          <thead>
            <tr>
              <th>{t('redemption.colCode')}</th>
              <th>{t('redemption.colValue')}</th>
              <th>{t('common.status')}</th>
              <th>{t('redemption.colIssuedBy')}</th>
              <th>{t('redemption.colRedeemedBy')}</th>
              <th>{t('common.actions')}</th>
            </tr>
          </thead>
          <tbody>
            {items.map((v) => (
              <tr key={v.code}>
                <td className="mono" style={{ fontWeight: 600 }}>{v.code}</td>
                <td className="mono">${v.value_usd.toFixed(2)}</td>
                <td>
                  <span className={`pill-badge ${v.status === 'unused' ? 'b-ok' : v.status === 'redeemed' ? 'b-neutral' : 'b-err'}`}>
                    {voucherStatusLabel(v.status)}
                  </span>
                </td>
                <td className="mono">{v.created_by}</td>
                <td className="mono" style={{ color: 'var(--n-label-2)' }}>{v.redeemed_by || '—'}</td>
                <td>
                  <div style={{ display: 'flex', gap: 6 }}>
                    <button className="btn btn-sm" onClick={() => copyCode(v.code)}>
                      {copied === v.code ? t('common.copied') : t('common.copy')}
                    </button>
                    {v.status === 'unused' && (
                      <button className="btn btn-sm" onClick={() => handleVoid(v.code)}>{t('redemption.void')}</button>
                    )}
                  </div>
                </td>
              </tr>
            ))}
            {items.length === 0 && (
              <tr>
                <td colSpan={6} style={{ textAlign: 'center', color: 'var(--n-label-3)', padding: 28 }}>
                  {t('redemption.empty', { status: t(STATUS_KEYS[status]) })}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </>
  );
}
