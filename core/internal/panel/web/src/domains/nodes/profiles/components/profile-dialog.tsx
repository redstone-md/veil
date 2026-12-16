import { useState } from 'react';
import { toast } from 'sonner';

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

import { useCreateProfile, useUpdateProfile } from '../../control/api';
import type { NodeProfile, ProfileSettings, ProfileTransport } from '../../control/types';
import { TransportRows } from './transport-rows';

/** List entries as typed: one per line or separated by commas. */
function parseList(raw: string): string[] {
  return raw
    .split(/[\s,]+/)
    .map((e) => e.trim())
    .filter(Boolean);
}

/** A deny list's editor state: off keeps the node's YAML list. */
type DenyField = { set: boolean; text: string };
const denyField = (list?: string[]): DenyField => ({
  set: list !== undefined,
  text: (list ?? []).join('\n'),
});

type Props = { profile?: NodeProfile; open: boolean; onOpenChange: (open: boolean) => void };

/** Adds or edits a node profile; the panel checks it as the node would. */
export function ProfileDialog({ profile, open, onOpenChange }: Props) {
  const create = useCreateProfile();
  const update = useUpdateProfile();
  const write = profile ? update : create;
  const [name, setName] = useState(profile?.name ?? '');
  const [transports, setTransports] = useState<ProfileTransport[]>(
    profile?.settings.transports ?? [],
  );
  const [domains, setDomains] = useState(denyField(profile?.settings.deny_domains));
  const [cidrs, setCidrs] = useState(denyField(profile?.settings.deny_cidrs));

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    const settings: ProfileSettings = {};
    if (transports.length > 0) settings.transports = transports;
    if (domains.set) settings.deny_domains = parseList(domains.text);
    if (cidrs.set) settings.deny_cidrs = parseList(cidrs.text);
    const body = { name: name.trim(), settings };
    const done = () => {
      toast.success(profile ? `${body.name} saved` : `${body.name} added`);
      onOpenChange(false);
    };
    if (profile) update.mutate({ id: profile.id, ...body }, { onSuccess: done });
    else create.mutate(body, { onSuccess: done });
  };

  const deny = (
    id: string,
    label: string,
    hint: string,
    v: DenyField,
    set: (v: DenyField) => void,
  ) => (
    <Field>
      <Field orientation="horizontal">
        <Switch id={`${id}-set`} checked={v.set} onCheckedChange={(on) => set({ ...v, set: on })} />
        <FieldContent>
          <FieldLabel htmlFor={`${id}-set`}>{label}</FieldLabel>
          <FieldDescription>
            {v.set ? hint : "Off: each node keeps its YAML's list."}
          </FieldDescription>
        </FieldContent>
      </Field>
      {v.set && (
        <Textarea
          id={id}
          aria-label={label}
          rows={3}
          className="font-mono"
          value={v.text}
          onChange={(e) => set({ ...v, text: e.target.value })}
        />
      )}
    </Field>
  );

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{profile ? `Edit ${profile.name}` : 'New profile'}</DialogTitle>
          <DialogDescription>
            Nodes with this profile rebuild their listeners when it changes; their sessions end and
            clients reconnect. A node that cannot bind them keeps its YAML and reports the error.
          </DialogDescription>
        </DialogHeader>
        <form id="profile-form" onSubmit={submit}>
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="profile-name">Name</FieldLabel>
              <Input
                id="profile-name"
                required
                maxLength={64}
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
            </Field>
            <Field>
              <FieldLabel>Transports</FieldLabel>
              <FieldDescription>
                {transports.length === 0
                  ? "None: each node keeps its YAML's transports."
                  : "These replace the YAML's transports; bridge tunnel listeners and WSS certificates stay."}
              </FieldDescription>
              <TransportRows value={transports} onChange={setTransports} />
            </Field>
            {deny(
              'profile-deny-domains',
              'Deny domains',
              'Domain suffixes or presets such as preset:ru, one per line. Empty clears the list.',
              domains,
              setDomains,
            )}
            {deny(
              'profile-deny-cidrs',
              'Deny networks',
              'Networks, addresses or presets, one per line. Empty clears the list.',
              cidrs,
              setCidrs,
            )}
          </FieldGroup>
        </form>
        {write.error && <FieldError role="alert">{write.error.message}</FieldError>}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button type="submit" form="profile-form" disabled={write.isPending || !name.trim()}>
            {profile ? 'Save' : 'Add profile'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
