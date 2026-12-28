import { useEffect, useState } from 'react';
import { api, SetupStatus, UserProfile } from './api/client';
import { Atmosphere } from './components/Atmosphere';
import { ScreenId, Shell } from './components/Shell';
import { useToast } from './components/Toast';
import { MessageKey, useI18n } from './i18n';
import { LandingPage } from './pages/LandingPage';
import { AuthSetupPage } from './pages/AuthSetupPage';
import { OverviewPage } from './pages/OverviewPage';
import { AnalyticsPage } from './pages/AnalyticsPage';
import { ChannelsPage } from './pages/ChannelsPage';
import { KeysPage } from './pages/KeysPage';
import { ModelsPage } from './pages/ModelsPage';
import { LogsPage } from './pages/LogsPage';
import { PlaygroundPage } from './pages/PlaygroundPage';
import { WalletPage } from './pages/WalletPage';
import { RedemptionPage } from './pages/RedemptionPage';
import { UsersPage } from './pages/UsersPage';
import { SecurityPage } from './pages/SecurityPage';
import { SystemPage } from './pages/SystemPage';
import { SettingsPage } from './pages/SettingsPage';

const TITLE_KEYS: Record<ScreenId, MessageKey> = {
  landing: 'nav.landing',
  auth: 'nav.auth',
  overview: 'nav.overview',
  analytics: 'nav.analytics',
  logs: 'nav.logs',
  playground: 'nav.playground',
  models: 'nav.models',
  keys: 'nav.keys',
  wallet: 'nav.wallet',
  redemption: 'nav.redemption',
  channels: 'nav.channelsTitle',
  users: 'nav.users',
  security: 'nav.security',
  system: 'nav.system',
  settings: 'nav.settings',
};

function readInitialTheme(): 'dark' | 'light' {
  try {
    const saved = window.localStorage.getItem('norn_theme');
    if (saved === 'light' || saved === 'dark') return saved;
  } catch {
    // ignore storage errors
  }
  return 'dark';
}

export function App() {
  const { t } = useI18n();
  const toast = useToast();
  const [mode, setMode] = useState<'dark' | 'light'>(readInitialTheme);
  const [screen, setScreen] = useState<ScreenId>('landing');
  const [setupInfo, setSetupInfo] = useState<SetupStatus>({
    initialized: true,
    site_name: 'Norn API',
    allow_self_registration: false,
    require_invite_code: false,
    oauth_providers: [],
    stripe_enabled: false,
  });
  const [user, setUser] = useState<UserProfile | null>(null);
  const [pgModel, setPgModel] = useState('claude-sonnet-4-6');
  const [channelPresetId, setChannelPresetId] = useState('');

  useEffect(() => {
    document.documentElement.setAttribute('data-mode', mode);
    try {
      window.localStorage.setItem('norn_theme', mode);
    } catch {
      // ignore storage errors
    }
  }, [mode]);

  const refreshSetupStatus = () =>
    api.setupStatus().then((st) => {
      setSetupInfo(st);
      return st;
    });

  useEffect(() => {
    refreshSetupStatus()
      .then((st) => {
        if (!st.initialized) {
          setScreen('auth');
          return;
        }
        return api.me().then((r) => setUser(r.user)).catch(() => setUser(null));
      })
      .catch(() => {});
  }, []);

  const toggleMode = () => setMode((m) => (m === 'dark' ? 'light' : 'dark'));

  const handleEnterConsole = () => {
    if (!setupInfo.initialized || !user) {
      refreshSetupStatus().catch(() => {});
      setScreen('auth');
    } else {
      setScreen('overview');
    }
  };

  const handleLogout = async () => {
    await api.logout().catch(() => {});
    setUser(null);
    await refreshSetupStatus().catch(() => {});
    toast.info(t('auth.logoutToast'));
    setScreen('auth');
  };

  const renderPage = () => {
    switch (screen) {
      case 'analytics':
        return <AnalyticsPage />;
      case 'channels':
        return <ChannelsPage initialProviderId={channelPresetId} />;
      case 'keys':
        return <KeysPage />;
      case 'models':
        return (
          <ModelsPage
            isAdmin={user?.role === 'root_admin' || user?.role === 'admin'}
            authenticated={Boolean(user)}
            onTryModel={(id) => { setPgModel(id); setScreen('playground'); }}
            onConfigureProvider={(pid) => { setChannelPresetId(pid); setScreen('channels'); }}
          />
        );
      case 'logs':
        return <LogsPage />;
      case 'playground':
        return <PlaygroundPage initialModel={pgModel} />;
      case 'wallet':
        return <WalletPage />;
      case 'redemption':
        return <RedemptionPage />;
      case 'users':
        return <UsersPage />;
      case 'security':
        return <SecurityPage />;
      case 'system':
        return <SystemPage />;
      case 'settings':
        return <SettingsPage />;
      default:
        return <OverviewPage onNav={setScreen} />;
    }
  };

  return (
    <div className="norn-app" data-mode={mode}>
      <Atmosphere mode={mode} />
      <div className="app-mount">
        {screen === 'landing' ? (
          <LandingPage
            authenticated={Boolean(user)}
            onEnterConsole={handleEnterConsole}
            onNav={setScreen}
            onToggleMode={toggleMode}
          />
        ) : screen === 'models' && !user ? (
          <ModelsPage
            isAdmin={false}
            publicView={true}
            authenticated={false}
            onTryModel={(id) => { setPgModel(id); setScreen('auth'); }}
            onNav={setScreen}
            onToggleMode={toggleMode}
          />
        ) : screen === 'auth' || !user ? (
          <AuthSetupPage
            setupInfo={setupInfo}
            onAuthenticated={(u, isSetup) => {
              setSetupInfo((prev) => ({ ...prev, initialized: true }));
              setUser(u);
              toast.success(
                isSetup
                  ? t('auth.setupSuccessToast')
                  : t('auth.welcomeToast', { user: u.username }),
              );
              setScreen('overview');
            }}
            onBackLanding={() => setScreen('landing')}
          />
        ) : (
          <Shell
            title={t(TITLE_KEYS[screen])}
            screen={screen}
            mode={mode}
            user={user}
            onNav={setScreen}
            onToggleMode={toggleMode}
            onLogout={handleLogout}
          >
            {renderPage()}
          </Shell>
        )}
      </div>
    </div>
  );
}
