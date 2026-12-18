import { Trans, useTranslation } from 'react-i18next';
import { CheckCircle2, Loader2 } from 'lucide-react';

import type { Group, JoinCommand, JoinedNode } from '@/shared/api/types';
import { CommandBlock } from '@/shared/components/command-block';
import { formatSpan } from '@/shared/lib/format';
import { cn } from '@/shared/lib/utils';
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';

const STEPS = ['describe', 'install', 'connected'] as const;

/** The three bars over the dialog: done, current, to come. */
export function Stepper({ step }: { step: number }) {
  const { t } = useTranslation('nodes', { keyPrefix: 'add.step' });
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
            {i + 1} · {t(label)}
          </span>
        </li>
      ))}
    </ol>
  );
}

type DescribeProps = { groups: Group[]; defaultGroup?: string; fleet: boolean };

/** Step 1: the node's name and, in a fleet, the group whose users it serves first. */
export function DescribeStep({ groups, defaultGroup, fleet }: DescribeProps) {
  const { t } = useTranslation('nodes', { keyPrefix: 'add' });
  return (
    <FieldGroup>
      <Field>
        <FieldLabel htmlFor="node-name">{t('name')}</FieldLabel>
        <Input
          id="node-name"
          name="name"
          required
          maxLength={64}
          autoFocus
          placeholder={t('namePlaceholder')}
          className="font-mono"
        />
        <FieldDescription>{t('nameHint')}</FieldDescription>
      </Field>
      {fleet && groups.length > 0 && (
        <Field>
          <FieldLabel>{t('group')}</FieldLabel>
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
          <FieldDescription>{t('groupHint')}</FieldDescription>
        </Field>
      )}
    </FieldGroup>
  );
}

/** Step 2: the one command to run on the new server. */
export function InstallStep({ issued, now }: { issued: JoinCommand; now: number }) {
  const { t } = useTranslation('nodes', { keyPrefix: 'add' });
  return (
    <div className="grid gap-3">
      <p className="text-sm text-muted-foreground">
        <Trans t={t} i18nKey="run" components={{ code: <code className="font-mono" /> }} />
      </p>
      <CommandBlock command={issued.command} />
      <p className="flex flex-wrap gap-x-2 text-xs text-muted-foreground">
        <span>{t('oneTime', { span: formatSpan(Math.max(0, issued.expires_at - now)) })}</span>
        <span>·</span>
        <span>{t('noPorts')}</span>
        <span>·</span>
        <span>{t('pinned')}</span>
      </p>
      <p className="flex items-center gap-2 text-sm">
        <Loader2 className="size-4 animate-spin text-muted-foreground" />
        {t('waiting')}
      </p>
    </div>
  );
}

/** Step 3: the node is in, and what happens next. */
export function ConnectedStep({ node }: { node: JoinedNode }) {
  const { t } = useTranslation('nodes', { keyPrefix: 'add' });
  const checks = [
    t('accepted'),
    node.info
      ? t('firstReport', { count: node.info.transports.length, version: node.info.version })
      : t('nextPoll'),
    t('usersGet'),
  ];
  return (
    <div className="grid gap-4">
      <div className="flex items-center gap-3 rounded-md border border-emerald-400/40 bg-emerald-400/5 p-3">
        <CheckCircle2 className="size-5 text-emerald-400" />
        <div className="grid">
          <span className="font-mono">{node.name}</span>
          <span className="text-xs text-muted-foreground">
            {t('joined', { addr: node.remote_addr })}
          </span>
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
