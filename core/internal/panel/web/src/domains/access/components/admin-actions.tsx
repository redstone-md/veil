import { MoreHorizontal } from 'lucide-react';
import { useState } from 'react';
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
import { ROLE_LABEL } from '../labels';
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

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon" aria-label={`Actions for ${name}`}>
            <MoreHorizontal className="size-4" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          {choice && (
            <DropdownMenuItem onSelect={() => setEditing(true)}>Change access</DropdownMenuItem>
          )}
          {!scoped && (
            <DropdownMenuSub>
              <DropdownMenuSubTrigger>Change role</DropdownMenuSubTrigger>
              <DropdownMenuSubContent>
                <DropdownMenuRadioGroup
                  value={admin.role}
                  onValueChange={(role) =>
                    patch.mutate(
                      { username: name, role: role as Role },
                      {
                        onSuccess: () =>
                          toast.success(`${name} is now ${ROLE_LABEL[role as Role]}`),
                        onError: failed,
                      },
                    )
                  }
                >
                  {roles.map((r) => (
                    <DropdownMenuRadioItem key={r} value={r}>
                      {ROLE_LABEL[r]}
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
            {admin.disabled ? 'Enable sign-in' : 'Disable sign-in'}
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => setConfirm('reset')}>Reset password</DropdownMenuItem>
          {hasFactor && can('owners:manage') && (
            <DropdownMenuItem onSelect={() => setConfirm('reset-2fa')}>
              Reset two-step verification
            </DropdownMenuItem>
          )}
          <DropdownMenuSeparator />
          <DropdownMenuItem variant="destructive" onSelect={() => setConfirm('delete')}>
            Remove
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {editing && <AccessDialog admin={admin} open onOpenChange={setEditing} />}
      <Confirm
        open={confirm === 'reset'}
        onOpenChange={(o) => !o && setConfirm(null)}
        title={`Reset ${name}'s password?`}
        description="Their current password stops working and they are signed out. You get a one-time password to hand over."
        action="Reset password"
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
        title={`Reset ${name}'s two-step verification?`}
        description="Their authenticator app, recovery codes and passkeys stop working and they are signed out. Their password stays. Do this when they lost their phone or keys."
        action="Reset"
        onConfirm={() =>
          reset2fa.mutate(name, {
            onSuccess: () => toast.success(`${name} can set up two-step verification again`),
            onError: failed,
          })
        }
      />
      <Confirm
        open={confirm === 'delete'}
        onOpenChange={(o) => !o && setConfirm(null)}
        title={`Remove ${name}?`}
        description="They are signed out at once, and the API tokens they made stop working."
        action="Remove"
        onConfirm={() =>
          remove.mutate(name, {
            onSuccess: () => toast.success(`${name} removed`),
            onError: failed,
          })
        }
      />
      <Dialog open={password !== null} onOpenChange={(o) => !o && setPassword(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>New password for {name}</DialogTitle>
          </DialogHeader>
          {password && <SecretOnce title="One-time password" secret={password} />}
          <DialogFooter>
            <Button onClick={() => setPassword(null)}>Done</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
