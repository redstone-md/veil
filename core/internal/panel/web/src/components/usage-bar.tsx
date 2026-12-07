import { useId } from 'preact/hooks';

import type { NodeBytes, User } from '../api/types';
import { bytesParts, formatBytes, formatLimit } from '../lib/format';
import './usage-bar.css';

/** Amber from this percent, red at the quota. */
const NEAR_PCT = 90;

/** Whole percent; never "100%" before the quota is actually reached. */
function percent(ratio: number): number {
  const pct = Math.round(ratio * 100);
  return ratio < 1 ? Math.min(pct, 99) : pct;
}

/** How close usage is to a quota: 'near' from 90%, 'full' at it, by the printed percent. */
export function quotaLevel(used: number, quota: number): 'near' | 'full' | undefined {
  const pct = percent(quota > 0 ? used / quota : 1);
  return pct >= 100 ? 'full' : pct >= NEAR_PCT ? 'near' : undefined;
}

/** Per-node split of the month's usage, biggest first. */
function ByNode({
  id,
  usage,
  nodeNames,
}: {
  id: string;
  usage: readonly NodeBytes[];
  nodeNames: ReadonlyMap<string, string>;
}) {
  const rows = [...usage].sort((a, b) => b.bytes - a.bytes);
  return (
    <div class="pop" id={id} role="tooltip">
      <div class="pop-title">By node</div>
      {rows.map((n) => (
        <div class="pop-row" key={n.node_id}>
          <span>{nodeNames.get(n.node_id) ?? n.node_id.slice(0, 8)}</span>
          <span>{formatBytes(n.bytes)}</span>
        </div>
      ))}
    </div>
  );
}

/**
 * A user's usage this month: the figure against their quota with a bar, or the
 * figure alone when there is no limit. Hover or focus shows the split by node.
 */
export function UsageCell({
  user,
  nodeNames,
}: {
  user: User;
  nodeNames: ReadonlyMap<string, string>;
}) {
  const popId = useId();
  const used = bytesParts(user.used_bytes);
  const quota = user.quota_bytes;
  const hasSplit = user.usage_by_node.length > 0;
  const split = hasSplit && <ByNode id={popId} usage={user.usage_by_node} nodeNames={nodeNames} />;
  const focus = hasSplit ? { tabIndex: 0, 'aria-describedby': popId } : {};

  if (quota === undefined) {
    return (
      <div class="cell usage" role="cell" {...focus}>
        <div class="usage-line">
          <b>{`${used.value} ${used.unit}`}</b>
          <span class="dim">No limit</span>
        </div>
        {split}
      </div>
    );
  }

  const ratio = quota > 0 ? user.used_bytes / quota : 1;
  const pct = percent(ratio);
  // From the printed percent, so the colour always agrees with the number.
  const level = quotaLevel(user.used_bytes, quota) ?? '';
  // "41.2 of 300 GB" when both share a unit, "212 GB of 1 TB" otherwise.
  const figure = used.unit === bytesParts(quota).unit ? used.value : `${used.value} ${used.unit}`;

  return (
    <div class={`cell usage ${level}`} role="cell" {...focus}>
      <div class="usage-line">
        <span>
          <b>{figure}</b> of {formatLimit(quota)}
        </span>
        <span class="pct">{pct}%</span>
      </div>
      <div
        class="bar"
        role="progressbar"
        aria-label={`${pct}% of quota used`}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.min(pct, 100)}
      >
        <i style={{ transform: `scaleX(${Math.min(ratio, 1)})` }} />
      </div>
      {split}
    </div>
  );
}
