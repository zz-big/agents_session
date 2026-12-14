import { createContext, useContext, type ComponentType, type ReactNode } from 'react';

export type ErrorExplainer = ComponentType<{ error: Error; fallback: ReactNode; detailed: boolean }>;

export function PlainError({ fallback }: { error: Error; fallback: ReactNode; detailed: boolean }) {
  return <>{fallback}</>;
}

export const ErrorExplain = createContext<ErrorExplainer>(PlainError);

export function ErrorText({ error, fallback = error.message, detailed = true }: { error: Error; fallback?: ReactNode; detailed?: boolean }) {
  const Explain = useContext(ErrorExplain);
  return <Explain error={error} fallback={fallback} detailed={detailed} />;
}
