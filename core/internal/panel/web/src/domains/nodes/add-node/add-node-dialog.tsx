import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { useNavigate } from 'react-router';

import { useGroups } from '@/domains/groups/api';
import { useDefaults } from '@/shared/api/defaults';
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

import { isFullNode, isJoined, useCreateNode, useNodes } from '../api';
import { useMode } from '../mode';
import { ConnectedStep, DescribeStep, InstallStep, Stepper } from './steps';

type Issued = JoinCommand & { name: string; at: number };

/** Adds a node in three steps; the third arrives by itself once the node joins. */
export function AddNodeDialog() {
  const { t } = useTranslation('nodes', { keyPrefix: 'add' });
  const open = useUi((s) => s.overlay === 'add-node');
  const close = useUi((s) => s.close);
  const navigate = useNavigate();
  const fleet = useMode() === 'fleet';
  const groups = useGroups().data ?? [];
  const defaults = useDefaults().data;
  const nodes = useNodes().data ?? [];
  const create = useCreateNode({ inline: true });
  const now = useClock((s) => Math.floor(s / 60) * 60);
  const [issued, setIssued] = useState<Issued>();

  // The node that redeemed this command: same name, joined after the command was issued.
  const joined = issued
    ? nodes.filter(isFullNode).find((n) => n.name === issued.name && n.created_at >= issued.at - 5)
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
            {fleet ? t('node') : nodes.some(isJoined) ? t('second') : t('server')}
          </DialogTitle>
          <DialogDescription>
            {fleet
              ? t('summary', {
                  nodes: t('nodes', { count: nodes.filter(isJoined).length }),
                  groups: t('groups', { count: groups.length }),
                })
              : t('secondHint')}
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
              {t('create')}
            </Button>
          )}
          {step === 1 && (
            <Button variant="outline" onClick={finish}>
              {t('later')}
            </Button>
          )}
          {step === 2 && joined && (
            <Button
              onClick={() => {
                finish();
                void navigate(`/nodes?node=${encodeURIComponent(joined.id)}`);
              }}
            >
              {t('open')}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
