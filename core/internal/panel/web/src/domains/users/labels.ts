import type { ResetStrategy } from '@/shared/api/types';
import { i18n } from '@/shared/i18n';
import { formatNumber } from '@/shared/lib/format';

/** The traffic resets a user can have, in the order the forms list them. */
export const RESET_STRATEGIES: ResetStrategy[] = ['month', 'week', 'day', 'rolling_30', 'never'];

/** A traffic reset in the words the forms show. */
export function resetStrategyLabel(strategy: ResetStrategy): string {
  return i18n.t(`users:reset.${strategy}`);
}

/** The panel default as a user on it gets it: "Panel default (3)", or unlimited for 0. */
export function panelDefaultLabel(effectiveLimit: number): string {
  return effectiveLimit === 0
    ? i18n.t('users:form.panelDefaultUnlimited')
    : i18n.t('users:form.panelDefaultOf', { limit: formatNumber(effectiveLimit) });
}
