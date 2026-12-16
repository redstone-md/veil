import { Check } from 'lucide-react';

import { PageTitle } from '@/shared/components/page-title';
import { Skeleton } from '@/shared/ui/skeleton';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table';

import { useMe, useRoles } from './api';
import { PERMISSION_LABEL, ROLE_LABEL, ROLE_SUMMARY } from './labels';

/** The built-in roles and what each may do, as the API enforces it. */
export function RolesPage() {
  const matrix = useRoles().data;
  const myRole = useMe().data?.role;

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle
        title="Roles"
        count={matrix ? String(matrix.roles.length) : undefined}
        summary="Built-in roles. An admin has one; an API token gets a role or some of its permissions."
      />
      {!matrix ? (
        <Skeleton className="h-96" />
      ) : (
        <div className="overflow-x-auto rounded-md border">
          <Table>
            <TableHeader className="bg-muted">
              <TableRow>
                <TableHead className="pl-4">Permission</TableHead>
                {matrix.roles.map((r) => (
                  <TableHead key={r.role} className="text-center" title={ROLE_SUMMARY[r.role]}>
                    {ROLE_LABEL[r.role]}
                    {r.role === myRole && (
                      <span className="block text-xs font-normal text-primary">you</span>
                    )}
                  </TableHead>
                ))}
              </TableRow>
            </TableHeader>
            <TableBody>
              {matrix.permissions.map((p) => (
                <TableRow key={p}>
                  <TableCell className="pl-4">
                    <div className="grid">
                      <span>{PERMISSION_LABEL[p]}</span>
                      <code className="font-mono text-xs text-muted-foreground">{p}</code>
                    </div>
                  </TableCell>
                  {matrix.roles.map((r) => (
                    <TableCell key={r.role} className="text-center">
                      {r.permissions.includes(p) ? (
                        <Check aria-label="Allowed" className="mx-auto size-4 text-emerald-400" />
                      ) : (
                        <span aria-label="Not allowed" className="text-muted-foreground">
                          —
                        </span>
                      )}
                    </TableCell>
                  ))}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
      <p className="text-xs text-muted-foreground">
        Roles apply to the whole panel. Admins, owners and API tokens are managed at the console
        only; a token cannot hold those permissions.
      </p>
    </div>
  );
}
