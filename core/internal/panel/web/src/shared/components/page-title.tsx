import type { ReactNode } from 'react';

/** A page's heading, its one-line summary and the page's own actions. */
export function PageTitle({
  title,
  count,
  summary,
  actions,
}: {
  title: string;
  count?: string;
  summary?: ReactNode;
  actions?: ReactNode;
}) {
  return (
    <div className="flex flex-wrap items-start gap-4">
      <div className="grid gap-1">
        <h1 className="text-2xl font-semibold tracking-tight">
          {title}
          {count && (
            <span className="ml-2 text-base font-normal text-muted-foreground tabular-nums">
              {count}
            </span>
          )}
        </h1>
        {summary && <p className="text-sm text-muted-foreground">{summary}</p>}
      </div>
      {actions && <div className="ml-auto flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  );
}
