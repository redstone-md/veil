import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { toast } from 'sonner';

import { useGroups } from '@/domains/groups/api';
import { useMode } from '@/domains/nodes/mode';
import { useWorkspaceChrome } from '@/domains/workspaces/api';
import { useStartWorkspace, WorkspaceField } from '@/domains/workspaces/components/workspace-field';
import { useDefaults } from '@/shared/api/defaults';
import { FormDialog } from '@/shared/components/form-dialog';
import { useUi } from '@/shared/state/ui';

import { useCreateUser } from './api';
import { readUserForm, toCreateBody, UserFormFields } from './components/user-form';

/** A new user; their link is ready as soon as the dialog closes. */
export function AddUserDialog() {
  const open = useUi((s) => s.overlay === 'add-user');
  const closeOverlay = useUi((s) => s.close);
  const fleet = useMode() === 'fleet';
  const defaults = useDefaults().data;
  const create = useCreateUser({ inline: true });
  const { shown } = useWorkspaceChrome();
  const start = useStartWorkspace();
  const [picked, setPicked] = useState('');
  const { t } = useTranslation('users');
  const ws = picked || start;
  // A user joins only groups of their own workspace.
  const groups = (useGroups().data ?? []).filter((g) => !shown || g.workspace === ws);
  const defaultGroup = groups.some((g) => g.id === defaults?.group_id)
    ? defaults?.group_id
    : undefined;

  return (
    <FormDialog
      open={open}
      onOpenChange={(next) => !next && closeOverlay()}
      className="sm:max-w-lg"
      title={t('page.add')}
      description={t('add.description')}
      write={create}
      submit={create.isPending ? t('add.adding') : t('page.add')}
      onClose={() => setPicked('')}
      onSubmit={(data, close) => {
        const body = toCreateBody(readUserForm(data));
        create.mutate(shown ? { ...body, workspace: ws } : body, {
          onSuccess: (user) => (toast.success(t('add.added', { name: user.name })), close()),
        });
      }}
    >
      <WorkspaceField id="user-workspace" value={ws} onValueChange={setPicked} className="mb-6" />
      <UserFormFields
        key={ws}
        groups={groups}
        defaultGroup={defaultGroup}
        defaultStrategy={defaults?.reset_strategy}
        fleet={fleet}
      />
    </FormDialog>
  );
}
