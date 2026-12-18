import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { toast } from 'sonner';

import { formatNumber } from '@/shared/lib/format';
import { reason } from '@/shared/api/client';
import type { ImportReport } from '@/shared/api/types';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Field, FieldDescription, FieldError, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

import { type UserFileFormat, useImportUsers } from '../api';

type Props = { open: boolean; onOpenChange: (open: boolean) => void };

type Loaded = { name: string; format: UserFileFormat; data: string; report: ImportReport };

/** A JSON file is an array; anything else is read as CSV. */
function formatOf(name: string, data: string): UserFileFormat {
  return name.toLowerCase().endsWith('.json') || data.trimStart().startsWith('[') ? 'json' : 'csv';
}

/**
 * Creates users from a CSV or JSON file, as the Export button writes it. The
 * file is checked first (a dry run), so the operator sees how many rows will
 * be imported and why the others will not, before anything is created.
 */
export function ImportUsersDialog({ open, onOpenChange }: Props) {
  const { t } = useTranslation(['users', 'common']);
  const importUsers = useImportUsers({ inline: true });
  const [loaded, setLoaded] = useState<Loaded>();

  const close = () => {
    onOpenChange(false);
    setLoaded(undefined);
    importUsers.reset();
  };

  const check = async (file: File) => {
    setLoaded(undefined);
    const data = await file.text();
    const format = formatOf(file.name, data);
    importUsers.mutate(
      { format, data, dry_run: true },
      { onSuccess: (report) => setLoaded({ name: file.name, format, data, report }) },
    );
  };

  const rows = loaded?.report.rows ?? [];
  const failed = rows.filter((r) => r.error);
  const ready = rows.length - failed.length;
  // After the real import the report is its result: what was created and what it refused.
  const imported = loaded !== undefined && !loaded.report.dry_run;

  return (
    <Dialog open={open} onOpenChange={(next) => !next && close()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t('import.title')}</DialogTitle>
          <DialogDescription>{t('import.description')}</DialogDescription>
        </DialogHeader>
        <Field>
          <FieldLabel htmlFor="import-file">{t('import.file')}</FieldLabel>
          <Input
            id="import-file"
            type="file"
            accept=".csv,.json,text/csv,application/json"
            onChange={(e) => {
              const file = e.currentTarget.files?.[0];
              if (file) void check(file);
            }}
          />
          <FieldDescription>{t('import.fileHint')}</FieldDescription>
        </Field>
        {loaded && (
          <div className="grid gap-2 text-sm" aria-live="polite">
            <p className="tabular-nums">
              {imported
                ? t('import.result', { created: formatNumber(ready), count: rows.length })
                : t('import.ready', { ready: formatNumber(ready), count: rows.length })}
            </p>
            {failed.length > 0 && (
              <ul className="grid max-h-48 gap-1 overflow-y-auto rounded-md border p-2 text-xs">
                {failed.map((r) => (
                  <li key={r.row} className="flex gap-2">
                    <span className="text-muted-foreground tabular-nums">
                      {t('import.row', { row: r.row })}
                    </span>
                    <span className="font-mono">{r.name || t('import.noName')}</span>
                    <span className="ml-auto text-right text-destructive">
                      {reason(r.error ?? '')}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
        {importUsers.error && <FieldError role="alert">{importUsers.error.message}</FieldError>}
        <DialogFooter>
          {imported ? (
            <Button onClick={close}>{t('common:done')}</Button>
          ) : (
            <>
              <Button variant="outline" onClick={close}>
                {t('common:cancel')}
              </Button>
              <Button
                disabled={!loaded || ready === 0 || importUsers.isPending}
                onClick={() =>
                  loaded &&
                  importUsers.mutate(
                    { format: loaded.format, data: loaded.data, dry_run: false },
                    {
                      onSuccess: (report) => {
                        if (report.created > 0) {
                          toast.success(t('import.imported', { count: report.created }));
                        }
                        // Rows can still be refused (a limit reached since the check): keep them on screen.
                        if (report.rows.some((r) => r.error)) setLoaded({ ...loaded, report });
                        else close();
                      },
                    },
                  )
                }
              >
                {ready > 0 ? t('import.submit', { count: ready }) : t('page.import')}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
