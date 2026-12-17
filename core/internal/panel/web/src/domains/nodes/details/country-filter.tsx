import { useTranslation } from 'react-i18next';
import type { Node } from '@/shared/api/types';
import { intlLocale } from '@/shared/i18n';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';

import { countryName, flag } from './countries';

/** The filter value that keeps every country. */
export const ANY_COUNTRY = 'any';

/** The countries of the joined nodes, by name; a node without one is left out. */
export function countriesOf(nodes: Node[]): string[] {
  const codes = new Set(
    nodes.flatMap((n) => (n.state !== 'waiting' && n.country ? [n.country] : [])),
  );
  return [...codes].sort((a, b) => countryName(a).localeCompare(countryName(b), intlLocale()));
}

/** Whether a node passes the country filter. */
export function inCountry(node: Node, country: string): boolean {
  return country === ANY_COUNTRY || (node.state !== 'waiting' && node.country === country);
}

/** Narrows the node list to one country; absent while no node has a country. */
export function CountryFilter({
  nodes,
  value,
  onValueChange,
}: {
  nodes: Node[];
  value: string;
  onValueChange: (country: string) => void;
}) {
  const { t } = useTranslation('nodes');
  const countries = countriesOf(nodes);
  if (countries.length === 0) return null;
  return (
    <Select value={value} onValueChange={onValueChange}>
      <SelectTrigger aria-label={t('country.filter')} size="sm" className="w-full">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={ANY_COUNTRY}>{t('country.any')}</SelectItem>
        {countries.map((c) => (
          <SelectItem key={c} value={c}>
            {flag(c)} {countryName(c)}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
