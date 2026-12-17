import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { toast } from 'sonner';

import type { JoinedNode } from '@/shared/api/types';
import { cn } from '@/shared/lib/utils';
import { Badge } from '@/shared/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';

import { useProfiles, useSetNodeProfile } from '../api';
import { profileStateLabel, PROFILE_STATE_TONE } from '../labels';

/** Select's value for "no profile": Radix reserves the empty string. */
const NONE = 'none';

/** The node's profile: which one is assigned and whether the node runs it. */
export function NodeProfileCard({ node, manage }: { node: JoinedNode; manage: boolean }) {
  const { t } = useTranslation('nodes', { keyPrefix: 'profileCard' });
  const profiles = useProfiles().data ?? [];
  const assign = useSetNodeProfile();
  const { state, error, revision } = node.profile;
  const name = profiles.find((p) => p.id === node.profile_id)?.name;

  return (
    <Card className="gap-3">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          {t('title')}
          <Badge variant="outline" className={cn(PROFILE_STATE_TONE[state])}>
            {profileStateLabel(state)}
          </Badge>
        </CardTitle>
        <CardDescription>
          {t('description')}{' '}
          <Link to="/node-profiles" className="underline underline-offset-4">
            {t('edit')}
          </Link>
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-2 text-sm">
        {manage ? (
          <Select
            value={node.profile_id || NONE}
            onValueChange={(v) =>
              assign.mutate(
                { id: node.id, profile_id: v === NONE ? null : v },
                { onError: (e) => toast.error(e.message) },
              )
            }
          >
            <SelectTrigger aria-label={t('title')} className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={NONE}>{t('none')}</SelectItem>
              {profiles.map((p) => (
                <SelectItem key={p.id} value={p.id}>
                  {p.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : (
          <p>{name ?? t('noneRuns')}</p>
        )}
        {state === 'applied' && revision !== undefined && (
          <p className="text-muted-foreground">{t('revision', { revision })}</p>
        )}
        {state === 'pending' && <p className="text-muted-foreground">{t('pending')}</p>}
        {state === 'failed' && <p className="break-all text-destructive">{error}</p>}
        {state === 'unsupported' && <p className="text-muted-foreground">{t('unsupported')}</p>}
      </CardContent>
    </Card>
  );
}
