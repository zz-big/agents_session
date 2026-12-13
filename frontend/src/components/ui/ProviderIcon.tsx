import openai from './assets/openai.svg';
import claude from './assets/claude.svg';
import { Icon } from './Icon.tsx';
import type { Provider } from '../../features/sessions/browser.ts';
export function providerName(provider: Provider): string {
  return provider === 'codex' ? 'Codex' : provider === 'claudecode' ? 'Claude Code' : provider;
}
export function ProviderIcon({ provider }: { provider: Provider }) {
  if (provider === 'unknown') return <Icon name="folder" />;
  return <img className="provider-icon" src={provider === 'codex' ? openai : claude} alt={providerName(provider)} title={providerName(provider)} />;
}
