import { ReactNode, useEffect, useState } from 'react';
import { UserProfile } from '../api/client';
import {
  getLocaleNativeName,
  LOCALE_OPTIONS,
  LocalePref,
  MessageKey,
  translateFor,
  useI18n,
} from '../i18n';
import { NornMark } from './Atmosphere';
import { LocaleSwitcher } from './LocaleSwitcher';
import { useToast } from './Toast';

export type ScreenId =
  | 'landing'
  | 'auth'
  | 'overview'
  | 'analytics'
  | 'logs'
  | 'playground'
  | 'models'
  | 'keys'
  | 'wallet'
  | 'redemption'
  | 'channels'
  | 'users'
  | 'security'
  | 'system'
  | 'settings';

interface NavEntry {
  id: ScreenId;
  labelKey: MessageKey;
  adminOnly?: boolean;
}

const NAV_GROUPS: Array<{ labelKey: MessageKey; items: NavEntry[] }> = [
  {
    labelKey: 'nav.group.monitor',
    items: [
      { id: 'overview', labelKey: 'nav.overview' },
      { id: 'analytics', labelKey: 'nav.analytics' },
      { id: 'logs', labelKey: 'nav.logs' },
    ],
  },
  {
    labelKey: 'nav.group.build',
    items: [
      { id: 'playground', labelKey: 'nav.playground' },
      { id: 'models', labelKey: 'nav.models' },
      { id: 'keys', labelKey: 'nav.keys' },
    ],
  },
  {
    labelKey: 'nav.group.billing',
    items: [
      { id: 'wallet', labelKey: 'nav.wallet' },
      { id: 'redemption', labelKey: 'nav.redemption', adminOnly: true },
    ],
  },
  {
    labelKey: 'nav.group.infra',
    items: [
      { id: 'channels', labelKey: 'nav.channels', adminOnly: true },
      { id: 'users', labelKey: 'nav.users', adminOnly: true },
      { id: 'security', labelKey: 'nav.security' },
      { id: 'system', labelKey: 'nav.system', adminOnly: true },
      { id: 'settings', labelKey: 'nav.settings', adminOnly: true },
    ],
  },
];

interface ShellProps {
  title: string;
  screen: ScreenId;
  mode: 'dark' | 'light';
  user: UserProfile;
  onNav: (s: ScreenId) => void;
  onToggleMode: () => void;
  onLogout: () => void;
  children: ReactNode;
}

