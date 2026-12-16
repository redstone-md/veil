import { useState } from 'react';
import { toast } from 'sonner';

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
  const importUsers = useImportUsers();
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

  return (
    <Dialog open={open} onOpenChange={(next) => !next && close()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Import users</DialogTitle>
          <DialogDescription>
            Each row becomes a new user with a new key. Groups are matched by name.
          </DialogDescription>
        </DialogHeader>
        <Field>
          <FieldLabel htmlFor="import-file">CSV or JSON file</FieldLabel>
          <Input
            id="import-file"
            type="file"
            accept=".csv,.json,text/csv,application/json"
            onChange={(e) => {
              const file = e.currentTarget.files?.[0];
              if (file) void check(file);
            }}
          />
          <FieldDescription>Use the columns of an export. Only name is required.</FieldDescription>
        </Field>
        {loaded && (
          <div className="grid gap-2 text-sm" aria-live="polite">
            <p>
              <span className="font-medium tabular-nums">{ready}</span> of{' '}
              <span className="tabular-nums">{rows.length}</span> users ready to import
            </p>
            {failed.length > 0 && (
              <ul className="grid max-h-48 gap-1 overflow-y-auto rounded-md border p-2 text-xs">
                {failed.map((r) => (
                  <li key={r.row} className="flex gap-2">
                    <span className="text-muted-foreground tabular-nums">Row {r.row}</span>
                    <span className="font-mono">{r.name || 'No name'}</span>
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
          <Button variant="outline" onClick={close}>
            Cancel
          </Button>
          <Button
            disabled={!loaded || ready === 0 || importUsers.isPending}
            onClick={() =>
              loaded &&
              importUsers.mutate(
                { format: loaded.format, data: loaded.data, dry_run: false },
                {
                  onSuccess: (report) => {
                    toast.success(`Imported ${report.created} users`);
                    close();
                  },
                },
              )
            }
          >
            {ready > 0 ? `Import ${ready} ${ready === 1 ? 'user' : 'users'}` : 'Import'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
