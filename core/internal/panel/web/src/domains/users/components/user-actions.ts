import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

import type { PatchUserBody, User } from '@/shared/api/types';

import {
  useDeleteUsers,
  usePatchEachUser,
  usePatchUsers,
  useResetUsages,
  type UserPatch,
  type UserResult,
} from '../api';

/**
 * The writes on users that the bulk bar and the user sheet share. Each says
 * in a toast how many users it reached and which refused it, and why; it
 * answers the IDs it reached. It waits on the write itself,
 * not on an onSuccess of the caller: the action can take every selected
 * user out of the filter, and the bar with them.
 */
export function useUserActions() {
  const { t } = useTranslation('users');
  const patch = usePatchUsers();
  const patchEach = usePatchEachUser();
  const remove = useDeleteUsers();
  const resetUsage = useResetUsages();

  const report = async (label: string, users: User[], write: Promise<UserResult[]>) => {
    const results = await write;
    const names = new Map(users.map((u) => [u.id, u.name]));
    const refused = results.filter((r) => r.error !== undefined);
    const reached = results.filter((r) => r.error === undefined).map((r) => r.id);
    if (reached.length > 0) toast.success(t('bulk.done', { label, count: reached.length }));
    if (refused.length > 0) {
      toast.error(t('bulk.refused', { label, count: refused.length }), {
        description: refused.map((r) => `${names.get(r.id) ?? r.id}: ${r.error}`).join('\n'),
      });
    }
    return reached;
  };
  const ids = (users: User[]) => users.map((u) => u.id);

  return {
    busy: patch.isPending || patchEach.isPending || remove.isPending || resetUsage.isPending,
    /** Gives every user the same patch, under one label. */
    apply: (label: string, users: User[], body: PatchUserBody) =>
      report(label, users, patch.mutateAsync({ ids: ids(users), patch: body })),
    /** Sends each user their own patch, under one label. */
    applyEach: (label: string, users: User[], patches: UserPatch[]) =>
      report(label, users, patchEach.mutateAsync(patches)),
    setStatus: (users: User[], status: 'active' | 'revoked') =>
      report(
        status === 'active' ? t('bulk.enabled') : t('bulk.disabled'),
        users,
        patch.mutateAsync({ ids: ids(users), patch: { status } }),
      ),
    resetUsage: (users: User[]) =>
      report(t('bulk.resetDone'), users, resetUsage.mutateAsync(ids(users))),
    remove: (users: User[]) => report(t('bulk.deleted'), users, remove.mutateAsync(ids(users))),
  };
}
