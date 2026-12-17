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
import { COUNTRIES, flag } from './countries';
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
  const save = useSetNodeDetails();
  const [country, setCountry] = useState(node.country || NO_COUNTRY);
  const f = initialFields(node);
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>
            Details of <span className="font-mono">{node.name}</span>
          </DialogTitle>
          <DialogDescription>
            Location, traffic cap and costs. Only panel-wide admins see the costs.
          </DialogDescription>
        </DialogHeader>
        <form
          id="node-details"
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate(
              { id: node.id, body: readDetails(e.currentTarget, country) },
              { onSuccess: () => (toast.success('Details saved'), onOpenChange(false)) },
            );
          }}
        >
          <FieldGroup>
            <FieldSet>
              <FieldLegend>Location</FieldLegend>
              <div className="grid gap-4 sm:grid-cols-2">
                <Field>
                  <FieldLabel htmlFor="node-country">Country</FieldLabel>
                  <Select value={country} onValueChange={setCountry}>
                    <SelectTrigger id="node-country" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value={NO_COUNTRY}>Not set</SelectItem>
                      {COUNTRIES.map((c) => (
                        <SelectItem key={c.code} value={c.code}>
                          {flag(c.code)} {c.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
                <TextField
                  id="node-region"
                  label="Region or city"
                  maxLength={64}
                  defaultValue={f.region}
                />
              </div>
            </FieldSet>
            <FieldSet>
              <FieldLegend>Traffic</FieldLegend>
              <div className="grid gap-4 sm:grid-cols-2">
                <TextField
                  id="node-cap"
                  label="Cap per period, GB"
                  inputMode="decimal"
                  pattern={GB_PATTERN}
                  defaultValue={f.cap}
                  hint="Empty for no cap. At the cap, clients stop getting this node."
                />
                <TextField
                  id="node-alert"
                  label="Alert at, %"
                  type="number"
                  min={1}
                  max={100}
                  defaultValue={f.alert}
                  hint="Once per period."
                />
                <TextField
                  id="node-reset-day"
                  label="Period starts on day"
                  type="number"
                  min={1}
                  max={28}
                  required
                  defaultValue={f.resetDay}
                  hint="Day of the month, UTC. 1 is the calendar month."
                />
                <TextField
                  id="node-multiplier"
                  label="Consumption multiplier"
                  inputMode="decimal"
                  pattern={String.raw`\d{1,2}(?:[.,]\d{1,2})?`}
                  required
                  defaultValue={f.multiplier}
                  hint="User traffic here counts this many times toward their limit, 0.1 to 10."
                />
              </div>
            </FieldSet>
            <FieldSet>
              <FieldLegend>Billing</FieldLegend>
              <div className="grid gap-4 sm:grid-cols-2">
                <TextField
                  id="node-provider"
                  label="Provider"
                  maxLength={64}
                  defaultValue={f.provider}
                />
                <TextField
                  id="node-billing-day"
                  label="Renews on day"
                  type="number"
                  min={1}
                  max={28}
                  defaultValue={f.billingDay}
                />
                <TextField
                  id="node-cost"
                  label="Monthly cost"
                  inputMode="decimal"
                  pattern={String.raw`\d{1,9}(?:[.,]\d{1,2})?`}
                  defaultValue={f.cost}
                />
                <TextField
                  id="node-currency"
                  label="Currency"
                  pattern="[A-Za-z]{3}"
                  maxLength={3}
                  placeholder="EUR"
                  className="uppercase"
                  defaultValue={f.currency}
                  hint="ISO 4217 code."
                />
              </div>
              <Field>
                <FieldLabel htmlFor="node-notes">Notes</FieldLabel>
                <Textarea id="node-notes" name="notes" maxLength={2000} defaultValue={f.notes} />
              </Field>
            </FieldSet>
          </FieldGroup>
        </form>
        {save.error && <FieldError role="alert">{save.error.message}</FieldError>}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button type="submit" form="node-details" disabled={save.isPending}>
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
