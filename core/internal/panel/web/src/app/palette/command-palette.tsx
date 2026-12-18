import { Command as CommandPrimitive } from 'cmdk';
import { ArrowDown, ArrowUp, CornerDownLeft, Search } from 'lucide-react';
import { motion } from 'motion/react';
import { useEffect, useId, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { cn } from '@/shared/lib/utils';
import { useUi } from '@/shared/state/ui';
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandItem,
  CommandList,
  CommandShortcut,
} from '@/shared/ui/command';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/shared/ui/dialog';
import { Kbd } from '@/shared/ui/kbd';

import { useMode } from '../mode';
import { fuzzy, parseQuery } from './fuzzy';
import { GROUPS, type PaletteItem, usePaletteItems } from './items';
import { PreviewPane, TONE_TEXT } from './preview-pane';

/** Rows per group, so 60 000 users do not bury the commands. */
const PER_GROUP = 6;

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

/** The items matching a typed query, best first within each group. */
function search(items: PaletteItem[], raw: string) {
  const { scope, text } = parseQuery(raw);
  const scored = items.flatMap((item) => {
    const m = scope && item.group !== scope ? null : fuzzy(item.title, text);
    return m ? [{ item, m }] : [];
  });
  if (text) scored.sort((a, b) => a.m.score - b.m.score);
  return GROUPS.map((group) => ({
    group,
    rows: scored
      .filter((r) => r.item.group === group)
      .slice(0, PER_GROUP)
      .map((r): Row => ({ item: r.item, idx: r.m.idx })),
  })).filter((g) => g.rows.length > 0);
}

/** ⌘K: find a user, node or page, or run a command, from anywhere. */
export function CommandPalette() {
  const openState = useUi((s) => s.overlay === 'palette');
  const open = useUi((s) => s.open);
  const close = useUi((s) => s.close);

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

  return (
    <Dialog open={openState} onOpenChange={(next) => !next && close()}>
      <DialogContent
        showCloseButton={false}
        className="top-[12vh] max-w-[calc(100%-2rem)] translate-y-0 gap-0 overflow-hidden p-0 sm:max-w-3xl"
      >
        <PaletteBody close={close} />
      </DialogContent>
    </Dialog>
  );
}

/**
 * The search and its results. It mounts with the open palette and starts
 * empty each time, so the user list is fetched and searched only then. cmdk
 * keeps the highlighted row and handles the keys; the ranking is our own.
 */
function PaletteBody({ close }: { close: () => void }) {
  const mode = useMode();
  const { t } = useTranslation('nav', { keyPrefix: 'palette' });
  const items = usePaletteItems();
  const uid = useId();
  const [query, setQuery] = useState('');
  const [selected, setSelected] = useState('');

  const groups = useMemo(() => search(items, query), [items, query]);
  const flat = groups.flatMap((g) => g.rows);
  const current = flat.find((r) => r.item.id === selected) ?? flat[0];

  const run = (row: Row) => {
    close();
    row.item.run();
  };

  return (
    <Command
      shouldFilter={false}
      vimBindings={false}
      loop
      value={selected}
      onValueChange={setSelected}
      className="rounded-none! bg-transparent p-0"
    >
      <DialogTitle className="sr-only">{t('title')}</DialogTitle>
      <DialogDescription className="sr-only">{t('description')}</DialogDescription>
      <div className="flex h-13 items-center gap-3 border-b px-4">
        <Search className="size-4 text-muted-foreground" aria-hidden />
        <CommandPrimitive.Input
          aria-label={t('inputLabel')}
          value={query}
          onValueChange={setQuery}
          placeholder={mode === 'fleet' ? t('placeholderFleet') : t('placeholderSingle')}
          spellCheck={false}
          className="h-full min-w-0 flex-1 bg-transparent text-[15px] outline-none placeholder:text-muted-foreground"
        />
        <span className="text-xs text-muted-foreground tabular-nums" aria-live="polite">
          {t('results', { count: flat.length })}
        </span>
        <Kbd>esc</Kbd>
      </div>
      <div className="grid min-h-0 sm:grid-cols-[1fr_280px]">
        <CommandList aria-label={t('resultsLabel')} className="max-h-[420px] p-1.5">
          <CommandEmpty className="px-4 py-10 text-muted-foreground">
            {t('nothing', { query })}
          </CommandEmpty>
          {groups.map((g) => (
            <CommandGroup
              key={g.group}
              heading={t(`group.${g.group}`)}
              className="p-0 **:[[cmdk-group-heading]]:px-3 **:[[cmdk-group-heading]]:pt-2.5 **:[[cmdk-group-heading]]:pb-1"
            >
              {g.rows.map((row) => (
                <CommandItem
                  key={row.item.id}
                  value={row.item.id}
                  onSelect={() => run(row)}
                  className="h-9 cursor-pointer gap-3 px-3 data-selected:bg-transparent"
                >
                  {row === current && (
                    <motion.span
                      layoutId={`${uid}-pill`}
                      transition={{ type: 'spring', stiffness: 500, damping: 40 }}
                      className="absolute inset-0 rounded-md bg-accent shadow-[inset_2px_0_0_var(--primary)]"
                    />
                  )}
                  <span
                    className={cn('relative min-w-0 flex-1 truncate', row.item.mono && 'font-mono')}
                  >
                    <Highlight text={row.item.title} idx={row.idx} />
                  </span>
                  {(row.item.meta || row.item.shortcut) && (
                    <CommandShortcut className="relative tracking-normal">
                      {row.item.meta && (
                        <span className={TONE_TEXT[row.item.tone ?? 'muted']}>{row.item.meta}</span>
                      )}
                      {row.item.shortcut && <Kbd>{row.item.shortcut}</Kbd>}
                    </CommandShortcut>
                  )}
                </CommandItem>
              ))}
            </CommandGroup>
          ))}
        </CommandList>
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
    </Command>
  );
}
