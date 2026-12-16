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
  const save = useSetNodeGroups();
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>
            Groups of <span className="font-mono">{node.name}</span>
          </DialogTitle>
          <DialogDescription>
            Users of these groups get this node in their link. A node serves at least one group.
          </DialogDescription>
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
              { onSuccess: () => (toast.success('Groups saved'), onOpenChange(false)) },
            );
          }}
        >
          {groups.map((g) => (
            <Label key={g.id} className="flex items-center gap-2 font-normal">
              <Checkbox name="groups" value={g.id} defaultChecked={node.group_ids.includes(g.id)} />
              {g.name}
              <span className="text-xs text-muted-foreground">{g.users} users</span>
            </Label>
          ))}
        </form>
        {save.error && <FieldError role="alert">{save.error.message}</FieldError>}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button type="submit" form="node-groups" disabled={save.isPending}>
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