export function Shell({ title, screen, mode, user, onNav, onToggleMode, onLogout, children }: ShellProps) {
  const { browserLocale, pref, setPref, t } = useI18n();
  const toast = useToast();
  const [cmdOpen, setCmdOpen] = useState(false);
  const [query, setQuery] = useState('');
  const isAdmin = user.role === 'root_admin' || user.role === 'admin';

  const visibleGroups = NAV_GROUPS.map((g) => ({
    label: t(g.labelKey),
    key: g.labelKey,
    items: g.items
      .filter((i) => !i.adminOnly || isAdmin)
      .map((i) => ({ id: i.id, label: t(i.labelKey) })),
  })).filter((g) => g.items.length > 0);

  const jumpItems: Array<[ScreenId, string]> = [
    ['landing', t('common.publicPortal')],
    ...visibleGroups.flatMap((g) => g.items.map((i) => [i.id, i.label] as [ScreenId, string])),
  ];

  const switchLocaleCmd = (next: LocalePref) => {
    setPref(next);
    setCmdOpen(false);
    setQuery('');
    const resolved = next === 'auto' ? browserLocale : next;
    const label =
      next === 'auto'
        ? translateFor(resolved, 'lang.autoWith', { lang: getLocaleNativeName(browserLocale) })
        : getLocaleNativeName(resolved);
    toast.info(translateFor(resolved, 'lang.switched', { lang: label }), 2800);
  };

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setCmdOpen((v) => !v);
      } else if (e.key === 'Escape') {
        setCmdOpen(false);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  const qLower = query.trim().toLowerCase();

  return (
    <div className="glass-shell">
      <aside className="glass-sidebar glass glass-thick">
        <div className="sb-brand">
          <div className="sb-brand-l" onClick={() => onNav('landing')}>
            <NornMark />
            <span className="brand-title">Norn API</span>
          </div>
          <span className="pill-badge b-neutral mono">v1.0</span>
        </div>

        {visibleGroups.map((g) => (
          <div key={g.key}>
            <div className="nav-group-label">{g.label}</div>
            <div className="nav-list">
              {g.items.map((item) => (
                <button key={item.id} className={`nav-item ${screen === item.id ? 'active' : ''}`} onClick={() => onNav(item.id)}>
                  <span>{item.label}</span>
                </button>
              ))}
            </div>
          </div>
        ))}

        <div className="sb-footer">
          <div style={{ minWidth: 0 }}>
            <div style={{ fontSize: 12.5, fontWeight: 600, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{user.username}</div>
            <div className="mono" style={{ fontSize: 11, color: 'var(--n-label-3)' }}>{user.role}</div>
          </div>
          <button className="btn btn-sm" onClick={onLogout}>{t('common.signOut')}</button>
        </div>
      </aside>

      <div className="stage-col">
        <header className="glass-topbar glass">
          <span className="topbar-title">{title}</span>
          <div className="topbar-right">
            <button className="cmd-pill" onClick={() => setCmdOpen(true)}>
              <span>{t('nav.jumpToView')}</span>
              <span className="kbd">⌘K</span>
            </button>
            <LocaleSwitcher />
            <button
              className="celestial-toggle"
              onClick={onToggleMode}
              aria-label={t('common.toggleTheme')}
              title={t('common.toggleTheme')}
            >
              <span className="celestial-thumb" />
            </button>
            <span className="pill-badge b-ok"><span className="beacon b-dot-ok" />{t('common.online')}</span>
          </div>
        </header>

        <main className="content-body">{children}</main>

        <nav className="ios-tabbar glass" aria-label="Mobile Navigation">
          {([
            ['overview', t('nav.mobile.home')],
            ['analytics', t('nav.mobile.stats')],
            ['wallet', t('nav.mobile.wallet')],
            ['keys', t('nav.mobile.keys')],
            ['security', t('nav.mobile.security')],
          ] as Array<[ScreenId, string]>).map(([id, lbl]) => (
            <button key={id} className={`ios-tab ${screen === id ? 'active' : ''}`} onClick={() => onNav(id)}>
              {lbl}
            </button>
          ))}
        </nav>
      </div>

      {cmdOpen && (
        <div className="cmd-overlay" onClick={() => setCmdOpen(false)}>
          <div className="cmd-dialog glass" onClick={(e) => e.stopPropagation()}>
            <input
              autoFocus
              className="cmd-input"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t('nav.cmdPlaceholder')}
            />
            <div style={{ padding: 8, maxHeight: 380, overflowY: 'auto' }}>
              {jumpItems
                .filter(([id, lbl]) => !qLower || lbl.toLowerCase().includes(qLower) || id.includes(qLower))
                .map(([id, lbl]) => (
                  <button key={id} className="cmd-item" onClick={() => { onNav(id); setCmdOpen(false); setQuery(''); }}>
                    <span>{lbl}</span>
                    <span className="kbd">{id}</span>
                  </button>
                ))}
              <button className="cmd-item" onClick={() => { onToggleMode(); setCmdOpen(false); }}>
                <span>{t('common.toggleTheme')}</span>
                <span className="kbd">{mode === 'dark' ? '☀' : '☾'}</span>
              </button>
              <div className="locale-sep" />
              <button
                className="cmd-item"
                onClick={() => switchLocaleCmd('auto')}
              >
                <span>{t('lang.label')}: {t('lang.autoWith', { lang: getLocaleNativeName(browserLocale) })}</span>
                <span className="kbd">{pref === 'auto' ? '✓' : 'AUTO'}</span>
              </button>
              {LOCALE_OPTIONS.filter(
                (o) => !qLower || o.nativeName.toLowerCase().includes(qLower) || o.code.toLowerCase().includes(qLower),
              ).map((o) => (
                <button key={o.code} className="cmd-item" onClick={() => switchLocaleCmd(o.code)}>
                  <span>{t('lang.label')}: {o.nativeName}</span>
                  <span className="kbd">{pref === o.code ? '✓' : o.shortLabel}</span>
                </button>
              ))}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
