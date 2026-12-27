import { useEffect, useState } from 'react';
import { api, UserProfile } from './api/client';
import { Atmosphere } from './components/Atmosphere';
import { ScreenId, Shell } from './components/Shell';
import { LandingPage } from './pages/LandingPage';
import { AuthSetupPage } from './pages/AuthSetupPage';
import { OverviewPage } from './pages/OverviewPage';
import { ChannelsPage } from './pages/ChannelsPage';
import { KeysPage } from './pages/KeysPage';
import { ModelsPage } from './pages/ModelsPage';
import { LogsPage } from './pages/LogsPage';
import { PlaygroundPage } from './pages/PlaygroundPage';
import { SettingsPage } from './pages/SettingsPage';

const TITLES: Record<ScreenId, string> = {
  landing: 'Norn API',
  auth: 'Authentication',
  overview: 'Overview',
  channels: 'Channels & Routing',
  keys: 'API Keys',
  models: 'Models & Pricing',
  logs: 'Usage Logs',
  playground: 'Playground',
  settings: 'System Settings',
};

export function App() {
  const [mode, setMode] = useState<'dark' | 'light'>('dark');
  const [screen, setScreen] = useState<ScreenId>('landing');
  const [initialized, setInitialized] = useState<boolean>(true);
  const [user, setUser] = useState<UserProfile | null>(null);
  const [pgModel, setPgModel] = useState('claude-sonnet-4-6');

  useEffect(() => {
    api.setupStatus()
      .then((st) => {
        setInitialized(st.initialized);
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
    if (!initialized || !user) {
      setScreen('auth');
    } else {
      setScreen('overview');
    }
  };

  const handleLogout = async () => {
    await api.logout().catch(() => {});
    setUser(null);
    setScreen('auth');
  };

  const renderPage = () => {
    switch (screen) {
      case 'channels':
        return <ChannelsPage />;
      case 'keys':
        return <KeysPage />;
      case 'models':
        return <ModelsPage onTryModel={(id) => { setPgModel(id); setScreen('playground'); }} />;
      case 'logs':
        return <LogsPage />;
      case 'playground':
        return <PlaygroundPage initialModel={pgModel} />;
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
        ) : screen === 'auth' || !user ? (
          <AuthSetupPage
            initialized={initialized}
            onAuthenticated={(u) => {
              setInitialized(true);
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
