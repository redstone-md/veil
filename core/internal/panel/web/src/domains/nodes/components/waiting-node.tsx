import { toast } from 'sonner';

import { useCan } from '@/domains/access/api';
import type { WaitingNode } from '@/shared/api/types';
import { CommandBlock } from '@/shared/components/command-block';
import { Confirm } from '@/shared/components/confirm';
import { useClock } from '@/shared/lib/clock';
import { formatSpan } from '@/shared/lib/format';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';

import { useDeleteNode, useNewJoinCommand } from '../api';

/**
 * A node whose join command has not been run yet. The panel keeps only a hash
 * of the token, so the command can be shown again only by issuing a new one.
 */
export function WaitingNodeView({ node, onRemoved }: { node: WaitingNode; onRemoved: () => void }) {
  const reissue = useNewJoinCommand();
  const remove = useDeleteNode();
  const manage = useCan()('nodes:write');
  const now = useClock((t) => Math.floor(t / 60) * 60);
  const left = node.expires_at - now;
  return (
    <div className="grid min-w-0 flex-1 content-start gap-4 p-4 md:p-6">
      <div className="flex flex-wrap items-start gap-3">
        <div className="grid gap-1">
          <h1 className="font-mono text-2xl font-semibold">{node.name}</h1>
          <p className="text-sm text-muted-foreground">
            Not joined yet · the join command{' '}
            {left > 0 ? `works for ${formatSpan(left)} more` : 'has expired'}
          </p>
        </div>
        {manage && (
          <Confirm
            trigger={
              <Button variant="outline" className="ml-auto text-destructive">
                Cancel node
              </Button>
            }
            title={`Cancel ${node.name}?`}
            description="Its join command stops working."
            action="Cancel node"
            onConfirm={() => remove.mutate(node.id, { onSuccess: onRemoved })}
          />
        )}
      </div>
      <Card className="max-w-2xl">
        <CardHeader>
          <CardTitle>Join command</CardTitle>
          <CardDescription>
            Lost the command? Issue a new one; the old one stops working. Run it as root on the
            server, which needs the veil binary installed.
          </CardDescription>
        </CardHeader>
        <CardContent className="grid gap-3">
          {reissue.data && <CommandBlock command={reissue.data.command} />}
          {manage && (
            <Button
              variant="outline"
              className="w-fit"
              disabled={reissue.isPending}
              onClick={() => reissue.mutate(node.id, { onError: (e) => toast.error(e.message) })}
            >
              {reissue.data ? 'Issue another' : 'Issue a new join command'}
            </Button>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
