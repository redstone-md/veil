import { useTranslation } from 'react-i18next';
import { flexRender, type Table as TableModel } from '@tanstack/react-table';

import type { User } from '@/shared/api/types';
import { formatNumber } from '@/shared/lib/format';
import { cn } from '@/shared/lib/utils';
import { Button } from '@/shared/ui/button';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table';

/** The rows of the current page; a click opens the user, the checkbox selects. */
export function UsersTable({
  table,
  openId,
  onOpen,
}: {
  table: TableModel<User>;
  openId?: string;
  onOpen: (id: string) => void;
}) {
  const { t } = useTranslation(['users', 'common']);
  const rows = table.getRowModel().rows;
  const { pageIndex, pageSize } = table.getState().pagination;
  const total = table.getFilteredRowModel().rows.length;
  const first = total === 0 ? 0 : pageIndex * pageSize + 1;
  return (
    <div className="grid gap-3">
      <div className="overflow-hidden rounded-md border">
        <Table>
          <TableHeader className="bg-muted">
            {table.getHeaderGroups().map((hg) => (
              <TableRow key={hg.id}>
                {hg.headers.map((h) => (
                  <TableHead
                    key={h.id}
                    className={h.column.id === 'select' ? 'w-10 pl-4' : undefined}
                  >
                    {flexRender(h.column.columnDef.header, h.getContext())}
                  </TableHead>
                ))}
              </TableRow>
            ))}
          </TableHeader>
          <TableBody>
            {rows.length === 0 ? (
              <TableRow>
                <TableCell
                  colSpan={table.getAllColumns().length}
                  className="h-32 text-center text-muted-foreground"
                >
                  {t('table.empty')}
                </TableCell>
              </TableRow>
            ) : (
              rows.map((row) => (
                <TableRow
                  key={row.id}
                  data-state={row.getIsSelected() ? 'selected' : undefined}
                  onClick={() => onOpen(row.original.id)}
                  className={cn(
                    'cursor-pointer data-[state=selected]:bg-primary/10',
                    row.original.id === openId && 'bg-accent/60',
                  )}
                >
                  {row.getVisibleCells().map((cell) => (
                    <TableCell
                      key={cell.id}
                      className={cell.column.id === 'select' ? 'pl-4' : undefined}
                    >
                      {flexRender(cell.column.columnDef.cell, cell.getContext())}
                    </TableCell>
                  ))}
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </div>
      <div className="flex items-center gap-2 text-xs text-muted-foreground">
        <span className="tabular-nums">
          {t('table.range', {
            first: formatNumber(first),
            last: formatNumber(Math.min(total, (pageIndex + 1) * pageSize)),
            total: formatNumber(total),
          })}
        </span>
        <Button
          variant="outline"
          size="sm"
          className="ml-auto"
          disabled={!table.getCanPreviousPage()}
          onClick={() => table.previousPage()}
        >
          {t('table.previous')}
        </Button>
        <Button
          variant="outline"
          size="sm"
          disabled={!table.getCanNextPage()}
          onClick={() => table.nextPage()}
        >
          {t('common:next')}
        </Button>
      </div>
    </div>
  );
}
