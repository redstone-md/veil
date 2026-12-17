import { Languages } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { type Language, LANGUAGES, setLanguage } from '@/shared/i18n';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';

/** Each language by its own name, so it is found whatever the console speaks now. */
export const LANGUAGE_NAMES: Record<Language, string> = { en: 'English', ru: 'Русский' };

function isLanguage(value: string): value is Language {
  return (LANGUAGES as readonly string[]).includes(value);
}

function useLanguage(): [Language, (value: string) => void] {
  const { i18n } = useTranslation();
  const current = i18n.resolvedLanguage === 'ru' ? 'ru' : 'en';
  return [current, (value) => isLanguage(value) && void setLanguage(value)];
}

/** The sidebar footer's language button. */
export function LanguageMenu() {
  const { t } = useTranslation('nav');
  const [current, choose] = useLanguage();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" aria-label={t('language')}>
          <Languages className="size-4" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent side="top" align="end">
        <DropdownMenuLabel>{t('language')}</DropdownMenuLabel>
        <DropdownMenuRadioGroup value={current} onValueChange={choose}>
          {LANGUAGES.map((lng) => (
            <DropdownMenuRadioItem key={lng} value={lng} lang={lng}>
              {LANGUAGE_NAMES[lng]}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** The Account page's language field. */
export function LanguageSelect({ id }: { id?: string }) {
  const [current, choose] = useLanguage();
  return (
    <Select value={current} onValueChange={choose}>
      <SelectTrigger id={id} className="w-48">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {LANGUAGES.map((lng) => (
          <SelectItem key={lng} value={lng} lang={lng}>
            {LANGUAGE_NAMES[lng]}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
