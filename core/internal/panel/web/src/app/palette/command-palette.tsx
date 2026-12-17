import { ArrowDown, ArrowUp, CornerDownLeft, Search } from 'lucide-react';
import { motion } from 'motion/react';
import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { cn } from '@/shared/lib/utils';
import { useUi } from '@/shared/state/ui';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/shared/ui/dialog';
import { Kbd } from '@/shared/ui/kbd';

import { useMode } from '../mode';
import { fuzzy, parseQuery } from './fuzzy';
import { type PaletteItem, usePaletteItems } from './items';
import { PreviewPane, TONE_TEXT } from './preview-pane';

/** Rows per group, so 60 000 users do not bury the commands. */
const PER_GROUP = 6;
const ORDER = ['Nodes', 'Users', 'Commands', 'Go to'] as const;

/** The resource key of each group's heading. */
const GROUP_KEY = {
  Nodes: 'nodes',
  Users: 'users',
  Commands: 'commands',
  'Go to': 'goTo',
} as const;

type Row = { item: PaletteItem; idx: number[] };

function Highlight({ text, idx }: { text: string; idx: number[] }) {
  if (!idx.length) return <>{text}</>;
  const hit = new Set(idx);
  return (
    <>
      {Array.from(text).map((c, i) => (
        <span key={i} className={hit.has(i) ? 'text-primary' : undefined}>
          {c}
        </span>
      ))}
    </>
  );
}

function search(
  items: PaletteItem[],
  raw: string,
): { group: (typeof ORDER)[number]; rows: Row[] }[] {
  const { scope, text } = parseQuery(raw);
  const scored = items
    .filter((it) => !scope || it.group === scope)
    .map((item) => ({ item, m: fuzzy(item.title, text) }))
    .filter((r): r is { item: PaletteItem; m: NonNullable<typeof r.m> } => r.m !== null);
  if (text) scored.sort((a, b) => a.m.score - b.m.score);
  return ORDER.map((group) => ({
    group,
    rows: scored
      .filter((r) => r.item.group === group)
      .slice(0, PER_GROUP)
      .map((r) => ({ item: r.item, idx: r.m.idx })),
  })).filter((g) => g.rows.length > 0);
}

