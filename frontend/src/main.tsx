import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { App } from './app/App.tsx';
import { ErrorBoundary, NoticeStack, reportUncaught } from './app/NoticeStack.tsx';
import labels from '../../i18n/desktop.zh-CN.json' with { type: 'json' };
import { createDesktopClient } from './bridge/desktop.ts';
import './app/desktop.css';

const root = document.getElementById('root');
if (!root) throw new Error('desktop: missing mount point');
const client = createDesktopClient();
reportUncaught(window);
createRoot(root).render(<StrictMode>
  <ErrorBoundary fallback={error => <div className="app-crash" role="alert"><p>{labels.appFailed}</p><p className="muted">{error.message}</p><button onClick={() => window.location.reload()}>{labels.reloadApp}</button></div>}>
    <App client={client} />
  </ErrorBoundary>
  <NoticeStack />
</StrictMode>);
