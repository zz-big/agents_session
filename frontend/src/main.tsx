import './components/ui/tokens.css';
import './components/ui/base.css';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { App } from './app/App.tsx';
import { takeReopenSettings } from './app/preferences.ts';
import { ErrorBoundary, NoticeStack, reportUncaught } from './app/NoticeStack.tsx';
import { labels, locale, windows } from './lib/i18n.ts';
import { createDesktopClient } from './bridge/desktop.ts';

const root = document.getElementById('root');
if (!root) throw new Error('desktop: missing mount point');
const client = createDesktopClient();
document.documentElement.lang = locale;
document.documentElement.classList.toggle('windows', windows);
const settingsAtStart = takeReopenSettings(window.localStorage);
reportUncaught(window);
createRoot(root).render(<StrictMode>
  <ErrorBoundary fallback={error => <div className="app-crash" role="alert"><p>{labels.appFailed}</p><p className="muted">{error.message}</p><button onClick={() => window.location.reload()}>{labels.reloadApp}</button></div>}>
    <App client={client} storage={window.localStorage} reload={() => window.location.reload()} settingsAtStart={settingsAtStart} />
  </ErrorBoundary>
  <NoticeStack />
</StrictMode>);
