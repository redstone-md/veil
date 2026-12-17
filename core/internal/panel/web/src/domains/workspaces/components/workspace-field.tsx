import { useTranslation } from 'react-i18next';
import { Field, FieldLabel } from '@/shared/ui/field';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';

import { useWorkspaceChrome } from '../api';

type Props = {
  id: string;
  value: string;
  onValueChange: (id: string) => void;
  className?: string;
};

/**
 * The workspace a new user or group goes in. Absent with one workspace,
 * where the server picks it.
 */
export function WorkspaceField({ id, value, onValueChange, className }: Props) {
  const { shown, workspaces } = useWorkspaceChrome();
  const { t } = useTranslation('workspaces');
  if (!shown) return null;
  return (
    <Field className={className}>
      <FieldLabel htmlFor={id}>{t('col.workspace')}</FieldLabel>
      <Select value={value} onValueChange={onValueChange}>
        <SelectTrigger id={id} className="w-full">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {workspaces.map((w) => (
            <SelectItem key={w.id} value={w.id}>
              {w.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </Field>
  );
}

/** The workspace a create dialog starts on: the filtered one, else the first. */
export function useStartWorkspace(): string {
  const { current, workspaces } = useWorkspaceChrome();
  return current || workspaces[0]?.id || '';
}
