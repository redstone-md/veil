import { Trans, useTranslation } from 'react-i18next';
import { toast } from 'sonner';

import type { Group, JoinedNode } from '@/shared/api/types';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { FieldError } from '@/shared/ui/field';
import { Label } from '@/shared/ui/label';

import { useSetNodeGroups } from '../api';

type Props = {
  node: JoinedNode;
  groups: Group[];
  open: boolean;
  onOpenChange: (open: boolean) => void;
};

/** The groups a node serves; every user of those groups gets it in their link. */
export function NodeGroupsDialog({ node, groups, open, onOpenChange }: Props) {
  const { t } = useTranslation(['nodes', 'common']);
  const save = useSetNodeGroups({ inline: true });
  // Closing forgets the last attempt, so the next opening starts clean.
  const openChange = (next: boolean) => {
    if (!next) save.reset();
    onOpenChange(next);
  };
  return (
    <Dialog open={open} onOpenChange={openChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>
            <Trans
              t={t}
              i18nKey="groups.title"
              values={{ name: node.name }}
              components={{ name: <span className="font-mono" /> }}
            />
          </DialogTitle>
          <DialogDescription>{t('groups.description')}</DialogDescription>
        </DialogHeader>
        <form
          id="node-groups"
          className="grid gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            const ids = new FormData(e.currentTarget)
              .getAll('groups')
              .filter((g): g is string => typeof g === 'string');
            save.mutate(
              { id: node.id, group_ids: ids },
              { onSuccess: () => (toast.success(t('groups.saved')), openChange(false)) },
            );
          }}
        >
          {groups.map((g) => (
            <Label key={g.id} className="flex items-center gap-2 font-normal">
              <Checkbox name="groups" value={g.id} defaultChecked={node.group_ids.includes(g.id)} />
              {g.name}
              <span className="text-xs text-muted-foreground">
                {t('groups.users', { count: g.users })}
              </span>
            </Label>
          ))}
        </form>
        {save.error && <FieldError role="alert">{save.error.message}</FieldError>}
        <DialogFooter>
          <Button variant="outline" onClick={() => openChange(false)}>
            {t('common:cancel')}
          </Button>
          <Button type="submit" form="node-groups" disabled={save.isPending}>
            {t('common:save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
