import { FormEvent, useEffect, useState } from 'react';
import { api, VoucherItem } from '../api/client';

const PRESETS = [10, 50, 100, 500];

export function RedemptionPage() {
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
    api.vouchers(st).then((r) => setItems(r.items)).catch((e) => setErr(e.message));
  };

  useEffect(() => { load(status); }, [status]);

  const handleGenerate = async (e: FormEvent) => {
    e.preventDefault();
    setErr('');
    setOkMsg('');
    setBusy(true);
    try {
      const res = await api.createVouchers({ prefix, value_usd: Number(valueUSD), quantity: Number(quantity) });
      setOkMsg(`Generated ${res.items.length} CSPRNG voucher code(s) worth $${Number(valueUSD).toFixed(2)} each.`);
      load(status);
    } catch (ex) {
      setErr((ex as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const handleVoid = async (code: string) => {
    setErr('');
    try {
      await api.voidVoucher(code);
      load(status);
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  const copyCode = (code: string) => {
    navigator.clipboard?.writeText(code).catch(() => {});
    setCopied(code);
    setTimeout(() => setCopied(''), 1400);
  };

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">Redemption Codes</h1>
          <p className="page-desc">Generate cryptographically random 60-bit single-use prepaid vouchers and monitor redemption status.</p>
        </div>
        <div className="segmented" role="tablist" aria-label="Voucher status filter">
          {(['all', 'unused', 'redeemed', 'voided'] as const).map((s) => (
            <button key={s} className={`seg-btn ${status === s ? 'active' : ''}`} onClick={() => setStatus(s)} style={{ textTransform: 'capitalize' }}>
              {s}
            </button>
          ))}
        </div>
      </div>

      {err && <div className="err-banner">{err}</div>}
      {okMsg && <div className="ok-banner">{okMsg}</div>}

      <form onSubmit={handleGenerate} className="card card-body">
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 14, flexWrap: 'wrap', gap: 10 }}>
          <h2 className="card-title">Generate Voucher Batch</h2>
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
            <label className="field-label">Code Prefix</label>
            <input className="input mono" value={prefix} onChange={(e) => setPrefix(e.target.value)} maxLength={16} required />
          </div>
          <div className="field">
            <label className="field-label">Denomination (USD)</label>
            <input className="input mono" type="number" min={0.01} step="0.01" max={100000} value={valueUSD} onChange={(e) => setValueUSD(Number(e.target.value))} required />
          </div>
          <div className="field">
            <label className="field-label">Batch Quantity (1–50)</label>
            <input className="input mono" type="number" min={1} max={50} value={quantity} onChange={(e) => setQuantity(Number(e.target.value))} required />
          </div>
          <div className="field" style={{ justifyContent: 'flex-end' }}>
            <button className="btn btn-primary" type="submit" disabled={busy} style={{ height: 36 }}>
              {busy ? 'Generating...' : `Generate ${quantity} Voucher${quantity > 1 ? 's' : ''}`}
            </button>
          </div>
        </div>
      </form>

      <div className="card">
        <div className="card-head">
          <span className="card-title">Issued Vouchers</span>
          <span className="pill-badge b-neutral mono">{items.length} shown</span>
        </div>
        <table className="data-table">
          <thead>
            <tr>
              <th>Voucher Code</th>
              <th>Value</th>
              <th>Status</th>
              <th>Issued By</th>
              <th>Redeemed By</th>
              <th>Actions</th>
            </tr>
          </thead>
          <tbody>
            {items.map((v) => (
              <tr key={v.code}>
                <td className="mono" style={{ fontWeight: 600 }}>{v.code}</td>
                <td className="mono">${v.value_usd.toFixed(2)}</td>
                <td>
                  <span className={`pill-badge ${v.status === 'unused' ? 'b-ok' : v.status === 'redeemed' ? 'b-neutral' : 'b-err'}`}>
                    {v.status}
                  </span>
                </td>
                <td className="mono">{v.created_by}</td>
                <td className="mono" style={{ color: 'var(--n-label-2)' }}>{v.redeemed_by || '—'}</td>
                <td>
                  <div style={{ display: 'flex', gap: 6 }}>
                    <button className="btn btn-sm" onClick={() => copyCode(v.code)}>
                      {copied === v.code ? 'Copied ✓' : 'Copy'}
                    </button>
                    {v.status === 'unused' && (
                      <button className="btn btn-sm" onClick={() => handleVoid(v.code)}>Void</button>
                    )}
                  </div>
                </td>
              </tr>
            ))}
            {items.length === 0 && (
              <tr>
                <td colSpan={6} style={{ textAlign: 'center', color: 'var(--n-label-3)', padding: 28 }}>
                  No vouchers match the "{status}" filter.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </>
  );
}
