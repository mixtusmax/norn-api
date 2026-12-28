import { FormEvent, useEffect, useState } from 'react';
import { api, APIKeyItem } from '../api/client';
import { useToast } from '../components/Toast';
import { useI18n } from '../i18n';

export function KeysPage() {
  const { t, trErr } = useI18n();
  const toast = useToast();
  const [items, setItems] = useState<APIKeyItem[]>([]);
  const [name, setName] = useState('');
  const [models, setModels] = useState('*');
  const [capUSD, setCapUSD] = useState(50);
  const [rpm, setRpm] = useState(120);
  const [rawSecret, setRawSecret] = useState('');
  const [err, setErr] = useState('');

  const load = () => api.keys().then((r) => setItems(r.items)).catch((e) => setErr(trErr(e.message)));
  useEffect(() => { load(); }, []);

  const create = async (e: FormEvent) => {
    e.preventDefault();
    setErr('');
    try {
      const res = await api.createKey({
        name,
        tenant_group: 'enterprise',
        allowed_models: models.split(',').map((s) => s.trim()).filter(Boolean),
        cap_usd: capUSD,
        rpm_limit: rpm,
      });
      setRawSecret(res.raw_secret);
      setName('');
      toast.success(t('keys.toastCreated'));
      load();
    } catch (ex) {
      const msg = trErr((ex as Error).message);
      setErr(msg);
      toast.error(msg);
    }
  };

  const revoke = async (id: string) => {
    try {
      await api.revokeKey(id);
      toast.info(t('keys.toastRevoked'));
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
          <h1 className="page-title">{t('nav.keys')}</h1>
          <p className="page-desc">{t('keys.desc')}</p>
        </div>
      </div>

      {err && <div className="err-banner">{err}</div>}

      {rawSecret && (
        <div className="card card-body" style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
          <div>
            <div style={{ fontSize: 12, color: 'var(--n-label-2)' }}>{t('keys.copyNotice')}</div>
            <div className="mono" style={{ fontWeight: 600, marginTop: 4 }}>{rawSecret}</div>
          </div>
          <button
            className="btn btn-sm"
            onClick={() => {
              navigator.clipboard?.writeText(rawSecret).catch(() => {});
              toast.success(t('common.copiedToast'), 2200);
              setRawSecret('');
            }}
          >
            {t('keys.copyDismiss')}
          </button>
        </div>
      )}

      <form onSubmit={create} className="card card-body" style={{ display: 'flex', gap: 10, flexWrap: 'wrap', alignItems: 'flex-end' }}>
        <div className="field"><label className="field-label">{t('keys.keyName')}</label><input className="input" required value={name} onChange={(e) => setName(e.target.value)} placeholder="prod-agents" /></div>
        <div className="field"><label className="field-label">{t('keys.allowedModels')}</label><input className="input mono" value={models} onChange={(e) => setModels(e.target.value)} /></div>
        <div className="field"><label className="field-label">{t('keys.capUsd')}</label><input className="input mono" style={{ width: 130 }} type="number" min={0} step="0.01" value={capUSD} onChange={(e) => setCapUSD(Number(e.target.value))} /></div>
        <div className="field"><label className="field-label">{t('keys.rpm')}</label><input className="input mono" style={{ width: 90 }} type="number" min={1} value={rpm} onChange={(e) => setRpm(Number(e.target.value))} /></div>
        <button className="btn btn-primary" type="submit">{t('keys.createBtn')}</button>
      </form>

      <div className="card">
        <table className="data-table">
          <thead>
            <tr>
              <th>{t('keys.keyName')}</th>
              <th>{t('keys.prefix')}</th>
              <th>{t('common.models')}</th>
              <th>{t('keys.spendCap')}</th>
              <th>{t('keys.rpm')}</th>
              <th>{t('common.status')}</th>
              <th>{t('common.actions')}</th>
            </tr>
          </thead>
          <tbody>
            {items.map((k) => (
              <tr key={k.id}>
                <td style={{ fontWeight: 600 }}>{k.name}</td>
                <td className="mono" style={{ fontSize: 12 }}>{k.prefix}</td>
                <td className="mono" style={{ fontSize: 12 }}>{k.allowed_models.join(', ')}</td>
                <td className="mono">${k.spent_usd.toFixed(4)} / {k.cap_usd > 0 ? `$${k.cap_usd.toFixed(2)}` : t('common.unlimited')}</td>
                <td className="mono">{k.rpm_limit}</td>
                <td><span className={`pill-badge ${k.active ? 'b-ok' : 'b-neutral'}`}>{k.active ? t('common.active') : t('common.revoked')}</span></td>
                <td>{k.active && <button className="btn btn-sm" onClick={() => revoke(k.id)}>{t('common.revoke')}</button>}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  );
}
