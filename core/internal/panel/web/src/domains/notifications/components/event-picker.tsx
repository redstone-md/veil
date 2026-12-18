import { useTranslation } from 'react-i18next';
import { Checkbox } from '@/shared/ui/checkbox';
import { Field, FieldDescription, FieldLabel } from '@/shared/ui/field';
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group';

import { useEventTypes } from '../api';
import { domainLabel, eventLabel } from '../labels';
import type { EventDomain } from '../types';

/** Which events a channel takes: every event, or the ones picked. */
export type EventChoice = { kind: 'all' } | { kind: 'some'; types: string[] };

/** The filter as the API stores it: an empty list means every event. */
export function toEvents(choice: EventChoice): string[] {
  return choice.kind === 'all' ? [] : choice.types;
}

export function fromEvents(events: string[]): EventChoice {
  return events.length === 0 ? { kind: 'all' } : { kind: 'some', types: events };
}

const DOMAINS: EventDomain[] = ['user', 'node', 'admin', 'panel'];

/** Picks a channel's events, grouped by what they are about. */
export function EventPicker({
  value,
  onChange,
}: {
  value: EventChoice;
  onChange: (v: EventChoice) => void;
}) {
  const types = useEventTypes().data ?? [];
  const { t } = useTranslation('notifications');
  return (
    <Field>
      <FieldLabel>{t('events.label')}</FieldLabel>
      <ToggleGroup
        type="single"
        variant="outline"
        size="sm"
        value={value.kind}
        onValueChange={(kind) => {
          if (kind === 'all') onChange({ kind });
          if (kind === 'some') onChange({ kind, types: [] });
        }}
      >
        <ToggleGroupItem value="all">{t('events.all')}</ToggleGroupItem>
        <ToggleGroupItem value="some">{t('events.pick')}</ToggleGroupItem>
      </ToggleGroup>
      {value.kind === 'some' && (
        <div className="grid max-h-64 gap-3 overflow-y-auto rounded-md border p-3">
          {DOMAINS.map((domain) => (
            <fieldset key={domain} className="grid gap-2">
              <legend className="mb-1 text-xs font-medium text-muted-foreground">
                {domainLabel(domain)}
              </legend>
              {types
                .filter((e) => e.domain === domain)
                .map(({ type }) => (
                  <label key={type} className="flex items-center gap-2 text-sm">
                    <Checkbox
                      checked={value.types.includes(type)}
                      onCheckedChange={(on) =>
                        onChange({
                          kind: 'some',
                          types: on
                            ? [...value.types, type]
                            : value.types.filter((x) => x !== type),
                        })
                      }
                    />
                    <span>{eventLabel(type)}</span>
                    <code className="ml-auto font-mono text-xs text-muted-foreground">{type}</code>
                  </label>
                ))}
            </fieldset>
          ))}
        </div>
      )}
      <FieldDescription>
        {value.kind === 'all' ? t('events.allHint') : t('events.pickHint')}
      </FieldDescription>
    </Field>
  );
}
