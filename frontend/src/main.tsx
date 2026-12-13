import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { App } from './app/App.tsx';
import { createDesktopClient } from './bridge/desktop.ts';
import './app/desktop.css';

const root = document.getElementById('root');
if (!root) throw new Error('desktop: missing mount point');
const client = createDesktopClient();
createRoot(root).render(<StrictMode><App client={client} /></StrictMode>);
