import { useTranslation } from 'react-i18next';
import { Plus, X } from 'lucide-react';

import { oneOf } from '@/shared/lib/one-of';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';

import type { ProfileTransport, ProfileTransportType } from '../../control/types';

const TYPES: readonly ProfileTransportType[] = ['reality', 'quic', 'wss'];

const TYPE_LABEL: Record<ProfileTransportType, string> = {
  reality: 'Reality',
  quic: 'QUIC',
  wss: 'WSS',
};

type Props = { value: ProfileTransport[]; onChange: (next: ProfileTransport[]) => void };

/** A profile's listeners, one row each, with the fields their type takes. */
export function TransportRows({ value, onChange }: Props) {
  const { t: tr } = useTranslation('nodes', { keyPrefix: 'transport' });
  const set = (i: number, patch: Partial<ProfileTransport>) =>
    onChange(value.map((t, j) => (j === i ? { ...t, ...patch } : t)));
  const retype = (i: number, type: ProfileTransportType) =>
    onChange(value.map((t, j) => (j === i ? { type, listen: t.listen } : t)));

  return (
    <div className="grid gap-2">
      {value.map((t, i) => (
        <div
          key={i}
          className="grid grid-cols-[7rem_7rem_1fr_auto] items-center gap-2"
          aria-label={tr('row', { n: i + 1 })}
          role="group"
        >
          <Select value={t.type} onValueChange={(v) => retype(i, oneOf(TYPES, v) ?? t.type)}>
            <SelectTrigger aria-label={tr('type')} className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {TYPES.map((k) => (
                <SelectItem key={k} value={k}>
                  {TYPE_LABEL[k]}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Input
            aria-label={tr('listen')}
            placeholder=":443"
            className="font-mono"
            value={t.listen}
            onChange={(e) => set(i, { listen: e.target.value })}
          />
          {t.type === 'reality' && (
            <div className="grid grid-cols-2 gap-2">
              <Input
                aria-label={tr('sni')}
                placeholder="www.microsoft.com"
                className="font-mono"
                value={t.target_sni ?? ''}
                onChange={(e) => set(i, { target_sni: e.target.value })}
              />
              <Input
                aria-label={tr('address')}
                placeholder={tr('addressPlaceholder')}
                className="font-mono"
                value={t.target_addr ?? ''}
                onChange={(e) => set(i, { target_addr: e.target.value || undefined })}
              />
            </div>
          )}
          {t.type === 'wss' && (
            <Input
              aria-label={tr('path')}
              placeholder="/"
              className="font-mono"
              value={t.path ?? ''}
              onChange={(e) => set(i, { path: e.target.value || undefined })}
            />
          )}
          {t.type === 'quic' && <span />}
          <Button
            type="button"
            variant="ghost"
            size="icon"
            aria-label={tr('remove', { n: i + 1 })}
            onClick={() => onChange(value.filter((_, j) => j !== i))}
          >
            <X />
          </Button>
        </div>
      ))}
      <Button
        type="button"
        variant="outline"
        size="sm"
        className="justify-self-start"
        onClick={() => onChange([...value, { type: 'reality', listen: ':443', target_sni: '' }])}
      >
        <Plus />
        {tr('add')}
      </Button>
    </div>
  );
}