/** ⌘K: find a user, node or page, or run a command, from anywhere. */
export function CommandPalette() {
  const openState = useUi((s) => s.overlay === 'palette');
  const open = useUi((s) => s.open);
  const close = useUi((s) => s.close);
  const mode = useMode();
  const { t } = useTranslation('nav', { keyPrefix: 'palette' });
  const items = usePaletteItems();
  const uid = useId();
  const [query, setQuery] = useState('');
  const [active, setActive] = useState(0);
  const list = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        if (useUi.getState().overlay === 'palette') close();
        else open('palette');
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, close]);

  const groups = useMemo(() => search(items, query), [items, query]);
  const flat = useMemo(() => groups.flatMap((g) => g.rows), [groups]);
  const current = flat[Math.min(active, flat.length - 1)];

  useEffect(() => {
    list.current?.querySelector(`[data-i="${active}"]`)?.scrollIntoView({ block: 'nearest' });
  }, [active]);

  const reset = (next: boolean) => {
    if (!next) {
      close();
      setQuery('');
      setActive(0);
    }
  };
  const run = (row?: Row) => {
    if (!row) return;
    reset(false);
    row.item.run();
  };
  const onKeyDown = (e: React.KeyboardEvent) => {
    const n = Math.max(1, flat.length);
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      setActive((a) => (a + 1) % n);
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setActive((a) => (a - 1 + n) % n);
    } else if (e.key === 'Enter') {
      e.preventDefault();
      run(current);
    }
  };

  return (
    <Dialog open={openState} onOpenChange={reset}>
      <DialogContent
        showCloseButton={false}
        className="top-[12vh] max-w-[calc(100%-2rem)] translate-y-0 gap-0 overflow-hidden p-0 sm:max-w-3xl"
        onKeyDown={onKeyDown}
      >
        <DialogTitle className="sr-only">{t('title')}</DialogTitle>
        <DialogDescription className="sr-only">{t('description')}</DialogDescription>
        <div className="flex h-13 items-center gap-3 border-b px-4">
          <Search className="size-4 text-muted-foreground" aria-hidden />
          <input
            role="combobox"
            aria-expanded="true"
            aria-controls={`${uid}-list`}
            aria-activedescendant={current ? `${uid}-${current.item.id}` : undefined}
            aria-label={t('inputLabel')}
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setActive(0);
            }}
            placeholder={mode === 'fleet' ? t('placeholderFleet') : t('placeholderSingle')}
            autoComplete="off"
            spellCheck={false}
            className="h-full min-w-0 flex-1 bg-transparent text-[15px] outline-none placeholder:text-muted-foreground"
          />
          <span className="text-xs text-muted-foreground tabular-nums" aria-live="polite">
            {t('results', { count: flat.length })}
          </span>
          <Kbd>esc</Kbd>
        </div>
        <div className="grid min-h-0 sm:grid-cols-[1fr_280px]">
          <div
            ref={list}
            id={`${uid}-list`}
            role="listbox"
            aria-label={t('resultsLabel')}
            className="max-h-[420px] overflow-y-auto p-1.5"
          >
            {flat.length === 0 && (
              <p className="px-4 py-10 text-center text-sm text-muted-foreground">
                {t('nothing', { query })}
              </p>
            )}
            {groups.map((g) => (
              <div key={g.group} role="group" aria-label={t(`group.${GROUP_KEY[g.group]}`)}>
                <p className="px-3 pt-2.5 pb-1 text-[11.5px] font-medium text-muted-foreground">
                  {t(`group.${GROUP_KEY[g.group]}`)}
                </p>
                {g.rows.map((row) => {
                  const i = flat.indexOf(row);
                  const on = i === active;
                  return (
                    <div
                      key={row.item.id}
                      id={`${uid}-${row.item.id}`}
                      data-i={i}
                      role="option"
                      aria-selected={on}
                      onMouseMove={() => setActive(i)}
                      onClick={() => run(row)}
                      className="relative flex h-9 cursor-pointer items-center gap-3 rounded-md px-3 text-sm"
                    >
                      {on && (
                        <motion.span
                          layoutId={`${uid}-pill`}
                          transition={{ type: 'spring', stiffness: 500, damping: 40 }}
                          className="absolute inset-0 rounded-md bg-accent shadow-[inset_2px_0_0_var(--primary)]"
                        />
                      )}
                      <span
                        className={cn(
                          'relative min-w-0 flex-1 truncate',
                          row.item.mono && 'font-mono',
                        )}
                      >
                        <Highlight text={row.item.title} idx={row.idx} />
                      </span>
                      {row.item.meta && (
                        <span
                          className={cn('relative text-xs', TONE_TEXT[row.item.tone ?? 'muted'])}
                        >
                          {row.item.meta}
                        </span>
                      )}
                      {row.item.shortcut && <Kbd className="relative">{row.item.shortcut}</Kbd>}
                    </div>
                  );
                })}
              </div>
            ))}
          </div>
          <div className="hidden border-l bg-muted p-4 sm:block">
            <PreviewPane item={current?.item} />
          </div>
        </div>
        <div className="flex h-10 items-center gap-4 border-t px-4 text-xs text-muted-foreground">
          <span className="flex items-center gap-1.5">
            <Kbd>
              <ArrowUp className="size-3" />
            </Kbd>
            <Kbd>
              <ArrowDown className="size-3" />
            </Kbd>
            {t('move')}
          </span>
          <span className="flex items-center gap-1.5">
            <Kbd>
              <CornerDownLeft className="size-3" />
            </Kbd>
            {t('open')}
          </span>
          <span className="ml-auto flex items-center gap-1.5">
            <Kbd>&gt;</Kbd> {t('scope.commands')} <Kbd>@</Kbd> {t('scope.users')}
            {mode === 'fleet' && (
              <>
                <Kbd>#</Kbd> {t('scope.nodes')}
              </>
            )}
          </span>
        </div>
      </DialogContent>
    </Dialog>
  );
}
