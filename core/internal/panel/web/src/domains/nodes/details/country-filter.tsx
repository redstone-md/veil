import { useTranslation } from 'react-i18next';
import type { Node } from '@/shared/api/types';
import { intlLocale } from '@/shared/i18n';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';

import { countryName, flag } from './countries';

/** The filter value that keeps every node. */
export const ANY_PLACE = 'any';

/** The filter value of a whole country, or of one region in it. */
export const placeKey = (country: string, region = '') => `${country}/${region}`;

/**
 * The countries of the joined nodes by name, each with the regions set in
 * it; a node without a country is left out.
 */
export function placesOf(nodes: Node[]): { country: string; regions: string[] }[] {
  const regions = new Map<string, Set<string>>();
  for (const n of nodes) {
    if (n.state === 'waiting' || !n.country) continue;
    const set = regions.get(n.country) ?? new Set<string>();
    if (n.region) set.add(n.region);
    regions.set(n.country, set);
  }
  const locale = intlLocale();
  return [...regions]
    .map(([country, set]) => ({
      country,
      regions: [...set].sort((a, b) => a.localeCompare(b, locale)),
    }))
    .sort((a, b) => countryName(a.country).localeCompare(countryName(b.country), locale));
}

/** Whether a node passes the place filter. */
export function inPlace(node: Node, place: string): boolean {
  if (place === ANY_PLACE) return true;
  return (
    node.state !== 'waiting' &&
    (place === placeKey(node.country) || place === placeKey(node.country, node.region))
  );
}

/** Narrows the node list to a country or a region in it; absent while no node has a country. */
export function CountryFilter({
  nodes,
  value,
  onValueChange,
}: {
  nodes: Node[];
  value: string;
  onValueChange: (place: string) => void;
}) {
  const { t } = useTranslation('nodes');
  const places = placesOf(nodes);
  if (places.length === 0) return null;
  return (
    <Select value={value} onValueChange={onValueChange}>
      <SelectTrigger aria-label={t('country.filter')} size="sm" className="w-full">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={ANY_PLACE}>{t('country.any')}</SelectItem>
        {places.flatMap(({ country, regions }) => [
          <SelectItem key={placeKey(country)} value={placeKey(country)}>
            {flag(country)} {countryName(country)}
          </SelectItem>,
          ...regions.map((r) => (
            <SelectItem key={placeKey(country, r)} value={placeKey(country, r)} className="pl-7">
              {r}
            </SelectItem>
          )),
        ])}
      </SelectContent>
    </Select>
  );
}
