import { MoreHorizontal } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

import type { Admin, Role } from '@/shared/api/types';
import { Confirm } from '@/shared/components/confirm';
import { Button } from '@/shared/ui/button';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/shared/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';

import { useResetAdmin2fa } from '@/domains/account/api';

import { useCan, useDeleteAdmin, usePatchAdmin, useResetAdminPassword } from '../api';
import { roleName } from '../labels';
import { AccessDialog } from './access-dialog';
import { useAccessChoice } from './access-fields';
import { useGrantableRoles } from './role-select';
import { SecretOnce } from './secret-once';

const failed = (e: Error) => toast.error(e.message);

/** The row menu of another admin: role, sign-in on or off, a new password, removal. */
export function AdminActions({ admin }: { admin: Admin }) {
  const roles = useGrantableRoles();
  const patch = usePatchAdmin();
  const reset = useResetAdminPassword();
  const remove = useDeleteAdmin();
  const reset2fa = useResetAdmin2fa();
  const can = useCan();
  const hasFactor = admin.totp || admin.passkeys > 0;
  const { scoped, choice } = useAccessChoice();
  const [confirm, setConfirm] = useState<'reset' | 'reset-2fa' | 'delete' | null>(null);
  const [editing, setEditing] = useState(false);
  const [password, setPassword] = useState<string | null>(null);
  const name = admin.username;
  const { t } = useTranslation('access', { keyPrefix: 'adminActions' });

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon" aria-label={t('menu', { name })}>
            <MoreHorizontal className="size-4" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          {choice && (
            <DropdownMenuItem onSelect={() => setEditing(true)}>
              {t('changeAccess')}
            </DropdownMenuItem>
          )}
          {!scoped && (
            <DropdownMenuSub>
              <DropdownMenuSubTrigger>{t('changeRole')}</DropdownMenuSubTrigger>
              <DropdownMenuSubContent>
                <DropdownMenuRadioGroup
                  value={admin.role}
                  onValueChange={(role) =>
                    patch.mutate(
                      { username: name, role: role as Role },
                      {
                        onSuccess: () =>
                          toast.success(t('roleChanged', { name, role: roleName(role as Role) })),
                        onError: failed,
                      },
                    )
                  }
                >
                  {roles.map((r) => (
                    <DropdownMenuRadioItem key={r} value={r}>
                      {roleName(r)}
                    </DropdownMenuRadioItem>
                  ))}
                </DropdownMenuRadioGroup>
              </DropdownMenuSubContent>
            </DropdownMenuSub>
          )}
          <DropdownMenuItem
            onSelect={() =>
              patch.mutate({ username: name, disabled: !admin.disabled }, { onError: failed })
            }
          >
            {admin.disabled ? t('enable') : t('disable')}
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => setConfirm('reset')}>
            {t('resetPassword')}
          </DropdownMenuItem>
          {hasFactor && can('owners:manage') && (
            <DropdownMenuItem onSelect={() => setConfirm('reset-2fa')}>
              {t('reset2fa')}
            </DropdownMenuItem>
          )}
          <DropdownMenuSeparator />
          <DropdownMenuItem variant="destructive" onSelect={() => setConfirm('delete')}>
            {t('remove')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {editing && <AccessDialog admin={admin} open onOpenChange={setEditing} />}
      <Confirm
        open={confirm === 'reset'}
        onOpenChange={(o) => !o && setConfirm(null)}
        title={t('resetPasswordTitle', { name })}
        description={t('resetPasswordText')}
        action={t('resetPassword')}
        onConfirm={() =>
          reset.mutate(name, {
            onSuccess: (res) => setPassword(res.password ?? null),
            onError: failed,
          })
        }
      />
      <Confirm
        open={confirm === 'reset-2fa'}
        onOpenChange={(o) => !o && setConfirm(null)}
        title={t('reset2faTitle', { name })}
        description={t('reset2faText')}
        action={t('reset')}
        onConfirm={() =>
          reset2fa.mutate(name, {
            onSuccess: () => toast.success(t('reset2faDone', { name })),
            onError: failed,
          })
        }
      />
      <Confirm
        open={confirm === 'delete'}
        onOpenChange={(o) => !o && setConfirm(null)}
        title={t('removeTitle', { name })}
        description={t('removeText')}
        action={t('remove')}
        onConfirm={() =>
          remove.mutate(name, {
            onSuccess: () => toast.success(t('removed', { name })),
            onError: failed,
          })
        }
      />
      <Dialog open={password !== null} onOpenChange={(o) => !o && setPassword(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t('newPasswordTitle', { name })}</DialogTitle>
          </DialogHeader>
          {password && <SecretOnce title={t('oneTimePassword')} secret={password} />}
          <DialogFooter>
            <Button onClick={() => setPassword(null)}>{t('done')}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
