import { useTranslation } from 'react-i18next';
import { Search } from 'lucide-react';
import { type ReactNode, useState } from 'react';

import { BulkActions } from '@/domains/nodes/control/components/bulk-actions';
import { countryName, flag } from '@/domains/nodes/details/countries';
import { ANY_COUNTRY, CountryFilter, inCountry } from '@/domains/nodes/details/country-filter';
import type { JoinedNode, Node } from '@/shared/api/types';
import { formatNumber, formatRate } from '@/shared/lib/format';
import { cn } from '@/shared/lib/utils';
import { Checkbox } from '@/shared/ui/checkbox';
import { Input } from '@/shared/ui/input';
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group';

type Filter = 'all' | 'online' | 'offline' | 'waiting';

const DOT: Record<Node['state'], string> = {
  online: 'bg-emerald-400',
  offline: 'bg-destructive',
  waiting: 'bg-muted-foreground',
};

/**
 * Every node, filterable by name and state; the chosen one is open beside it.
 * With `bulk`, joined nodes get checkboxes to run a command on many at once.
 */
export function NodeList({
  nodes,
  selected,
  onSelect,
  bulk = false,
  footer,
}: {
  nodes: Node[];
  selected?: string;
  onSelect: (id: string) => void;
  bulk?: boolean;
  /** Shown under the list, such as the fleet's costs. */
  footer?: ReactNode;
}) {
  const { t } = useTranslation('nodes', { keyPrefix: 'list' });
  const [query, setQuery] = useState('');
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const toggle = (id: string, on: boolean) =>
    setPicked((prev) => {
      const next = new Set(prev);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });
  const pickedNodes = nodes.filter(
    (n): n is JoinedNode => n.state !== 'waiting' && picked.has(n.id),
  );
  const [filter, setFilter] = useState<Filter>('all');
  const [country, setCountry] = useState(ANY_COUNTRY);
  const count = (s: Filter) =>
    s === 'all' ? nodes.length : nodes.filter((n) => n.state === s).length;
  const shown = nodes.filter(
    (n) =>
      (filter === 'all' || n.state === filter) &&
      inCountry(n, country) &&
      n.name.toLowerCase().includes(query.trim().toLowerCase()),
  );
  return (
    <aside className="flex w-full shrink-0 flex-col gap-3 border-b p-4 lg:w-80 lg:border-r lg:border-b-0">
      <div className="relative">
        <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
        <Input
          aria-label={t('filter')}
          placeholder={t('filterPlaceholder')}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          className="pl-8"
        />
      </div>
      <ToggleGroup
        type="single"
        variant="outline"
        size="sm"
        value={filter}
        onValueChange={(v) => setFilter((v || 'all') as Filter)}
        className="w-full"
      >
        {(['all', 'online', 'offline', 'waiting'] as const).map((s) => (
          <ToggleGroupItem key={s} value={s} className="flex-1">
            {t(`state.${s}`)}
            <span className="ml-1 text-muted-foreground tabular-nums">
              {formatNumber(count(s))}
            </span>
          </ToggleGroupItem>
        ))}
      </ToggleGroup>
      <CountryFilter nodes={nodes} value={country} onValueChange={setCountry} />
      {pickedNodes.length > 0 && (
        <BulkActions nodes={pickedNodes} onClear={() => setPicked(new Set())} />
      )}
      <ul className="grid gap-0.5" aria-label={t('label')}>
        {shown.map((n) => (
          <li key={n.id} className="flex items-center gap-1">
            {bulk && (
              <Checkbox
                aria-label={t('select', { name: n.name })}
                disabled={n.state === 'waiting'}
                checked={picked.has(n.id)}
                onCheckedChange={(v) => toggle(n.id, v === true)}
                className="ml-1"
              />
            )}
            <button
              type="button"
              aria-current={n.id === selected ? 'true' : undefined}
              onClick={() => onSelect(n.id)}
              className={cn(
                'flex h-9 w-full items-center gap-2.5 rounded-md px-2.5 text-left text-sm hover:bg-muted',
                n.id === selected &&
                  'bg-accent shadow-[inset_2px_0_0_var(--primary)] hover:bg-accent',
              )}
            >
              <span className={cn('size-1.5 shrink-0 rounded-full', DOT[n.state])} aria-hidden />
              <span className="min-w-0 flex-1 truncate font-mono">{n.name}</span>
              {n.state !== 'waiting' && n.country && (
                <span title={countryName(n.country)} aria-label={countryName(n.country)}>
                  {flag(n.country)}
                </span>
              )}
              <span className="text-xs text-muted-foreground tabular-nums">
                {n.state === 'online'
                  ? n.info?.draining
                    ? t('draining')
                    : n.traffic.cap_reached
                      ? t('capped')
                      : formatRate(n.rate_bps)
                  : n.state === 'offline'
                    ? t('down')
                    : t('notJoined')}
              </span>
            </button>
          </li>
        ))}
        {shown.length === 0 && (
          <li className="px-2.5 py-6 text-center text-xs text-muted-foreground">{t('empty')}</li>
        )}
      </ul>
      {footer}
    </aside>
  );
}
