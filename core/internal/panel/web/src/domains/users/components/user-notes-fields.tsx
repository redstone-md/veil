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
  return (
    <>
      <Field>
        <FieldLabel htmlFor="user-tags">Tags</FieldLabel>
        <Input
          id="user-tags"
          name="tags"
          placeholder="vip, family"
          defaultValue={user?.tags.join(', ') ?? ''}
        />
        <FieldDescription>Separate with commas. Up to 10 tags of 32 characters.</FieldDescription>
      </Field>
      <Field>
        <FieldLabel htmlFor="user-note">Note</FieldLabel>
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
