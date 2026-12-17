import { useTranslation } from 'react-i18next';
import { CircleCheck } from 'lucide-react';
import { Link } from 'react-router';

import { cn } from '@/shared/lib/utils';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card';

import type { Attention } from './attention';

/** The short list of things that need a person. */
export function AttentionCard({ items }: { items: Attention[] }) {
  const { t } = useTranslation('overview');
  return (
    <Card className="gap-2">
      <CardHeader>
        <CardTitle>{t('attention.title')}</CardTitle>
      </CardHeader>
      <CardContent className="px-0">
        {items.length === 0 ? (
          <p className="flex items-center gap-2 px-6 py-6 text-sm text-muted-foreground">
            <CircleCheck className="size-4 text-emerald-400" />
            {t('attention.none')}
          </p>
        ) : (
          <ul className="divide-y">
            {items.map((a) => (
              <li key={a.id} className="flex items-center gap-3 px-6 py-3">
                <span
                  className={cn(
                    'size-1.5 shrink-0 rounded-full',
                    a.tone === 'bad' ? 'bg-destructive' : 'bg-chart-3',
                  )}
                  aria-hidden
                />
                <div className="grid min-w-0 flex-1 gap-0.5">
                  <span className="truncate text-sm">{a.title}</span>
                  <span className="truncate text-xs text-muted-foreground">{a.detail}</span>
                </div>
                <Button asChild variant="outline" size="sm">
                  <Link to={a.to}>{a.action}</Link>
                </Button>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}
