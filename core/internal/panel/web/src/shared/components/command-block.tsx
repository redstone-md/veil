import { CopyButton } from './copy-button';

/** A shell command to copy and run, shown whole and never wrapped mid-token. */
export function CommandBlock({
  command,
  shell = 'bash · root',
}: {
  command: string;
  shell?: string;
}) {
  return (
    <div className="overflow-hidden rounded-md border bg-muted">
      <div className="flex items-center border-b px-3 py-1.5">
        <span className="font-mono text-[11px] text-muted-foreground">{shell}</span>
        <CopyButton text={command} className="ml-auto h-7" />
      </div>
      <pre className="overflow-x-auto px-3 py-3 font-mono text-xs leading-relaxed whitespace-pre-wrap break-all">
        {command}
      </pre>
    </div>
  );
}
