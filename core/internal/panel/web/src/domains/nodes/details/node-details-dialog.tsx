import { Trans, useTranslation } from 'react-i18next';
import { useState } from 'react';
import { toast } from 'sonner';

import type { JoinedNode } from '@/shared/api/types';
import { GB_PATTERN } from '@/shared/lib/limits';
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
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
  FieldLegend,
  FieldSet,
} from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Textarea } from '@/shared/ui/textarea';

import { useSetNodeDetails } from './api';
import { countries, flag } from './countries';
import { initialFields, NO_COUNTRY, readDetails } from './details-form';

type Props = { node: JoinedNode; open: boolean; onOpenChange: (open: boolean) => void };

/** One labelled input of the dialog. */
function TextField({
  id,
  label,
  hint,
  ...input
}: { id: string; label: string; hint?: string } & React.ComponentProps<typeof Input>) {
  return (
    <Field>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <Input id={id} name={id.replace('node-', '').replaceAll('-', '_')} {...input} />
      {hint && <FieldDescription>{hint}</FieldDescription>}
    </Field>
  );
}

/** Where a node is, how much it may move, how its traffic counts, and what it costs. */
export function NodeDetailsDialog({ node, open, onOpenChange }: Props) {
  const { t } = useTranslation(['nodes', 'common']);
  const save = useSetNodeDetails({ inline: true });
  const [country, setCountry] = useState(node.country || NO_COUNTRY);
  const f = initialFields(node);
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>
            <Trans
              t={t}
              i18nKey="details.dialogTitle"
              values={{ name: node.name }}
              components={{ name: <span className="font-mono" /> }}
            />
          </DialogTitle>
          <DialogDescription>{t('details.dialogDescription')}</DialogDescription>
        </DialogHeader>
        <form
          id="node-details"
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate(
              { id: node.id, body: readDetails(e.currentTarget, country) },
              { onSuccess: () => (toast.success(t('details.saved')), onOpenChange(false)) },
            );
          }}
        >
          <FieldGroup>
            <FieldSet>
              <FieldLegend>{t('details.location')}</FieldLegend>
              <div className="grid gap-4 sm:grid-cols-2">
                <Field>
                  <FieldLabel htmlFor="node-country">{t('details.country')}</FieldLabel>
                  <Select value={country} onValueChange={setCountry}>
                    <SelectTrigger id="node-country" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value={NO_COUNTRY}>{t('details.notSet')}</SelectItem>
                      {countries().map((c) => (
                        <SelectItem key={c.code} value={c.code}>
                          {flag(c.code)} {c.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
                <TextField
                  id="node-region"
                  label={t('details.region')}
                  maxLength={64}
                  defaultValue={f.region}
                />
              </div>
            </FieldSet>
            <FieldSet>
              <FieldLegend>{t('details.traffic')}</FieldLegend>
              <div className="grid gap-4 sm:grid-cols-2">
                <TextField
                  id="node-cap"
                  label={t('details.cap')}
                  inputMode="decimal"
                  pattern={GB_PATTERN}
                  defaultValue={f.cap}
                  hint={t('details.capHint')}
                />
                <TextField
                  id="node-alert"
                  label={t('details.alert')}
                  type="number"
                  min={1}
                  max={100}
                  defaultValue={f.alert}
                  hint={t('details.alertHint')}
                />
                <TextField
                  id="node-reset-day"
                  label={t('details.resetDay')}
                  type="number"
                  min={1}
                  max={28}
                  required
                  defaultValue={f.resetDay}
                  hint={t('details.resetDayHint')}
                />
                <TextField
                  id="node-multiplier"
                  label={t('details.multiplierLabel')}
                  inputMode="decimal"
                  pattern={String.raw`\d{1,2}(?:[.,]\d{1,2})?`}
                  required
                  defaultValue={f.multiplier}
                  hint={t('details.multiplierHint')}
                />
              </div>
            </FieldSet>
            <FieldSet>
              <FieldLegend>{t('details.billing')}</FieldLegend>
              <div className="grid gap-4 sm:grid-cols-2">
                <TextField
                  id="node-provider"
                  label={t('details.provider')}
                  maxLength={64}
                  defaultValue={f.provider}
                />
                <TextField
                  id="node-billing-day"
                  label={t('details.renewsDay')}
                  type="number"
                  min={1}
                  max={28}
                  defaultValue={f.billingDay}
                />
                <TextField
                  id="node-cost"
                  label={t('details.monthlyCost')}
                  inputMode="decimal"
                  pattern={String.raw`\d{1,9}(?:[.,]\d{1,2})?`}
                  defaultValue={f.cost}
                />
                <TextField
                  id="node-currency"
                  label={t('details.currency')}
                  pattern="[A-Za-z]{3}"
                  maxLength={3}
                  placeholder="EUR"
                  className="uppercase"
                  defaultValue={f.currency}
                  hint={t('details.currencyHint')}
                />
              </div>
              <Field>
                <FieldLabel htmlFor="node-notes">{t('details.notes')}</FieldLabel>
                <Textarea id="node-notes" name="notes" maxLength={2000} defaultValue={f.notes} />
              </Field>
            </FieldSet>
          </FieldGroup>
        </form>
        {save.error && <FieldError role="alert">{save.error.message}</FieldError>}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t('common:cancel')}
          </Button>
          <Button type="submit" form="node-details" disabled={save.isPending}>
            {t('common:save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
