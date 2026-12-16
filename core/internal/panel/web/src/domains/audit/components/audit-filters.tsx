import { X } from 'lucide-react';

import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from '@/shared/ui/select';

import { ACTION_FAMILIES } from '../labels';

/** The filters as the address holds them; dates are YYYY-MM-DD in UTC. */
export type AuditParams = {
  actor: string;
  action: string;
  target: string;
  from: string;
  to: string;
};

type Props = {
  value: AuditParams;
  onChange: (key: keyof AuditParams, value: string) => void;
  onClear: () => void;
};

/** Actor, action and date filters over the audit log. */
export function AuditFilters({ value, onChange, onClear }: Props) {
  const any = Object.values(value).some(Boolean);
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Input
        key={value.actor}
        aria-label="Actor"
        placeholder="Admin or token ID"
        defaultValue={value.actor}
        className="w-full sm:w-52"
        onBlur={(e) => onChange('actor', e.currentTarget.value.trim())}
        onKeyDown={(e) => {
          if (e.key === 'Enter') onChange('actor', e.currentTarget.value.trim());
        }}
      />
      <Select value={value.action || 'all'} onValueChange={(v) => onChange('action', v)}>
        <SelectTrigger aria-label="Action" className="w-full sm:w-60">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="all">All actions</SelectItem>
          {ACTION_FAMILIES.map((f) => (
            <SelectGroup key={f.family}>
              <SelectLabel>{f.label}</SelectLabel>
              <SelectItem value={`${f.family}.*`}>{f.label}: all</SelectItem>
              {Object.entries(f.actions).map(([code, label]) => (
                <SelectItem key={code} value={code}>
                  {label}
                </SelectItem>
              ))}
            </SelectGroup>
          ))}
        </SelectContent>
      </Select>
      <Input
        type="date"
        aria-label="From"
        value={value.from}
        max={value.to || undefined}
        className="w-full sm:w-40"
        onChange={(e) => onChange('from', e.currentTarget.value)}
      />
      <Input
        type="date"
        aria-label="To"
        value={value.to}
        min={value.from || undefined}
        className="w-full sm:w-40"
        onChange={(e) => onChange('to', e.currentTarget.value)}
      />
      {value.target && (
        <Badge variant="secondary" className="gap-1 font-mono">
          {value.target}
          <button type="button" aria-label="Clear target" onClick={() => onChange('target', '')}>
            <X className="size-3" />
          </button>
        </Badge>
      )}
      {any && (
        <Button variant="ghost" onClick={onClear}>
          Clear filters
        </Button>
      )}
    </div>
  );
}
