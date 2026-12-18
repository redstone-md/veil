import type { ResetStrategy } from '@/shared/api/types';
import { i18n } from '@/shared/i18n';

/** The traffic resets a user can have, in the order the forms list them. */
export const RESET_STRATEGIES: ResetStrategy[] = ['month', 'week', 'day', 'rolling_30', 'never'];

/** A traffic reset in the words the forms show. */
export function resetStrategyLabel(strategy: ResetStrategy): string {
  return i18n.t(`users:reset.${strategy}`);
}
