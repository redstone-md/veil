import { PageTitle } from '@/shared/components/page-title';
import { Skeleton } from '@/shared/ui/skeleton';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/shared/ui/tabs';

import { useChannels, useNotifySettings } from './api';
import { ChannelTable } from './components/channel-table';
import { ThresholdsCard } from './components/thresholds-card';

/** Where panel events go: webhooks and Telegram bots, and when warnings are sent. */
export function NotificationsPage() {
  const channels = useChannels().data;
  const settings = useNotifySettings().data;
  const webhooks = channels?.filter((c) => c.kind === 'webhook') ?? [];
  const bots = channels?.filter((c) => c.kind === 'telegram') ?? [];

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle
        title="Notifications"
        summary="Send user, node and security events to webhooks and Telegram. Failed deliveries are retried for about 15 hours."
      />
      {!channels ? (
        <Skeleton className="h-48" />
      ) : (
        <Tabs defaultValue="webhook">
          <TabsList>
            <TabsTrigger value="webhook">
              Webhooks {webhooks.length > 0 && `· ${webhooks.length}`}
            </TabsTrigger>
            <TabsTrigger value="telegram">
              Telegram {bots.length > 0 && `· ${bots.length}`}
            </TabsTrigger>
          </TabsList>
          <TabsContent value="webhook">
            <ChannelTable kind="webhook" channels={webhooks} />
          </TabsContent>
          <TabsContent value="telegram">
            <ChannelTable kind="telegram" channels={bots} />
          </TabsContent>
        </Tabs>
      )}
      {settings && <ThresholdsCard settings={settings} />}
    </div>
  );
}
