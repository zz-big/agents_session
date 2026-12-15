import { AgentIcon } from '../../components/ui/AgentIcon.tsx';
import { Icon } from '../../components/ui/Icon.tsx';
import { PhaseStatus } from '../../components/ui/Status.tsx';
import type { CaptureProblem } from '../../domain/capture.ts';
import { useAsync } from '../../lib/async.ts';
import { format, labels } from '../../lib/i18n.ts';
import type { IntegrationGateway } from './integrations.ts';

const refreshMs = 30_000;

function describe(problem: CaptureProblem): string {
  return [
    problem.sourcesFailed > 0 && format(labels.captureSourcesFailed, { n: problem.sourcesFailed }),
    problem.unknownKinds > 0 && format(labels.captureUnknownKinds, { n: problem.unknownKinds }),
    problem.diagnostics > 0 && format(labels.captureDiagnostics, { n: problem.diagnostics }),
    problem.newerVersion !== null && format(labels.captureNewerVersion, { version: problem.newerVersion }),
  ].filter(Boolean).join(' · ');
}

export function CaptureProblems({ gateway }: { gateway: IntegrationGateway }) {
  const state = useAsync(signal => gateway.captureProblems(signal), [gateway], refreshMs);
  if (state.phase !== 'ready') return <PhaseStatus state={state} />;
  return <section className="capture-status" aria-labelledby="capture-status">
    <h2 id="capture-status">{labels.captureStatus}</h2>
    <ul className="list-card">
      {state.value.length === 0 && <li className="list-row"><Icon name="info" /><span className="list-text"><span>{labels.captureOk}</span></span></li>}
      {state.value.map(problem => <li key={problem.agent} className="list-row">
        <AgentIcon agent={problem.agent} />
        <span className="list-text"><span>{problem.displayName}</span><small title={describe(problem)}>{describe(problem)}</small></span>
      </li>)}
    </ul>
  </section>;
}
