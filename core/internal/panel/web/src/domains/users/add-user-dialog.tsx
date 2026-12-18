import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { toast } from 'sonner';

import { useMode } from '@/app/mode';
import { useDefaults, useGroups } from '@/domains/groups/api';
import { useWorkspaceChrome } from '@/domains/workspaces/api';
import { useStartWorkspace, WorkspaceField } from '@/domains/workspaces/components/workspace-field';
import { useUi } from '@/shared/state/ui';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { FieldError } from '@/shared/ui/field';

import { useCreateUser } from './api';
import { readUserForm, toCreateBody, UserFormFields } from './components/user-form';

/** A new user; their link is ready as soon as the dialog closes. */
export function AddUserDialog() {
  const open = useUi((s) => s.overlay === 'add-user');
  const close = useUi((s) => s.close);
  const fleet = useMode() === 'fleet';
  const defaults = useDefaults().data;
  const create = useCreateUser({ inline: true });
  const { shown } = useWorkspaceChrome();
  const start = useStartWorkspace();
  const [picked, setPicked] = useState('');
  const { t } = useTranslation(['users', 'common']);
  const ws = picked || start;
  // A user joins only groups of their own workspace.
  const groups = (useGroups().data ?? []).filter((g) => !shown || g.workspace === ws);
  const defaultGroup = groups.some((g) => g.id === defaults?.group_id)
    ? defaults?.group_id
    : undefined;

  return (
    <Dialog open={open} onOpenChange={(next) => !next && (close(), create.reset(), setPicked(''))}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t('page.add')}</DialogTitle>
          <DialogDescription>{t('add.description')}</DialogDescription>
        </DialogHeader>
        <form
          id="add-user"
          onSubmit={(e) => {
            e.preventDefault();
            const body = toCreateBody(readUserForm(e.currentTarget));
            create.mutate(shown ? { ...body, workspace: ws } : body, {
              onSuccess: (user) => {
                toast.success(t('add.added', { name: user.name }));
                close();
              },
            });
          }}
        >
          <WorkspaceField
            id="user-workspace"
            value={ws}
            onValueChange={setPicked}
            className="mb-6"
          />
          <UserFormFields
            key={ws}
            groups={groups}
            defaultGroup={defaultGroup}
            defaultStrategy={defaults?.reset_strategy}
            fleet={fleet}
          />
        </form>
        {create.error && <FieldError role="alert">{create.error.message}</FieldError>}
        <DialogFooter>
          <Button variant="outline" onClick={close}>
            {t('common:cancel')}
          </Button>
          <Button type="submit" form="add-user" disabled={create.isPending}>
            {create.isPending ? t('add.adding') : t('page.add')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
