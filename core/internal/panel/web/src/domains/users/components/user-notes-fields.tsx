import { useTranslation } from 'react-i18next';
import type { User } from '@/shared/api/types';
import { Field, FieldDescription, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';
import { Textarea } from '@/shared/ui/textarea';

const MAX_NOTE = 2000;

/** Comma-separated tags as a list: trimmed, empty ones dropped. The server checks the limits. */
export function parseTags(text: string): string[] {
  return text
    .split(',')
    .map((t) => t.trim())
    .filter(Boolean);
}

/** The operator's own tags and note on a user; nodes and the user never see them. */
export function UserNotesFields({ user }: { user?: User }) {
  const { t } = useTranslation('users');
  return (
    <>
      <Field>
        <FieldLabel htmlFor="user-tags">{t('notes.tags')}</FieldLabel>
        <Input
          id="user-tags"
          name="tags"
          placeholder={t('notes.tagsPlaceholder')}
          defaultValue={user?.tags.join(', ') ?? ''}
        />
        <FieldDescription>{t('notes.tagsHint')}</FieldDescription>
      </Field>
      <Field>
        <FieldLabel htmlFor="user-note">{t('notes.note')}</FieldLabel>
        <Textarea
          id="user-note"
          name="note"
          rows={3}
          maxLength={MAX_NOTE}
          defaultValue={user?.note ?? ''}
        />
      </Field>
    </>
  );
}
