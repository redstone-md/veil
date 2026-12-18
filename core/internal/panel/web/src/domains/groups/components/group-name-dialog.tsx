import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { toast } from 'sonner';

import { useWorkspaceChrome } from '@/domains/workspaces/api';
import { useStartWorkspace, WorkspaceField } from '@/domains/workspaces/components/workspace-field';
import type { Group } from '@/shared/api/types';
import { text } from '@/shared/lib/form';
import { Button } from '@/shared/ui/button';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/shared/ui/dialog';
import { Field, FieldError, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

import { useCreateGroup, useRenameGroup } from '../api';

type Props = { group?: Group; open: boolean; onOpenChange: (open: boolean) => void };

/** Creates a group, in a workspace when there are several, or renames the one given. */
export function GroupNameDialog({ group, open, onOpenChange }: Props) {
  const create = useCreateGroup({ inline: true });
  const rename = useRenameGroup({ inline: true });
  const write = group ? rename : create;
  const { shown } = useWorkspaceChrome();
  const start = useStartWorkspace();
  const [workspace, setWorkspace] = useState(start);
  const { t } = useTranslation(['groups', 'common']);
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-sm">
        <DialogHeader>
          <DialogTitle>{group ? t('renameTitle') : t('new')}</DialogTitle>
        </DialogHeader>
        <form
          id="group-name"
          onSubmit={(e) => {
            e.preventDefault();
            const name = text(new FormData(e.currentTarget), 'name').trim();
            const done = {
              onSuccess: () => (
                toast.success(group ? t('renamed') : t('created', { name })),
                onOpenChange(false)
              ),
            };
            if (group) rename.mutate({ id: group.id, name }, done);
            else create.mutate({ name, ...(shown ? { workspace } : {}) }, done);
          }}
        >
          {!group && (
            <WorkspaceField
              id="group-workspace"
              value={workspace}
              onValueChange={setWorkspace}
              className="mb-4"
            />
          )}
          <Field>
            <FieldLabel htmlFor="group-name-input">{t('name')}</FieldLabel>
            <Input
              id="group-name-input"
              name="name"
              required
              maxLength={64}
              autoFocus
              defaultValue={group?.name}
            />
          </Field>
        </form>
        {write.error && <FieldError role="alert">{write.error.message}</FieldError>}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t('common:cancel')}
          </Button>
          <Button type="submit" form="group-name" disabled={write.isPending}>
            {group ? t('rename') : t('create')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
