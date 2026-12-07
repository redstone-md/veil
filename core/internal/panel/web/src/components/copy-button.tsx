import { useRef, useState } from 'preact/hooks';

import './copy-button.css';

/** How long "Copied" stays before the label swaps back. */
const COPIED_MS = 1600;

type Props = {
  /** What to copy; the button is disabled until it is known. Never rendered. */
  text: string | undefined;
  label: string;
  class?: string;
  /** Takes focus when its dialog opens or moves to the step that holds it. */
  autofocus?: boolean;
};

/**
 * Copies text and confirms with a label swap ("Copy link" to "Copied" and
 * back). Both labels share one grid cell, so the button keeps its width.
 */
export function CopyButton({ text, label, class: className = 'btn', autofocus }: Props) {
  // What the last copy wrote while "Copied" shows, null once it swaps back;
  // undefined until the first copy, so neither label animates on mount.
  const [copiedText, setCopiedText] = useState<string | null>();
  // Only for the text it was copied from: new text (another node's link) is not on the clipboard.
  const copied = text !== undefined && copiedText === text;
  const [failed, setFailed] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);

  const copy = async () => {
    if (text === undefined) return;
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      // No clipboard (an insecure origin) or permission refused.
      setFailed(true);
      return;
    }
    setFailed(false);
    setCopiedText(text);
    clearTimeout(timer.current);
    timer.current = setTimeout(() => setCopiedText(null), COPIED_MS);
  };

  const swap = (shown: boolean) =>
    copiedText === undefined ? undefined : shown ? 'swap-in' : 'swap-out';

  return (
    <>
      <button
        class={className}
        type="button"
        disabled={text === undefined}
        autofocus={autofocus}
        onClick={copy}
      >
        <span class="swap-label">
          <span class={swap(!copied)} aria-hidden={copied || undefined}>
            {label}
          </span>
          <span class={swap(copied)} aria-hidden={!copied || undefined}>
            Copied
          </span>
        </span>
      </button>
      {failed && <p class="copy-failed">The browser blocked copying.</p>}
    </>
  );
}
