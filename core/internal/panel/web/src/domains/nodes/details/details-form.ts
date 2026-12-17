// The node details dialog's fields, between what the operator types and
// what PUT /api/nodes/{id}/details takes.

import type { JoinedNode, NodeDetailsBody } from '@/shared/api/types';
import { text } from '@/shared/lib/form';
import { gigabytesOf, parseGigabytes } from '@/shared/lib/limits';

/** The Select value for "no country". Radix gives an empty value no item. */
export const NO_COUNTRY = 'none';

/** What the form starts with: the node's current details as text. */
export function initialFields(node: JoinedNode) {
  const b = node.billing;
  const t = node.traffic;
  return {
    region: node.region,
    cap: t.cap_bytes === null ? '' : gigabytesOf(t.cap_bytes),
    alert: t.alert_pct === null ? '' : String(t.alert_pct),
    resetDay: String(t.reset_day),
    multiplier: String(t.multiplier),
    provider: b?.provider ?? '',
    cost: b?.monthly_cost == null ? '' : String(b.monthly_cost),
    currency: b?.currency ?? '',
    billingDay: b?.billing_day == null ? '' : String(b.billing_day),
    notes: b?.notes ?? '',
  };
}

/** A whole number typed in a field, or null when it is empty. */
function wholeOrNull(value: string): number | null {
  const v = value.trim();
  return v === '' ? null : Number(v);
}

/** A decimal typed with a dot or a comma, or null when it is empty. */
function decimalOrNull(value: string): number | null {
  const v = value.trim().replace(',', '.');
  return v === '' ? null : Number(v);
}

/** The request body from the submitted form; the server checks the ranges. */
export function readDetails(form: HTMLFormElement, country: string): NodeDetailsBody {
  const data = new FormData(form);
  const cap = text(data, 'cap').trim();
  return {
    country: country === NO_COUNTRY ? '' : country,
    region: text(data, 'region').trim(),
    traffic_cap_bytes: cap === '' ? null : (parseGigabytes(cap) ?? null),
    traffic_alert_pct: wholeOrNull(text(data, 'alert')),
    traffic_reset_day: wholeOrNull(text(data, 'reset_day')) ?? 1,
    consumption_multiplier: decimalOrNull(text(data, 'multiplier')) ?? 1,
    provider: text(data, 'provider').trim(),
    monthly_cost: decimalOrNull(text(data, 'cost')),
    currency: text(data, 'currency').trim().toUpperCase(),
    billing_day: wholeOrNull(text(data, 'billing_day')),
    notes: text(data, 'notes').trim(),
  };
}
