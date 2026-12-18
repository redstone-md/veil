import { useCan } from '@/shared/api/me';
import type { Role } from '@/shared/api/types';
import { oneOf } from '@/shared/lib/one-of';
import { FieldDescription } from '@/shared/ui/field';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';

import { roleName, roleSummary } from '../labels';

const ROLES: Role[] = ['owner', 'admin', 'operator', 'viewer', 'billing'];

/** The roles the signed-in admin may grant: owner only for owners. */
export function useGrantableRoles(): Role[] {
  const can = useCan();
  return ROLES.filter((r) => r !== 'owner' || can('owners:manage'));
}

type Props = { id: string; value: Role; onValueChange: (role: Role) => void };

/** A role picker, with the chosen role's one-line summary under it. */
export function RoleSelect({ id, value, onValueChange }: Props) {
  const roles = useGrantableRoles();
  return (
    <>
      <Select value={value} onValueChange={(v) => onValueChange(oneOf(roles, v) ?? value)}>
        <SelectTrigger id={id} className="w-full">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {roles.map((r) => (
            <SelectItem key={r} value={r}>
              {roleName(r)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <FieldDescription>{roleSummary(value)}</FieldDescription>
    </>
  );
}
