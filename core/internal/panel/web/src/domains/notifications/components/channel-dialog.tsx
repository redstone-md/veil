import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { toast } from 'sonner';

import { useMe } from '@/domains/access/api';
import { SecretOnce } from '@/domains/access/components/secret-once';
import { LANGUAGE_NAMES } from '@/shared/components/language-menu';
import { type Language, LANGUAGES, language as currentLanguage } from '@/shared/i18n';
import { text } from '@/shared/lib/form';
import { oneOf } from '@/shared/lib/one-of';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import {
  Field,
  FieldContent,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import { Textarea } from '@/shared/ui/textarea';

import { useCreateChannel, usePatchChannel } from '../api';
import type { Channel, ChannelBody, ChannelKind } from '../types';
import { type EventChoice, EventPicker, fromEvents, toEvents } from './event-picker';

type Props = {
  kind: ChannelKind;
  /** The channel to edit; none to add one. */
  channel?: Channel;
  open: boolean;
  onOpenChange: (open: boolean) => void;
};

/** Chat IDs as typed: one per line or separated by commas. */
function parseChats(raw: string): string[] {
  return raw
    .split(/[\s,]+/)
    .map((c) => c.trim())
    .filter(Boolean);
}

/** Adds or edits a webhook or Telegram channel; a new webhook's secret shows here once. */
export function ChannelDialog({ kind, channel, open, onOpenChange }: Props) {
  const create = useCreateChannel({ inline: true });
  const patch = usePatchChannel({ inline: true });
  const owner = useMe().data?.role === 'owner';
  const [events, setEvents] = useState<EventChoice>(fromEvents(channel?.events ?? []));
  const [enabled, setEnabled] = useState(channel?.enabled ?? true);
  const [allowPrivate, setAllowPrivate] = useState(channel?.allow_private ?? false);
  const [secret, setSecret] = useState<string | null>(null);
  const [language, setLanguageChoice] = useState<Language>(channel?.language ?? currentLanguage());
  const { t } = useTranslation(['notifications', 'common']);
  const write = channel ? patch : create;
  const webhook = kind === 'webhook';
  const close = () => {
    onOpenChange(false);
    setSecret(null);
    write.reset();
  };

  const submit = (data: FormData) => {
    const body: ChannelBody = {
      name: text(data, 'name').trim(),
      events: toEvents(events),
      enabled,
    };
    if (webhook) {
      body.url = text(data, 'url').trim();
      if (owner) body.allow_private = allowPrivate;
    } else {
      body.chat_ids = parseChats(text(data, 'chat_ids'));
      body.language = language;
      const token = text(data, 'bot_token').trim();
      if (token || !channel) body.bot_token = token;
    }
    if (channel) {
      patch.mutate(
        { id: channel.id, ...body },
        {
          onSuccess: () => {
            toast.success(t('dialog.saved', { name: body.name }));
            close();
          },
        },
      );
      return;
    }
    create.mutate(
      { kind, ...body },
      {
        onSuccess: (res) => {
          if (res.secret) setSecret(res.secret);
          else {
            toast.success(t('dialog.added', { name: res.name }));
            close();
          }
        },
      },
    );
  };

  return (
    <Dialog open={open} onOpenChange={(o) => (o ? onOpenChange(true) : close())}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>
            {channel ? t('dialog.editTitle', { name: channel.name }) : t(`dialog.add.${kind}`)}
          </DialogTitle>
          <DialogDescription>{t(`dialog.about.${kind}`)}</DialogDescription>
        </DialogHeader>
        {secret ? (
          <div className="grid gap-2">
            <SecretOnce title={t('actions.secret')} secret={secret} />
            <p className="text-sm text-muted-foreground">{t('dialog.secretHint')}</p>
          </div>
        ) : (
          <form
            id="channel-form"
            onSubmit={(e) => {
              e.preventDefault();
              submit(new FormData(e.currentTarget));
            }}
          >
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="channel-name">{t('dialog.name')}</FieldLabel>
                <Input
                  id="channel-name"
                  name="name"
                  required
                  maxLength={64}
                  autoComplete="off"
                  defaultValue={channel?.name}
                />
              </Field>
              {webhook ? (
                <>
                  <Field>
                    <FieldLabel htmlFor="channel-url">URL</FieldLabel>
                    <Input
                      id="channel-url"
                      name="url"
                      type="url"
                      required
                      placeholder="https://"
                      defaultValue={channel?.url}
                      readOnly={!owner && channel?.allow_private}
                    />
                  </Field>
                  <Field orientation="horizontal">
                    <Switch
                      id="channel-private"
                      checked={allowPrivate}
                      onCheckedChange={setAllowPrivate}
                      disabled={!owner}
                    />
                    <FieldContent>
                      <FieldLabel htmlFor="channel-private">{t('dialog.private')}</FieldLabel>
                      <FieldDescription>{t('dialog.privateHint')}</FieldDescription>
                    </FieldContent>
                  </Field>
                </>
              ) : (
                <>
                  <Field>
                    <FieldLabel htmlFor="channel-token">{t('dialog.token')}</FieldLabel>
                    <Input
                      id="channel-token"
                      name="bot_token"
                      type="password"
                      autoComplete="off"
                      required={!channel}
                      placeholder={channel ? t('dialog.unchanged') : '123456:ABC…'}
                    />
                    <FieldDescription>{t('dialog.tokenHint')}</FieldDescription>
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="channel-chats">{t('dialog.chats')}</FieldLabel>
                    <Textarea
                      id="channel-chats"
                      name="chat_ids"
                      required
                      rows={2}
                      defaultValue={channel?.chat_ids?.join('\n')}
                    />
                    <FieldDescription>{t('dialog.chatsHint')}</FieldDescription>
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="channel-language">{t('dialog.language')}</FieldLabel>
                    <Select
                      value={language}
                      onValueChange={(v) => setLanguageChoice((l) => oneOf(LANGUAGES, v) ?? l)}
                    >
                      <SelectTrigger id="channel-language" className="w-48">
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
                    <FieldDescription>{t('dialog.languageHint')}</FieldDescription>
                  </Field>
                </>
              )}
              <EventPicker value={events} onChange={setEvents} />
              <Field orientation="horizontal">
                <Switch id="channel-enabled" checked={enabled} onCheckedChange={setEnabled} />
                <FieldLabel htmlFor="channel-enabled">{t('dialog.enabled')}</FieldLabel>
              </Field>
            </FieldGroup>
          </form>
        )}
        {write.error && <FieldError role="alert">{write.error.message}</FieldError>}
        <DialogFooter>
          {secret ? (
            <Button onClick={close}>{t('common:done')}</Button>
          ) : (
            <>
              <Button variant="outline" onClick={close}>
                {t('common:cancel')}
              </Button>
              <Button
                type="submit"
                form="channel-form"
                disabled={write.isPending || (events.kind === 'some' && events.types.length === 0)}
              >
                {channel ? t('common:save') : t(`dialog.add.${kind}`)}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
