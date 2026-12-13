import { createContext, useContext } from 'react';
import openai from './assets/openai.svg';
import claude from './assets/claude.svg';
import opencode from './assets/opencode.svg';
import { Icon } from './Icon.tsx';

export type AgentName = Readonly<{ agent: string; displayName: string }>;
export const AgentNames = createContext<ReadonlyMap<string, string>>(new Map());
const brandIcons: Readonly<Record<string, string>> = { codex: openai, claudecode: claude, opencode };

export function agentNameMap(agents: readonly AgentName[]): ReadonlyMap<string, string> {
  return new Map(agents.map(a => [a.agent, a.displayName]));
}
export function agentName(names: ReadonlyMap<string, string>, agent: string): string {
  return names.get(agent) ?? agent;
}
export function useAgentName(agent: string): string { return agentName(useContext(AgentNames), agent); }
export function AgentIcon({ agent }: { agent: string }) {
  const name = useAgentName(agent), src = brandIcons[agent];
  if (src) return <img className="agent-icon" src={src} alt={name} title={name} />;
  return <span className="agent-icon agent-neutral" role="img" aria-label={name} title={name}><Icon name="file" /></span>;
}
