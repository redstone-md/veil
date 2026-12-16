import { CheckCircle2, Loader2 } from 'lucide-react';

import type { Group, JoinCommand, JoinedNode } from '@/shared/api/types';
import { CommandBlock } from '@/shared/components/command-block';
import { formatSpan } from '@/shared/lib/format';
import { cn } from '@/shared/lib/utils';
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';

export const STEPS = ['Describe', 'Install', 'Connected'] as const;

/** The three bars over the dialog: done, current, to come. */
export function Stepper({ step }: { step: number }) {
  return (
    <ol className="grid grid-cols-3 gap-3">
      {STEPS.map((label, i) => (
        <li key={label} className="grid gap-1.5">
          <span
            className={cn(
              'h-0.5 rounded-[1px]',
              i < step ? 'bg-muted-foreground' : i === step ? 'bg-primary' : 'bg-border',
            )}
          />
          <span className={cn('text-xs', i === step ? 'text-foreground' : 'text-muted-foreground')}>
            {i + 1} · {label}
          </span>
        </li>
      ))}
    </ol>
  );
}

type DescribeProps = { groups: Group[]; defaultGroup?: string; fleet: boolean };

/** Step 1: the node's name and, in a fleet, the group whose users it serves first. */
export function DescribeStep({ groups, defaultGroup, fleet }: DescribeProps) {
  return (
    <FieldGroup>
      <Field>
        <FieldLabel htmlFor="node-name">Name</FieldLabel>
        <Input
          id="node-name"
          name="name"
          required
          maxLength={64}
          autoFocus
          placeholder="ams-01"
          className="font-mono"
        />
        <FieldDescription>Shown to users in the app's server list.</FieldDescription>
      </Field>
      {fleet && groups.length > 0 && (
        <Field>
          <FieldLabel>Group</FieldLabel>
          <Select name="group_id" defaultValue={defaultGroup ?? groups[0]?.id}>
            <SelectTrigger className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {groups.map((g) => (
                <SelectItem key={g.id} value={g.id}>
                  {g.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <FieldDescription>
            Users of this group get the node in their link. More groups can be added after it joins.
          </FieldDescription>
        </Field>
      )}
    </FieldGroup>
  );
}

/** Step 2: the one command to run on the new server. */
export function InstallStep({ issued, now }: { issued: JoinCommand; now: number }) {
  return (
    <div className="grid gap-3">
      <p className="text-sm text-muted-foreground">
        Run this as root on the new server. It needs the <code className="font-mono">veil</code>{' '}
        binary installed (see docs/INSTALL.md); the node then joins this panel by itself.
      </p>
      <CommandBlock command={issued.command} />
      <p className="flex flex-wrap gap-x-2 text-xs text-muted-foreground">
        <span>One-time command, works for {formatSpan(Math.max(0, issued.expires_at - now))}</span>
        <span>·</span>
        <span>No open ports needed: the node polls the panel</span>
        <span>·</span>
        <span>TLS pinned to this panel</span>
      </p>
      <p className="flex items-center gap-2 text-sm">
        <Loader2 className="size-4 animate-spin text-muted-foreground" />
        Waiting for the node to connect…
      </p>
    </div>
  );
}

/** Step 3: the node is in, and what happens next. */
export function ConnectedStep({ node }: { node: JoinedNode }) {
  const checks = [
    'Join command accepted, TLS pin verified',
    node.info
      ? `First report: ${node.info.transports.length} transports, version ${node.info.version}`
      : 'First report on its next poll',
    'Users of its group get it the next time their app refreshes the link',
  ];
  return (
    <div className="grid gap-4">
      <div className="flex items-center gap-3 rounded-md border border-emerald-400/40 bg-emerald-400/5 p-3">
        <CheckCircle2 className="size-5 text-emerald-400" />
        <div className="grid">
          <span className="font-mono">{node.name}</span>
          <span className="text-xs text-muted-foreground">{node.remote_addr} · joined</span>
        </div>
      </div>
      <ul className="grid gap-2 text-sm">
        {checks.map((c) => (
          <li key={c} className="flex gap-2">
            <span className="text-emerald-400">✓</span>
            {c}
          </li>
        ))}
      </ul>
    </div>
  );
}
