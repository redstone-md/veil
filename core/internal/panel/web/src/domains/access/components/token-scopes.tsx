import type { Permission, Role } from '@/shared/api/types';
import { Checkbox } from '@/shared/ui/checkbox';
import { Field, FieldDescription, FieldLabel } from '@/shared/ui/field';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group';

import { useCan, useRoles } from '../api';
import { PERMISSION_LABEL, ROLE_LABEL } from '../labels';

/** What a new token may do: the token permissions of a role, or picked one by one. */
export type ScopeChoice = { kind: 'role'; role: Role } | { kind: 'scopes'; scopes: Permission[] };

/**
 * The scopes the signed-in admin can hand to a token, and the roles whose
 * token permissions all lie within them. The API refuses anything more.
 */
function useTokenOptions() {
  const matrix = useRoles().data;
  const can = useCan();
  const grantable = new Set(matrix?.token_permissions ?? []);
  const scopes = (matrix?.token_permissions ?? []).filter(can);
  const roles = (matrix?.roles ?? [])
    .filter((r) => r.permissions.every((p) => !grantable.has(p) || can(p)))
    .map((r) => r.role);
  return { scopes, roles };
}

/** Picks a token's scopes: as a role, or permission by permission. */
export function TokenScopes({
  value,
  onChange,
}: {
  value: ScopeChoice;
  onChange: (v: ScopeChoice) => void;
}) {
  const { scopes, roles } = useTokenOptions();
  return (
    <Field>
      <FieldLabel>Access</FieldLabel>
      <ToggleGroup
        type="single"
        variant="outline"
        size="sm"
        value={value.kind}
        onValueChange={(kind) => {
          if (kind === 'role') onChange({ kind, role: 'viewer' });
          if (kind === 'scopes') onChange({ kind, scopes: ['users:read'] });
        }}
      >
        <ToggleGroupItem value="role">As a role</ToggleGroupItem>
        <ToggleGroupItem value="scopes">Pick permissions</ToggleGroupItem>
      </ToggleGroup>
      {value.kind === 'role' ? (
        <Select
          value={value.role}
          onValueChange={(r) => onChange({ kind: 'role', role: r as Role })}
        >
          <SelectTrigger aria-label="Token role" className="w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {roles.map((r) => (
              <SelectItem key={r} value={r}>
                {ROLE_LABEL[r]}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      ) : (
        <div className="grid max-h-56 gap-2 overflow-y-auto rounded-md border p-3">
          {scopes.map((p) => (
            <label key={p} className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={value.scopes.includes(p)}
                onCheckedChange={(on) =>
                  onChange({
                    kind: 'scopes',
                    scopes: on ? [...value.scopes, p] : value.scopes.filter((s) => s !== p),
                  })
                }
              />
              <span>{PERMISSION_LABEL[p]}</span>
              <code className="ml-auto font-mono text-xs text-muted-foreground">{p}</code>
            </label>
          ))}
        </div>
      )}
      <FieldDescription>
        A token never manages admins or tokens, and never does more than your own role allows.
      </FieldDescription>
    </Field>
  );
}
