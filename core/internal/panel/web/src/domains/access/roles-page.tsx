import { Check } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { useMe } from '@/shared/api/me';
import { PageTitle } from '@/shared/components/page-title';
import { Skeleton } from '@/shared/ui/skeleton';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table';

import { useRoles } from './api';
import { permissionName, roleName, roleSummary } from './labels';

/** The built-in roles and what each may do, as the API enforces it. */
export function RolesPage() {
  const matrix = useRoles().data;
  const myRole = useMe().data?.role;
  const { t } = useTranslation('access', { keyPrefix: 'roles' });

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle
        title={t('title')}
        count={matrix ? String(matrix.roles.length) : undefined}
        summary={t('summary')}
      />
      {!matrix ? (
        <Skeleton className="h-96" />
      ) : (
        <div className="overflow-x-auto rounded-md border">
          <Table>
            <TableHeader className="bg-muted">
              <TableRow>
                <TableHead className="pl-4">{t('permission')}</TableHead>
                {matrix.roles.map((r) => (
                  <TableHead key={r.role} className="text-center" title={roleSummary(r.role)}>
                    {roleName(r.role)}
                    {r.role === myRole && (
                      <span className="block text-xs font-normal text-primary">{t('you')}</span>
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
                      <span>{permissionName(p)}</span>
                      <code className="font-mono text-xs text-muted-foreground">{p}</code>
                    </div>
                  </TableCell>
                  {matrix.roles.map((r) => (
                    <TableCell key={r.role} className="text-center">
                      {r.permissions.includes(p) ? (
                        <Check
                          aria-label={t('allowed')}
                          className="mx-auto size-4 text-emerald-400"
                        />
                      ) : (
                        <span aria-label={t('notAllowed')} className="text-muted-foreground">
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
      <p className="text-xs text-muted-foreground">{t('footnote')}</p>
    </div>
  );
}
