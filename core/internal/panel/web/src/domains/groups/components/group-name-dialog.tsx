import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { toast } from 'sonner';

import { useWorkspaceChrome } from '@/domains/workspaces/api';
import { useStartWorkspace, WorkspaceField } from '@/domains/workspaces/components/workspace-field';
import type { Group } from '@/shared/api/types';
import { FormDialog } from '@/shared/components/form-dialog';
import { text } from '@/shared/lib/form';
import { Field, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

import { useCreateGroup, useRenameGroup } from '../api';

type Props = { group?: Group; open: boolean; onOpenChange: (open: boolean) => void };

/** Creates a group, in a workspace when there are several, or renames the one given. */
export function GroupNameDialog({ group, open, onOpenChange }: Props) {
  const create = useCreateGroup({ inline: true });
  const rename = useRenameGroup({ inline: true });
  const { shown } = useWorkspaceChrome();
  const start = useStartWorkspace();
  const [workspace, setWorkspace] = useState(start);
  const { t } = useTranslation('groups');
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      className="sm:max-w-sm"
      title={group ? t('renameTitle') : t('new')}
      write={group ? rename : create}
      submit={group ? t('rename') : t('create')}
      onSubmit={(data, close) => {
        const name = text(data, 'name').trim();
        const done = {
          onSuccess: () => (toast.success(group ? t('renamed') : t('created', { name })), close()),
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
    </FormDialog>
  );
}
