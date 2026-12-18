import { motion, useReducedMotion } from 'motion/react';
import { useTranslation } from 'react-i18next';

import { cn } from '@/shared/lib/utils';

import type { PaletteItem, Tone } from './items';

export const TONE_TEXT: Record<Tone, string> = {
  ok: 'text-emerald-400',
  warn: 'text-chart-3',
  bad: 'text-destructive',
  muted: 'text-muted-foreground',
};
const TONE_BAR: Record<Tone, string> = {
  ok: 'bg-emerald-400',
  warn: 'bg-chart-3',
  bad: 'bg-destructive',
  muted: 'bg-muted-foreground',
};

/** What the highlighted result is, before opening it. */
export function PreviewPane({ item }: { item?: PaletteItem }) {
  const reduce = useReducedMotion();
  const { t } = useTranslation('nav');
  if (!item) return null;
  const { preview } = item;
  return (
    <motion.div
      key={item.id}
      initial={{ opacity: 0, y: reduce ? 0 : 6 }}
      animate={{ opacity: 1, y: 0 }}
      transition={{ duration: 0.15 }}
      className="flex h-full flex-col gap-4"
    >
      <div className="grid gap-1">
        <span className="font-mono text-[10.5px] tracking-wider text-muted-foreground uppercase">
          {preview.kind}
        </span>
        <span className={cn('text-base font-semibold', item.mono && 'font-mono')}>
          {item.title}
        </span>
        <span className={cn('text-xs', TONE_TEXT[preview.subTone])}>{preview.sub}</span>
      </div>
      {preview.bar && (
        <div className="grid gap-1.5 text-xs">
          <div className="flex justify-between">
            <span className="text-muted-foreground">{preview.bar.label}</span>
            <span className="tabular-nums">{preview.bar.value}</span>
          </div>
          <div className="h-1 rounded-[1px] bg-border">
            <div
              className={cn('h-1 rounded-[1px]', TONE_BAR[preview.bar.tone])}
              style={{ width: `${preview.bar.pct}%` }}
            />
          </div>
        </div>
      )}
      {preview.facts.length > 0 && (
        <dl className="grid gap-2 text-xs">
          {preview.facts.map(([k, v]) => (
            <div key={k} className="flex justify-between gap-3">
              <dt className="text-muted-foreground">{k}</dt>
              <dd className="truncate tabular-nums">{v}</dd>
            </div>
          ))}
        </dl>
      )}
      <p className="mt-auto text-xs text-muted-foreground">{t('palette.pressEnter')}</p>
    </motion.div>
  );
}
