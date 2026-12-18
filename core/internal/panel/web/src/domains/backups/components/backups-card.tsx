import { Trans, useTranslation } from 'react-i18next';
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
  const { t } = useTranslation(['backups', 'common']);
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
              {t('download')}
            </a>
          </Button>
          <Confirm
            trigger={
              <Button variant="outline" size="sm" className="text-destructive">
                {t('common:delete')}
              </Button>
            }
            title={t('deleteTitle')}
            description={t('deleteText', { name: file.name })}
            action={t('common:delete')}
            onConfirm={() =>
              remove.mutate(file.name, {
                onSuccess: () => toast.success(t('deleted')),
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
  const now = useClock((s) => Math.floor(s / 60) * 60);
  const backUp = useBackUpNow();
  const { t } = useTranslation('backups');

  if (!backups) return <Skeleton className="h-56 max-w-3xl" />;
  if (!backups.available) {
    return (
      <Card className="max-w-3xl">
        <CardHeader>
          <CardTitle>{t('title')}</CardTitle>
          <CardDescription>{t('postgres')}</CardDescription>
        </CardHeader>
      </Card>
    );
  }
  return (
    <Card className="max-w-3xl">
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
        <CardDescription>
          <Trans
            t={t}
            i18nKey="where"
            values={{ dir: backups.dir }}
            components={{ code: <span className="font-mono" /> }}
          />
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-6">
        <ScheduleForm settings={backups.settings} />
        {backups.last_error && backups.last_attempt_at && (
          <Alert variant="destructive">
            <AlertTitle>
              {t('lastFailed', { when: formatAgo(backups.last_attempt_at, now) })}
            </AlertTitle>
            <AlertDescription>{backups.last_error}</AlertDescription>
          </Alert>
        )}
        <div className="grid gap-2">
          <div className="flex items-center justify-between gap-2">
            <h3 className="font-medium">{t('snapshots')}</h3>
            <Button
              variant="outline"
              size="sm"
              disabled={backUp.isPending}
              onClick={() =>
                backUp.mutate(undefined, {
                  onSuccess: (f) => toast.success(t('written', { size: formatBytes(f.size) })),
                  onError: (e) => toast.error(e.message),
                })
              }
            >
              {backUp.isPending ? t('backingUp') : t('backUpNow')}
            </Button>
          </div>
          <div className="overflow-hidden rounded-md border">
            <Table>
              <TableHeader className="bg-muted">
                <TableRow>
                  <TableHead className="pl-4">{t('taken')}</TableHead>
                  <TableHead className="text-right">{t('size')}</TableHead>
                  <TableHead className="pr-4" />
                </TableRow>
              </TableHeader>
              <TableBody>
                {backups.snapshots.length === 0 && (
                  <TableRow>
                    <TableCell colSpan={3} className="py-8 text-center text-muted-foreground">
                      {t('empty')}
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
