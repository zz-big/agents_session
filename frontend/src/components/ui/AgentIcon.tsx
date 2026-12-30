import { createContext, useContext } from 'react';
import type { AgentName } from '../../domain/agent.ts';
import antigravity from './assets/antigravity.png';
import codex from './assets/codex.png';
import claude from './assets/claude.png';
import opencode from './assets/opencode.png';
import grokbuild from './assets/grokbuild.png';
import deepseek from './assets/deepseek.png';
import kimi from './assets/kimi.png';
import pi from './assets/pi.png';

export const AgentNames = createContext<ReadonlyMap<string, string>>(new Map());
const brandIcons: Readonly<Record<string, string>> = { codex, claudecode: claude, opencode, grokbuild, kimi, deepseek, antigravity, pi };

export function agentNameMap(agents: readonly AgentName[]): ReadonlyMap<string, string> {
  return new Map(agents.map(a => [a.agent, a.displayName]));
}
export function agentName(names: ReadonlyMap<string, string>, agent: string): string {
  return names.get(agent) ?? agent;
}
export function useAgentName(agent: string): string { return agentName(useContext(AgentNames), agent); }
export function AgentIcon({ agent }: { agent: string }) {
  const name = useAgentName(agent), src = brandIcons[agent];
  return src ? <img className="agent-icon" src={src} alt={name} title={name} /> : null;
}
