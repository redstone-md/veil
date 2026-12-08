import { useUserLink } from '../api/queries';
import type { User } from '../api/types';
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

/**
 * The user's link, which carries every node of their groups: the QR code and
 * the link to copy. The full link holds the user's private key, so it is
 * never rendered: the page shows a shortened form and Copy writes the full
 * one from the query data.
 */
export function UserLink({ user }: { user: User }) {
  const closeDialog = useUi((s) => s.closeDialog);
  const link = useUserLink(user.id);
  const data = link.data;
  const side = data?.qr_png ? pngWidth(data.qr_png) * QR_SCALE : QR_PLACEHOLDER_PX;

  return (
    <div class="link" style={{ '--qr': `${side}px` }}>
      <DialogTitle>Link for {user.name}</DialogTitle>
      <p class="dialog-lead">Send it over a private channel. It holds this user's private key.</p>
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
