import { useState } from 'preact/hooks';

import { ApiError } from '../api/client';
import { formatClock } from '../lib/format';
import { PendingLabel } from './pending-label';
import './stale-notice.css';

/** A 401 signs the operator out; anything else means the panel is not answering. */
export function notAnswering(error: Error | null): boolean {
  return error !== null && !(error instanceof ApiError && error.status === 401);
}

/** The panel stopped answering: says since when the page's data is, and offers Retry. */
export function StaleNotice({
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
