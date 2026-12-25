import type { ReactNode } from 'react';
import { RefreshCw } from 'lucide-react';

/** A page that could not load: the error text and a Retry button. */
export function LoadErrorState({
  children,
  className = 'px-6 py-5',
  onRetry,
  retrying = false,
}: {
  children: ReactNode;
  /** The space around the alert. The default fits a whole page; a pane passes its own. */
  className?: string;
  onRetry: () => void;
  /** Disables Retry while a load runs. */
  retrying?: boolean;
}) {
  return (
    <div className={className}>
      <div role="alert" className="app-alert-error flex flex-wrap items-center gap-x-3 gap-y-1">
        <span className="min-w-0 break-words">{children}</span>
        <button
          type="button"
          disabled={retrying}
          onClick={onRetry}
          className="ml-auto inline-flex h-7 items-center justify-center gap-1.5 rounded-md border border-[var(--c-border)] bg-[var(--c-surface)] px-2.5 font-sans text-xs font-medium text-[var(--c-text-primary)] transition hover:border-[var(--c-border-strong)] disabled:cursor-not-allowed disabled:opacity-50"
        >
          <RefreshCw aria-hidden="true" className="h-3.5 w-3.5" />
          Retry
        </button>
      </div>
    </div>
  );
}
