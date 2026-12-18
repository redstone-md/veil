import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

import type { Workspace, WorkspaceQuota } from '@/shared/api/types';
import { text } from '@/shared/lib/form';
import { GB_PATTERN, gigabytesOf, parseGigabytes } from '@/shared/lib/limits';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

import { useCreateWorkspace, usePatchWorkspace, workspaceName } from '../api';

const COUNT = String.raw`\d{1,7}`;

/** An empty field is no limit. */
const count = (s: string) => (s.trim() === '' ? null : Number(s.trim()));
const shown = (n: number | null) => (n === null ? '' : String(n));

function readQuota(data: FormData): WorkspaceQuota {
  return {
    max_users: count(text(data, 'max_users')),
    max_traffic_bytes: parseGigabytes(text(data, 'max_traffic')) ?? null,
    max_device_limit: count(text(data, 'max_device_limit')),
    max_groups: count(text(data, 'max_groups')),
  };
}

type LimitName = 'max_users' | 'max_traffic' | 'max_device_limit' | 'max_groups';

type LimitProps = { name: LimitName; value: string; pattern: string };

function Limit({ name, value, pattern }: LimitProps) {
  const id = `workspace-${name}`;
  const { t } = useTranslation(['workspaces', 'common']);
  return (
    <Field>
      <FieldLabel htmlFor={id}>{t(`limit.${name}.label`)}</FieldLabel>
      <Input
        id={id}
        name={name}
        inputMode="decimal"
        pattern={pattern}
        placeholder={t('common:noLimit')}
        defaultValue={value}
      />
      <FieldDescription>{t(`limit.${name}.note`)}</FieldDescription>
    </Field>
  );
}

type Props = { workspace?: Workspace; open: boolean; onOpenChange: (open: boolean) => void };

/** Creates a workspace, or edits the name and limits of the one given. */
export function WorkspaceDialog({ workspace, open, onOpenChange }: Props) {
  const create = useCreateWorkspace({ inline: true });
  const patch = usePatchWorkspace({ inline: true });
  const write = workspace ? patch : create;
  const q = workspace?.quota;
  const { t } = useTranslation(['workspaces', 'common']);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>
            {workspace ? t('editTitle', { name: workspaceName(workspace) }) : t('new')}
          </DialogTitle>
          <DialogDescription>{t('limitsHint')}</DialogDescription>
        </DialogHeader>
        <form
          id="workspace"
          onSubmit={(e) => {
            e.preventDefault();
            const data = new FormData(e.currentTarget);
            const body = { name: text(data, 'name').trim(), quota: readQuota(data) };
            const done = {
              onSuccess: () => (
                toast.success(workspace ? t('saved') : t('createdToast', { name: body.name })),
                onOpenChange(false)
              ),
            };
            if (workspace) patch.mutate({ id: workspace.id, ...body }, done);
            else create.mutate(body, done);
          }}
        >
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="workspace-name">{t('name')}</FieldLabel>
              <Input
                id="workspace-name"
                name="name"
                required
                maxLength={64}
                autoFocus
                defaultValue={workspace?.name}
              />
            </Field>
            <div className="grid gap-4 sm:grid-cols-2">
              <Limit name="max_users" value={shown(q?.max_users ?? null)} pattern={COUNT} />
              <Limit
                name="max_traffic"
                value={q?.max_traffic_bytes ? gigabytesOf(q.max_traffic_bytes) : ''}
                pattern={GB_PATTERN}
              />
              <Limit
                name="max_device_limit"
                value={shown(q?.max_device_limit ?? null)}
                pattern={COUNT}
              />
              <Limit name="max_groups" value={shown(q?.max_groups ?? null)} pattern={COUNT} />
            </div>
          </FieldGroup>
        </form>
        {write.error && <FieldError role="alert">{write.error.message}</FieldError>}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t('common:cancel')}
          </Button>
          <Button type="submit" form="workspace" disabled={write.isPending}>
            {workspace ? t('common:save') : t('create')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
