import { useQuery } from '@tanstack/react-query';

import { api, json } from '@/shared/api/client';
import { KEYS } from '@/shared/api/keys';
import { useWrite } from '@/shared/api/use-write';

import type { BackupFile, Backups, BackupSettings } from './types';

/** Where a snapshot downloads from; the browser sends the session cookie. */
export const backupPath = (name: string) => `/api/backups/${encodeURIComponent(name)}`;

/** The schedule, the latest attempt and the snapshots on disk. */
export function useBackups() {
  return useQuery({ queryKey: KEYS.backups, queryFn: () => api<Backups>('/api/backups') });
}

export function useSetBackupSettings() {
  return useWrite(
    (body: BackupSettings) =>
      api<BackupSettings>('/api/backups/settings', { method: 'PUT', ...json(body) }),
    [KEYS.backups],
  );
}

/** Takes a snapshot now; old ones past the number kept are deleted. */
export function useBackUpNow() {
  return useWrite(() => api<BackupFile>('/api/backups', { method: 'POST' }), [KEYS.backups]);
}

export function useDeleteBackup() {
  return useWrite(
    (name: string) => api<void>(backupPath(name), { method: 'DELETE' }),
    [KEYS.backups],
  );
}
