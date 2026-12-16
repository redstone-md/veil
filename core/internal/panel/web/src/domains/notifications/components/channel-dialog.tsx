import { useState } from 'react';
import { toast } from 'sonner';

import { useMe } from '@/domains/access/api';
import { SecretOnce } from '@/domains/access/components/secret-once';
import { text } from '@/shared/lib/form';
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
  const create = useCreateChannel();
  const patch = usePatchChannel();
  const owner = useMe().data?.role === 'owner';
  const [events, setEvents] = useState<EventChoice>(fromEvents(channel?.events ?? []));
  const [enabled, setEnabled] = useState(channel?.enabled ?? true);
  const [allowPrivate, setAllowPrivate] = useState(channel?.allow_private ?? false);
  const [secret, setSecret] = useState<string | null>(null);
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
      const token = text(data, 'bot_token').trim();
      if (token || !channel) body.bot_token = token;
    }
    if (channel) {
      patch.mutate(
        { id: channel.id, ...body },
        {
          onSuccess: () => {
            toast.success(`${body.name} saved`);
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
            toast.success(`${res.name} added`);
            close();
          }
        },
      },
    );
  };

  const noun = webhook ? 'webhook' : 'Telegram channel';
  return (
    <Dialog open={open} onOpenChange={(o) => (o ? onOpenChange(true) : close())}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{channel ? `Edit ${channel.name}` : `Add ${noun}`}</DialogTitle>
          <DialogDescription>
            {webhook
              ? 'The panel POSTs each event as signed JSON to this address.'
              : 'A bot posts each event as a message to these chats. Add the bot to each chat first.'}
          </DialogDescription>
        </DialogHeader>
        {secret ? (
          <div className="grid gap-2">
            <SecretOnce title="Signing secret" secret={secret} />
            <p className="text-sm text-muted-foreground">
              Check each request's Veil-Signature against it; the notifications guide shows how.
            </p>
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
                <FieldLabel htmlFor="channel-name">Name</FieldLabel>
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
                      <FieldLabel htmlFor="channel-private">Allow private network</FieldLabel>
                      <FieldDescription>
                        Lets this webhook use http:// and reach loopback and private addresses.
                        Owners only.
                      </FieldDescription>
                    </FieldContent>
                  </Field>
                </>
              ) : (
                <>
                  <Field>
                    <FieldLabel htmlFor="channel-token">Bot token</FieldLabel>
                    <Input
                      id="channel-token"
                      name="bot_token"
                      type="password"
                      autoComplete="off"
                      required={!channel}
                      placeholder={channel ? 'Unchanged' : '123456:ABC…'}
                    />
                    <FieldDescription>
                      From @BotFather. Stored encrypted, never shown again.
                    </FieldDescription>
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="channel-chats">Chats</FieldLabel>
                    <Textarea
                      id="channel-chats"
                      name="chat_ids"
                      required
                      rows={2}
                      defaultValue={channel?.chat_ids?.join('\n')}
                    />
                    <FieldDescription>
                      Chat IDs (negative for groups) or @channel names, one per line.
                    </FieldDescription>
                  </Field>
                </>
              )}
              <EventPicker value={events} onChange={setEvents} />
              <Field orientation="horizontal">
                <Switch id="channel-enabled" checked={enabled} onCheckedChange={setEnabled} />
                <FieldLabel htmlFor="channel-enabled">Enabled</FieldLabel>
              </Field>
            </FieldGroup>
          </form>
        )}
        {write.error && <FieldError role="alert">{write.error.message}</FieldError>}
        <DialogFooter>
          {secret ? (
            <Button onClick={close}>Done</Button>
          ) : (
            <>
              <Button variant="outline" onClick={close}>
                Cancel
              </Button>
              <Button
                type="submit"
                form="channel-form"
                disabled={write.isPending || (events.kind === 'some' && events.types.length === 0)}
              >
                {channel ? 'Save' : `Add ${noun}`}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
