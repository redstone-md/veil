import type { ComponentChildren } from 'preact';
import { useState } from 'preact/hooks';

import { ApiError } from '../api/client';
import { useOverview } from '../api/queries';
import type { Overview } from '../api/types';
import { bytesParts, formatClock, monthName, rateParts } from '../lib/format';
import { LiveNumber } from './live-number';
import { PendingLabel } from './pending-label';
import { Sparkline } from './sparkline';
import './live-strip.css';

/** caution: amber value (a node offline). alert: red value (needs action now). */
type Tone = 'caution' | 'alert' | undefined;

const DASH = '–';

function Stat({
  label,
  value,
  unit,
  tone,
}: {
  label: string;
  value: string | undefined;
  unit?: ComponentChildren;
  tone?: Tone;
}) {
  return (
    <div class={tone ? `strip-cell ${tone}` : 'strip-cell'}>
      <div class="strip-label">{label}</div>
      <div class="strip-value">
        {value === undefined ? DASH : <LiveNumber text={value} />}
        {value !== undefined && unit && <span class="strip-unit">{unit}</span>}
      </div>
    </div>
  );
}

function nodesTone(online: number, total: number): Tone {
  if (online === total) return undefined;
  return online === 0 ? 'alert' : 'caution';
}

type Props = {
  overview: Overview | undefined;
  /** When the overview was last fetched, in unix ms (0 before the first answer). */
  updatedAt: number;
  /** The panel stopped answering: the dot goes hollow and the label gives the time of the last data. */
  stale: boolean;
};

/** Fleet throughput and four counts. */
function LiveStrip({ overview: ov, updatedAt, stale }: Props) {
  const at = (updatedAt || Date.now()) / 1000;
  const rate = ov && rateParts(ov.rate_bps);
  const usage = ov && bytesParts(ov.bytes_used_month);

  return (
    <section class="strip" aria-label="Live">
      <div class="strip-cell strip-live">
        <div class="strip-label">
          <i class={stale ? 'live-dot stale' : 'live-dot'} />
          {stale && ov ? `Throughput at ${formatClock(at)}` : 'Throughput now'}
        </div>
        <div class="strip-live-body">
          <div class="strip-value">
            {rate ? <LiveNumber text={rate.value} /> : DASH}
            {rate && <span class="strip-unit">{rate.unit}</span>}
          </div>
          <Sparkline series={ov?.rate_series ?? []} />
        </div>
        <div class="strip-caption">All nodes, last 2 minutes</div>
      </div>
      <Stat
        label="Nodes online"
        value={ov && String(ov.nodes_online)}
        unit={ov && `of ${ov.nodes_total}`}
        tone={ov && nodesTone(ov.nodes_online, ov.nodes_total)}
      />
      <Stat
        label="Active users"
        value={ov && String(ov.users_active)}
        unit={ov && `of ${ov.users_total}`}
      />
      <Stat label={`Usage in ${monthName(at)}`} value={usage?.value} unit={usage?.unit} />
      <Stat
        label="At quota"
        value={ov && String(ov.users_at_quota)}
        unit={
          ov &&
          (ov.users_with_quota > 0 ? `of ${ov.users_with_quota} with a quota` : 'no quotas set')
        }
        tone={ov && ov.users_at_quota > 0 ? 'alert' : undefined}
      />
    </section>
  );
}

/** A 401 signs the operator out; anything else means the panel is not answering. */
function notAnswering(error: Error | null): boolean {
  return error !== null && !(error instanceof ApiError && error.status === 401);
}

function StaleNotice({
  since,
  onRetry,
}: {
  /** The time of the last good data, unix seconds; none if there never was any. */
  since: number | undefined;
  onRetry: () => Promise<unknown>;
}) {
  const [retrying, setRetrying] = useState(false);
  return (
    <div class="stale-notice" role="status">
      <span>
        The panel is not answering.
        {since !== undefined && ` These numbers are from ${formatClock(since)}.`}
      </span>
      <button
        class="btn"
        type="button"
        disabled={retrying}
        onClick={() => {
          setRetrying(true);
          void onRetry().finally(() => setRetrying(false));
        }}
      >
        <PendingLabel pending={retrying} idle="Retry" busy="Retrying" />
      </button>
    </div>
  );
}

/**
 * The glance above the users table, and the notice when the panel stops
 * answering. It owns the overview subscription, so the 5 s poll re-renders
 * only this, never the table below.
 */
export function Live() {
  const overview = useOverview();
  const stale = notAnswering(overview.error);
  return (
    <>
      <LiveStrip overview={overview.data} updatedAt={overview.dataUpdatedAt} stale={stale} />
      {stale && (
        <StaleNotice
          since={overview.data && Math.floor(overview.dataUpdatedAt / 1000)}
          onRetry={overview.refetch}
        />
      )}
    </>
  );
}
