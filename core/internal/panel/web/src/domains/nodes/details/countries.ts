// Countries for node locations: ISO 3166-1 alpha-2 codes, named in the
// console's language by the browser's Intl data and shown with their flag emoji.

import { intlLocale } from '@/shared/i18n';

/** Every officially assigned ISO 3166-1 alpha-2 code, plus XK (Kosovo). */
const CODES = (
  'AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ ' +
  'BR BS BT BV BW BY BZ CA CC CD CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM ' +
  'DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS ' +
  'GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP KE KG KH KI KM KN ' +
  'KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ ' +
  'MR MS MT MU MV MW MX MY MZ NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM ' +
  'PN PR PS PT PW PY QA RE RO RS RU RW SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV ' +
  'SX SY SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA UG UM US UY UZ VA VC VE VG VI ' +
  'VN VU WF WS XK YE YT ZA ZM ZW'
).split(' ');

let names: Intl.DisplayNames | undefined;

/** The name of a country code in the console's language, or the code when the browser has none. */
export function countryName(code: string): string {
  const locale = intlLocale();
  if (names?.resolvedOptions().locale !== locale)
    names = new Intl.DisplayNames([locale], { type: 'region', fallback: 'code' });
  return names.of(code) ?? code;
}

/** The flag emoji of a country code: its two regional indicator symbols. */
export function flag(code: string): string {
  // 0x1f1a5 + 'A' (65) is REGIONAL INDICATOR SYMBOL LETTER A.
  const c = code.toUpperCase();
  return String.fromCodePoint(0x1f1a5 + c.charCodeAt(0), 0x1f1a5 + c.charCodeAt(1));
}

/** Where a node is, as "🇳🇱 Netherlands · Amsterdam"; "" when neither is set. */
export function placeOf({ country, region }: { country: string; region: string }): string {
  return [country && `${flag(country)} ${countryName(country)}`, region]
    .filter(Boolean)
    .join(' · ');
}

/** Every country as code and name, sorted by name in the console's language. */
export function countries(): { code: string; name: string }[] {
  const locale = intlLocale();
  return CODES.map((code) => ({ code, name: countryName(code) })).sort((a, b) =>
    a.name.localeCompare(b.name, locale),
  );
}
