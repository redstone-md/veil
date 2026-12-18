import { Plus, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { useWorkspaceChrome } from '@/domains/workspaces/api';
import { useMe } from '@/shared/api/me';
import type { Role, WorkspaceGrant } from '@/shared/api/types';
import { oneOf } from '@/shared/lib/one-of';
import { Button } from '@/shared/ui/button';
import { Field, FieldDescription, FieldLabel } from '@/shared/ui/field';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';

import { roleName } from '../labels';
import { RoleSelect } from './role-select';

/** The roles an admin can hold in a workspace; owner is panel-wide only. */
const WORKSPACE_ROLES: Role[] = ['admin', 'operator', 'viewer', 'billing'];

/** An admin's access: a panel-wide role, or roles in workspaces (grants non-empty). */
export type Access = { role: Role; grants: WorkspaceGrant[] };

/** The access as the API wants it: one of role or workspaces. */
export function accessBody(a: Access): { role?: Role; workspaces?: WorkspaceGrant[] } {
  return a.grants.length ? { workspaces: a.grants } : { role: a.role };
}

/**
 * Whether the signed-in admin chooses between panel-wide and workspace
 * access. Small installs with one workspace see only the role picker.
 */
export function useAccessChoice(): { scoped: boolean; choice: boolean } {
  const scoped = useMe().data?.workspace_admin ?? false;
  const { shown } = useWorkspaceChrome();
  return { scoped, choice: shown || scoped };
}

/** Where a new admin's access starts: operator, in the first workspace for a workspace admin. */
export function useStartAccess(): Access {
  const { scoped } = useAccessChoice();
  const first = useWorkspaceChrome().workspaces[0]?.id ?? '';
  return { role: 'operator', grants: scoped ? [{ workspace: first, role: 'operator' }] : [] };
}

type Props = { value: Access; onChange: (a: Access) => void };

/**
 * Picks an admin's access. A workspace admin can only hand out roles in
 * their own workspaces, so they get the grant list without the choice.
 */
export function AccessFields({ value, onChange }: Props) {
  const { scoped, choice } = useAccessChoice();
  const { workspaces } = useWorkspaceChrome();
  const { t } = useTranslation('access', { keyPrefix: 'accessFields' });
  const inWorkspaces = scoped || value.grants.length > 0;
  // A new row starts on a workspace the admin has no role in yet.
  const unused = workspaces.find((w) => !value.grants.some((g) => g.workspace === w.id));
  const first: WorkspaceGrant = { workspace: unused?.id ?? '', role: 'operator' };
  const setGrant = (i: number, g: Partial<WorkspaceGrant>) =>
    onChange({ ...value, grants: value.grants.map((x, j) => (j === i ? { ...x, ...g } : x)) });

  if (!choice) {
    return (
      <Field>
        <FieldLabel htmlFor="admin-role">{t('role')}</FieldLabel>
        <RoleSelect
          id="admin-role"
          value={value.role}
          onValueChange={(role) => onChange({ ...value, role })}
        />
      </Field>
    );
  }
  return (
    <>
      {!scoped && (
        <Field>
          <FieldLabel htmlFor="admin-scope">{t('access')}</FieldLabel>
          <Select
            value={inWorkspaces ? 'workspaces' : 'panel'}
            onValueChange={(v) => onChange({ ...value, grants: v === 'panel' ? [] : [first] })}
          >
            <SelectTrigger id="admin-scope" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="panel">{t('wholePanel')}</SelectItem>
              <SelectItem value="workspaces">{t('chosenWorkspaces')}</SelectItem>
            </SelectContent>
          </Select>
        </Field>
      )}
      {!inWorkspaces ? (
        <Field>
          <FieldLabel htmlFor="admin-role">{t('role')}</FieldLabel>
          <RoleSelect
            id="admin-role"
            value={value.role}
            onValueChange={(role) => onChange({ ...value, role })}
          />
        </Field>
      ) : (
        <Field>
          <FieldLabel>{t('rolesInWorkspaces')}</FieldLabel>
          {value.grants.map((g, i) => (
            <div key={i} className="flex gap-2">
              <Select value={g.workspace} onValueChange={(workspace) => setGrant(i, { workspace })}>
                <SelectTrigger aria-label={t('workspace')} className="flex-1">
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
              <Select
                value={g.role}
                onValueChange={(role) =>
                  setGrant(i, { role: oneOf(WORKSPACE_ROLES, role) ?? g.role })
                }
              >
                <SelectTrigger aria-label={t('roleInWorkspace')} className="w-32">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {WORKSPACE_ROLES.map((r) => (
                    <SelectItem key={r} value={r}>
                      {roleName(r)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                aria-label={t('removeWorkspaceRole')}
                disabled={value.grants.length === 1}
                onClick={() =>
                  onChange({ ...value, grants: value.grants.filter((_, j) => j !== i) })
                }
              >
                <X className="size-4" />
              </Button>
            </div>
          ))}
          {value.grants.length < workspaces.length && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="w-fit"
              onClick={() => onChange({ ...value, grants: [...value.grants, first] })}
            >
              <Plus className="size-4" /> {t('addWorkspace')}
            </Button>
          )}
          <FieldDescription>{t('scopeHint')}</FieldDescription>
        </Field>
      )}
    </>
  );
}
