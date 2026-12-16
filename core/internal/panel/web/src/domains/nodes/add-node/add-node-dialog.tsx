import { useState } from 'react';
import { useNavigate } from 'react-router';

import { useMode } from '@/app/mode';
import { useDefaults, useGroups } from '@/domains/groups/api';
import type { JoinCommand } from '@/shared/api/types';
import { useClock } from '@/shared/lib/clock';
import { text } from '@/shared/lib/form';
import { useUi } from '@/shared/state/ui';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { FieldError } from '@/shared/ui/field';

import { isJoined, useCreateNode, useNodes } from '../api';
import { ConnectedStep, DescribeStep, InstallStep, Stepper } from './steps';

type Issued = JoinCommand & { name: string; at: number };

/** Adds a node in three steps; the third arrives by itself once the node joins. */
export function AddNodeDialog() {
  const open = useUi((s) => s.overlay === 'add-node');
  const close = useUi((s) => s.close);
  const navigate = useNavigate();
  const fleet = useMode() === 'fleet';
  const groups = useGroups().data ?? [];
  const defaults = useDefaults().data;
  const nodes = useNodes().data ?? [];
  const create = useCreateNode();
  const now = useClock((t) => Math.floor(t / 60) * 60);
  const [issued, setIssued] = useState<Issued>();

  // The node that redeemed this command: same name, joined after the command was issued.
  const joined = issued
    ? nodes.filter(isJoined).find((n) => n.name === issued.name && n.created_at >= issued.at - 5)
    : undefined;
  const step = !issued ? 0 : joined ? 2 : 1;

  const finish = () => {
    close();
    setIssued(undefined);
    create.reset();
  };

  return (
    <Dialog open={open} onOpenChange={(next) => !next && finish()}>
      <DialogContent className="gap-5 sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>
            {fleet ? 'Add node' : nodes.some(isJoined) ? 'Add a second server' : 'Add a server'}
          </DialogTitle>
          <DialogDescription>
            {fleet
              ? `${nodes.filter(isJoined).length} nodes in ${groups.length} groups`
              : 'A second server turns on the fleet view.'}
          </DialogDescription>
        </DialogHeader>
        <Stepper step={step} />
        {step === 0 && (
          <form
            id="add-node"
            onSubmit={(e) => {
              e.preventDefault();
              const data = new FormData(e.currentTarget);
              const name = text(data, 'name').trim();
              const group = text(data, 'group_id') || defaults?.group_id || groups[0]?.id || '';
              create.mutate(
                { name, group_id: group },
                {
                  onSuccess: (cmd) =>
                    setIssued({ ...cmd, name, at: Math.floor(Date.now() / 1000) }),
                },
              );
            }}
          >
            <DescribeStep groups={groups} defaultGroup={defaults?.group_id} fleet={fleet} />
          </form>
        )}
        {step === 1 && issued && <InstallStep issued={issued} now={now} />}
        {step === 2 && joined && <ConnectedStep node={joined} />}
        {create.error && <FieldError role="alert">{create.error.message}</FieldError>}
        <DialogFooter>
          {step === 0 && (
            <Button type="submit" form="add-node" disabled={create.isPending}>
              Create join command
            </Button>
          )}
          {step === 1 && (
            <Button variant="outline" onClick={finish}>
              Close, finish later
            </Button>
          )}
          {step === 2 && joined && (
            <Button
              onClick={() => {
                finish();
                void navigate(`/nodes?node=${encodeURIComponent(joined.id)}`);
              }}
            >
              Open node
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
