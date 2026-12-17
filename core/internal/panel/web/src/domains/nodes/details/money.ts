import { intlLocale } from '@/shared/i18n';

/** An amount in an ISO 4217 currency, as the browser writes it in the console's language ("€4.50"). */
export function formatMoney(amount: number, currency: string): string {
  try {
    return new Intl.NumberFormat(intlLocale(), { style: 'currency', currency }).format(amount);
  } catch {
    // A code the browser does not know still reads plainly.
    return `${amount.toFixed(2)} ${currency}`;
  }
}
