import { useId, useState } from 'preact/hooks';

import { useJoinedNodes, useUserLink } from '../api/queries';
import type { JoinedNode, User } from '../api/types';
import { CopyButton } from '../components/copy-button';
import { DialogTitle, failureText } from '../components/dialog';
import { shortenLink } from '../lib/format';
import { useUi } from '../state/ui';

/** The QR tile while the link loads or when there is none: the mockup's 93 modules. */
const QR_PLACEHOLDER_PX = 279;
/** The server draws 4 px per module (links.go); the design shows 3, so modules stay whole pixels. */
const QR_SCALE = 3 / 4;

/** The PNG's width from its IHDR header (bytes 16 to 19), without decoding the image. */
function pngWidth(base64: string): number {
  const head = atob(base64.slice(0, 32));
  let width = 0;
  for (let i = 16; i < 20; i++) width = width * 256 + head.charCodeAt(i);
  return width;
}

/** Nodes that can serve a link first; offline ones last, where they cannot be picked. */
function pickable(nodes: readonly JoinedNode[]): JoinedNode[] {
  const rank = (n: JoinedNode) => (n.state === 'offline' ? 2 : n.info ? 0 : 1);
  return [...nodes].sort((a, b) => rank(a) - rank(b));
}

function NodePicker({
  nodes,
  value,
  onPick,
}: {
  nodes: readonly JoinedNode[];
  value: string;
  onPick: (id: string) => void;
}) {
  const id = useId();
  const options = pickable(nodes);
  const picked = nodes.find((n) => n.id === value);
  return (
    <div class="field first">
      <label class="field-label strong" for={id}>
        Node
      </label>
      {/* The native select sits over a face that shows the name and its host. */}
      <span class="input picker">
        <span aria-hidden="true">{picked?.name ?? '–'}</span>
        <span class="picker-host" aria-hidden="true">
          {picked?.info?.public_host}
        </span>
        <svg viewBox="0 0 16 16" aria-hidden="true">
          <path d="M4 6l4 4 4-4" />
        </svg>
        <select
          id={id}
          value={value}
          disabled={options.length === 0}
          onChange={(event) => onPick(event.currentTarget.value)}
        >
          {options.map((n) => (
            <option key={n.id} value={n.id} disabled={n.state === 'offline'}>
              {n.state === 'offline' ? `${n.name} (offline)` : n.name}
            </option>
          ))}
        </select>
      </span>
    </div>
  );
}

/**
 * The user's link: a node picker, the QR code and the link to copy. The full
 * link holds the user's private key, so it is never rendered: the page shows
 * a shortened form and Copy writes the full one from the query data.
 */
export function UserLink({ user }: { user: User }) {
  const closeDialog = useUi((s) => s.closeDialog);
  const nodes = useJoinedNodes().data ?? [];
  // Undefined until the operator picks: the server chooses the default node.
  const [nodeId, setNodeId] = useState<string>();
  const link = useUserLink(user.id, nodeId);
  const data = link.data;
  const side = data?.qr_png ? pngWidth(data.qr_png) * QR_SCALE : QR_PLACEHOLDER_PX;

  return (
    <div class="link" style={{ '--qr': `${side}px` }}>
      <DialogTitle>Link for {user.name}</DialogTitle>
      <p class="dialog-lead">Send it over a private channel. It holds this user's private key.</p>
      <NodePicker nodes={nodes} value={nodeId ?? data?.node_id ?? ''} onPick={setNodeId} />
      {link.error && <p class="qr qr-none">{failureText(link.error)}</p>}
      {link.isPending && <div class="qr qr-wait" />}
      {/* Absent when the server could not draw the code; the link still copies. */}
      {data?.qr_png && (
        <img
          class="qr"
          src={`data:image/png;base64,${data.qr_png}`}
          alt={`QR code for ${user.name}`}
        />
      )}
      {!link.error && (
        <div class="copy-row">
          <span class="input mono">{data ? shortenLink(data.link) : '–'}</span>
          <CopyButton class="btn primary" text={data?.link} label="Copy link" />
        </div>
      )}
      <div class="dialog-foot">
        <button class="btn" type="button" onClick={closeDialog}>
          Done
        </button>
      </div>
    </div>
  );
}
