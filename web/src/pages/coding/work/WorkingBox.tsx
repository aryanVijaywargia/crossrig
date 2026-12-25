import { useEffect, useState, type ReactNode } from 'react';
import { Action } from '../kit';

/** Work in the background, with the time since its start and the way to stop it. */
export function WorkingBox({
  children,
  error,
  isStopping,
  label,
  onStop,
  startedAt,
}: {
  children?: ReactNode;
  error?: string;
  isStopping: boolean;
  label: string;
  onStop: () => void;
  startedAt: string;
}) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, []);
  const seconds = Math.max(0, Math.round((now - Date.parse(startedAt)) / 1000));
  return (
    <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-2 rounded-[8px] border border-line bg-soft px-3 py-3 leading-[1.5]">
      <span className="flex min-w-0 flex-1 gap-x-3">
        <span
          aria-hidden="true"
          className="mt-1 h-3.5 w-3.5 shrink-0 animate-spin rounded-full border-2 border-line-strong border-t-fg motion-reduce:animate-none"
        />
        <span role="status">{label}</span>
        <span className="tabular-nums text-fg-3">
          {Math.floor(seconds / 60)}:{String(seconds % 60).padStart(2, '0')}
        </span>
      </span>
      <Action busy={isStopping} onClick={onStop}>
        Stop
      </Action>
      {children ? <div className="basis-full">{children}</div> : null}
      {error ? (
        <p role="alert" className="m-0 basis-full text-xs text-err">
          {error}
        </p>
      ) : null}
    </div>
  );
}
