import openai from './assets/openai.svg';
import claude from './assets/claude.svg';
import { Icon } from './Icon.tsx';
export function ProviderIcon({ provider }: { provider: 'codex' | 'claudecode' | 'unknown' }) {
  if (provider === 'unknown') return <Icon name="folder" />;
  return <img className="provider-icon" src={provider === 'codex' ? openai : claude} alt={provider === 'codex' ? 'Codex' : 'Claude Code'} />;
}
