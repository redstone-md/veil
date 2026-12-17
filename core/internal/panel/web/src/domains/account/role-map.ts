import type { OidcRoleMap, Role } from '@/shared/api/types';

/**
 * The OIDC role mapping as text, one rule per line: "group: role" for a
 * panel-wide role, "group: role @ workspace-id" for a role in a workspace.
 * The server checks that the roles exist.
 */
export function formatRoleMap(map: OidcRoleMap[]): string {
  return map
    .map((m) => `${m.group}: ${m.role}${m.workspace ? ` @ ${m.workspace}` : ''}`)
    .join('\n');
}

/** Parses the text above; a line without a colon is ignored, as are blank ones. */
export function parseRoleMap(textValue: string): OidcRoleMap[] {
  const out: OidcRoleMap[] = [];
  for (const line of textValue.split('\n')) {
    const colon = line.lastIndexOf(':');
    if (colon < 0) continue;
    const group = line.slice(0, colon).trim();
    const [role, workspace] = line
      .slice(colon + 1)
      .split('@')
      .map((s) => s.trim());
    if (!group || !role) continue;
    out.push(workspace ? { group, role: role as Role, workspace } : { group, role: role as Role });
  }
  return out;
}

/** A comma or whitespace separated list. */
export function parseList(value: string): string[] {
  return value.split(/[\s,]+/).filter(Boolean);
}
