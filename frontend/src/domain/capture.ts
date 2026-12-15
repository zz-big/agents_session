export type CaptureProblem = Readonly<{
  agent: string;
  displayName: string;
  unknownKinds: number;
  sourcesFailed: number;
  diagnostics: number;
  newerVersion: string | null;
}>;
