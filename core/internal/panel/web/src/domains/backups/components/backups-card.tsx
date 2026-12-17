import { toast } from 'sonner';

import { Confirm } from '@/shared/components/confirm';
import { useClock } from '@/shared/lib/clock';
import { formatAgo, formatBytes, formatClock, formatDate } from '@/shared/lib/format';
import { Alert, AlertDescription, AlertTitle } from '@/shared/ui/alert';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Skeleton } from '@/shared/ui/skeleton';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table';

import { backupPath, useBackUpNow, useBackups, useDeleteBackup } from '../api';
import type { BackupFile } from '../types';
import { ScheduleForm } from './schedule-form';

function SnapshotRow({ file }: { file: BackupFile }) {
  const remove = useDeleteBackup();
  return (
    <TableRow>
      <TableCell className="pl-4">
        <div className="grid">
          <span>
            {formatDate(file.created_at)}, {formatClock(file.created_at)}
          </span>
          <span className="font-mono text-xs text-muted-foreground">{file.name}</span>
        </div>
      </TableCell>
      <TableCell className="text-right font-mono">{formatBytes(file.size)}</TableCell>
      <TableCell className="pr-4 text-right">
        <div className="flex justify-end gap-2">
          <Button asChild variant="outline" size="sm">
            <a href={backupPath(file.name)} download={file.name}>
              Download
            </a>
          </Button>
          <Confirm
            trigger={
              <Button variant="outline" size="sm" className="text-destructive">
                Delete
              </Button>
            }
            title="Delete this snapshot?"
            description={`${file.name} is removed from the server. Copies you downloaded stay.`}
            action="Delete"
            onConfirm={() =>
              remove.mutate(file.name, {
                onSuccess: () => toast.success('Snapshot deleted'),
                onError: (e) => toast.error(e.message),
              })
            }
          />
        </div>
      </TableCell>
    </TableRow>
  );
}

/** Settings → Backups: the snapshot schedule and the snapshots on disk. Owners only. */
export function BackupsCard() {
  const backups = useBackups().data;
  const now = useClock((t) => Math.floor(t / 60) * 60);
  const backUp = useBackUpNow();

  if (!backups) return <Skeleton className="h-56 max-w-3xl" />;
  if (!backups.available) {
    return (
      <Card className="max-w-3xl">
        <CardHeader>
          <CardTitle>Backups</CardTitle>
          <CardDescription>
            This panel stores its data in PostgreSQL, so it takes no snapshots of its own. Back the
            database up with pg_dump, or run “veil panel backup” for a SQLite copy.
          </CardDescription>
        </CardHeader>
      </Card>
    );
  }
  return (
    <Card className="max-w-3xl">
      <CardHeader>
        <CardTitle>Backups</CardTitle>
        <CardDescription>
          Snapshots of the panel database go to <span className="font-mono">{backups.dir}</span>.
          They do not hold panel.key: copy it off this server once, and the snapshots regularly.
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-6">
        <ScheduleForm settings={backups.settings} />
        {backups.last_error && backups.last_attempt_at && (
          <Alert variant="destructive">
            <AlertTitle>
              The last backup failed {formatAgo(backups.last_attempt_at, now)}
            </AlertTitle>
            <AlertDescription>{backups.last_error}</AlertDescription>
          </Alert>
        )}
        <div className="grid gap-2">
          <div className="flex items-center justify-between gap-2">
            <h3 className="font-medium">Snapshots</h3>
            <Button
              variant="outline"
              size="sm"
              disabled={backUp.isPending}
              onClick={() =>
                backUp.mutate(undefined, {
                  onSuccess: (f) => toast.success(`Snapshot written: ${formatBytes(f.size)}`),
                  onError: (e) => toast.error(e.message),
                })
              }
            >
              {backUp.isPending ? 'Backing up…' : 'Back up now'}
            </Button>
          </div>
          <div className="overflow-hidden rounded-md border">
            <Table>
              <TableHeader className="bg-muted">
                <TableRow>
                  <TableHead className="pl-4">Taken</TableHead>
                  <TableHead className="text-right">Size</TableHead>
                  <TableHead className="pr-4" />
                </TableRow>
              </TableHeader>
              <TableBody>
                {backups.snapshots.length === 0 && (
                  <TableRow>
                    <TableCell colSpan={3} className="py-8 text-center text-muted-foreground">
                      No snapshots yet.
                    </TableCell>
                  </TableRow>
                )}
                {backups.snapshots.map((f) => (
                  <SnapshotRow key={f.name} file={f} />
                ))}
              </TableBody>
            </Table>
          </div>
        </div>
      </CardContent>
    </Card>
  );
}
