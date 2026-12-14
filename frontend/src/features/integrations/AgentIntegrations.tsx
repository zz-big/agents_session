import './integrations.css';
import type { ReactNode } from 'react';
import { AgentIcon } from '../../components/ui/AgentIcon.tsx';
import { Icon } from '../../components/ui/Icon.tsx';
import type { IntegrationState } from '../../domain/integration.ts';
import { labels } from '../../lib/i18n.ts';
import { actionKey, type IntegrationAction, type IntegrationGateway } from './integrations.ts';
import { useIntegrations, type IntegrationsState } from './useIntegrations.ts';

const skillNotes: Readonly<Partial<Record<IntegrationState, string>>> = { foreign: labels.foreignSkill, unsupported: labels.skillUnsupported };
const commandNotes: Readonly<Partial<Record<IntegrationState, string>>> = { unsupported: labels.commandUnsupported };

function Row({ icon, name, detail, note, children }: { icon: ReactNode; name: string; detail: string; note: string | undefined; children?: ReactNode }) {
  return <li className="list-row">
    {icon}
    <span className="list-text"><span>{name}</span>{detail && <small title={detail}>{detail}</small>}</span>
    {note && <span className="integration-note muted">{note}</span>}
    {children && <span className="integration-actions">{children}</span>}
  </li>;
}

export function IntegrationList({ state, onApply, onRetry }: { state: IntegrationsState; onApply: (action: IntegrationAction) => void; onRetry: () => void }) {
  if (state.phase === 'loading') return <p className="muted" role="status">{labels.loading}</p>;
  if (state.phase === 'failed') return <p role="alert">{state.error.message} <button onClick={onRetry}>{labels.retry}</button></p>;
  const { command, skills } = state.value;
  const button = (action: IntegrationAction, label: string) =>
    <button className="row-button" disabled={state.busy !== null} aria-busy={state.busy === actionKey(action)} onClick={() => onApply(action)}>{label}</button>;
  return <div className="integrations">
    {state.error && <p className="integration-error" role="alert">{state.error.message}</p>}
    <ul className="list-card">
      <Row icon={<Icon name="terminal" />} name={labels.command} detail={command.path} note={commandNotes[command.state]} />
    </ul>
    <ul className="list-card">
      {skills.map(skill => <Row key={skill.agent} icon={<AgentIcon agent={skill.agent} />} name={skill.displayName} detail={skill.path} note={skillNotes[skill.state]}>
        {skill.state === 'absent' && button({ kind: 'installSkill', agent: skill.agent }, labels.install)}
        {skill.state === 'outdated' && button({ kind: 'installSkill', agent: skill.agent }, labels.update)}
        {(skill.state === 'installed' || skill.state === 'outdated') && button({ kind: 'removeSkill', agent: skill.agent }, labels.remove)}
      </Row>)}
    </ul>
  </div>;
}

export function AgentIntegrations({ gateway }: { gateway: IntegrationGateway }) {
  const { state, apply, retry } = useIntegrations(gateway);
  return <IntegrationList state={state} onApply={apply} onRetry={retry} />;
}
