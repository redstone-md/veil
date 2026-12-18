import { useTranslation } from 'react-i18next';

import { useCan } from '@/domains/access/api';
import { RetentionCard } from '@/domains/audit/components/retention-card';
import { BackupsCard } from '@/domains/backups/components/backups-card';
import { useDefaults } from '@/domains/groups/api';
import { UsageRetentionCard } from '@/domains/usage/components/usage-retention-card';
import { NewUserDefaultsCard } from '@/domains/users/components/new-user-defaults-card';
import { PageTitle } from '@/shared/components/page-title';
import { Skeleton } from '@/shared/ui/skeleton';

/**
 * The panel's settings, each card from the domain it belongs to: what new
 * users start with, how long the audit log and traffic history are kept, and
 * backups for owners.
 */
export function SettingsPage() {
  const defaults = useDefaults().data;
  const can = useCan();
  const canSave = can('settings:write');
  const { t } = useTranslation('users');

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle title={t('defaults.title')} summary={t('defaults.summary')} />
      {defaults ? (
        <>
          <NewUserDefaultsCard defaults={defaults} canSave={canSave} />
          <RetentionCard defaults={defaults} canSave={canSave} />
          <UsageRetentionCard defaults={defaults} canSave={canSave} />
        </>
      ) : (
        <Skeleton className="h-56 max-w-xl" />
      )}
      {can('backups:manage') && <BackupsCard />}
    </div>
  );
}
