/**
 * A button label that swaps to the verb in progress ("Retry" to "Retrying").
 * Both labels share one grid cell, so the button keeps its width; the one not
 * showing is hidden from screen readers too.
 */
export function PendingLabel({
  pending,
  idle,
  busy,
}: {
  pending: boolean;
  idle: string;
  busy: string;
}) {
  return (
    <span class="pending-label">
      <span aria-hidden={pending || undefined}>{idle}</span>
      <span aria-hidden={!pending || undefined}>{busy}</span>
    </span>
  );
}
