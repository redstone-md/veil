import { useTranslation } from 'react-i18next';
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
  const { t } = useTranslation('nodes', { keyPrefix: 'waiting' });
  const reissue = useNewJoinCommand();
  const remove = useDeleteNode();
  const manage = useCan()('nodes:write');
  const now = useClock((s) => Math.floor(s / 60) * 60);
  const left = node.expires_at - now;
  return (
    <div className="grid min-w-0 flex-1 content-start gap-4 p-4 md:p-6">
      <div className="flex flex-wrap items-start gap-3">
        <div className="grid gap-1">
          <h1 className="font-mono text-2xl font-semibold">{node.name}</h1>
          <p className="text-sm text-muted-foreground">
            {left > 0 ? t('worksFor', { span: formatSpan(left) }) : t('expired')}
          </p>
        </div>
        {manage && (
          <Confirm
            trigger={
              <Button variant="outline" className="ml-auto text-destructive">
                {t('cancel')}
              </Button>
            }
            title={t('cancelTitle', { name: node.name })}
            description={t('cancelDescription')}
            action={t('cancel')}
            onConfirm={() => remove.mutate(node.id, { onSuccess: onRemoved })}
          />
        )}
      </div>
      <Card className="max-w-2xl">
        <CardHeader>
          <CardTitle>{t('command')}</CardTitle>
          <CardDescription>{t('commandDescription')}</CardDescription>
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
              {reissue.data ? t('another') : t('issue')}
            </Button>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
