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

import { useCreateWorkspace, usePatchWorkspace } from '../api';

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

type LimitProps = { name: string; label: string; note: string; value: string; pattern: string };

function Limit({ name, label, note, value, pattern }: LimitProps) {
  const id = `workspace-${name}`;
  return (
    <Field>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <Input
        id={id}
        name={name}
        inputMode="decimal"
        pattern={pattern}
        placeholder="No limit"
        defaultValue={value}
      />
      <FieldDescription>{note}</FieldDescription>
    </Field>
  );
}

type Props = { workspace?: Workspace; open: boolean; onOpenChange: (open: boolean) => void };

/** Creates a workspace, or edits the name and limits of the one given. */
export function WorkspaceDialog({ workspace, open, onOpenChange }: Props) {
  const create = useCreateWorkspace();
  const patch = usePatchWorkspace();
  const write = workspace ? patch : create;
  const q = workspace?.quota;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{workspace ? `Edit ${workspace.name}` : 'New workspace'}</DialogTitle>
          <DialogDescription>Leave a limit empty for none.</DialogDescription>
        </DialogHeader>
        <form
          id="workspace"
          onSubmit={(e) => {
            e.preventDefault();
            const data = new FormData(e.currentTarget);
            const body = { name: text(data, 'name').trim(), quota: readQuota(data) };
            const done = {
              onSuccess: () => (
                toast.success(workspace ? 'Saved' : `${body.name} created`),
                onOpenChange(false)
              ),
            };
            if (workspace) patch.mutate({ id: workspace.id, ...body }, done);
            else create.mutate(body, done);
          }}
        >
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="workspace-name">Name</FieldLabel>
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
              <Limit
                name="max_users"
                label="Users"
                note="New users are refused past it."
                value={shown(q?.max_users ?? null)}
                pattern={COUNT}
              />
              <Limit
                name="max_traffic"
                label="Traffic per month, GB"
                note="Past it, no new users; existing ones keep working."
                value={q?.max_traffic_bytes ? gigabytesOf(q.max_traffic_bytes) : ''}
                pattern={GB_PATTERN}
              />
              <Limit
                name="max_device_limit"
                label="Devices per user"
                note="Caps each user's device limit."
                value={shown(q?.max_device_limit ?? null)}
                pattern={COUNT}
              />
              <Limit
                name="max_groups"
                label="Groups"
                note="Users join only this workspace's groups."
                value={shown(q?.max_groups ?? null)}
                pattern={COUNT}
              />
            </div>
          </FieldGroup>
        </form>
        {write.error && <FieldError role="alert">{write.error.message}</FieldError>}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button type="submit" form="workspace" disabled={write.isPending}>
            {workspace ? 'Save' : 'Create'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
