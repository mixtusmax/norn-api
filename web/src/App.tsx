import { useEffect, useState } from 'react';
import { api, SetupStatus, UserProfile } from './api/client';
import { Atmosphere } from './components/Atmosphere';
import { ScreenId, Shell } from './components/Shell';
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

const TITLES: Record<ScreenId, string> = {
  landing: 'Norn API',
  auth: 'Authentication',
  overview: 'Overview',
  analytics: 'Usage Analytics',
  logs: 'Usage Logs',
  playground: 'Playground',
  models: 'Model Plaza',
  keys: 'API Keys',
  wallet: 'Wallet & Billing',
  redemption: 'Redemption Codes',
  channels: 'All Channels & Routing',
  users: 'Users & Groups',
  security: 'Account Security',
  system: 'System & Protocols',
  settings: 'System Settings',
};

export function App() {
  const [mode, setMode] = useState<'dark' | 'light'>('dark');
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
            onAuthenticated={(u) => {
              setSetupInfo((prev) => ({ ...prev, initialized: true }));
              setUser(u);
              setScreen('overview');
            }}
            onBackLanding={() => setScreen('landing')}
          />
        ) : (
          <Shell
            title={TITLES[screen]}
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
