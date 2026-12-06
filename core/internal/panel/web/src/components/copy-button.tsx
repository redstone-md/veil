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
  // undefined until the first copy, so neither label animates on mount.
  const [copied, setCopied] = useState<boolean>();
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
    setCopied(true);
    clearTimeout(timer.current);
    timer.current = setTimeout(() => setCopied(false), COPIED_MS);
  };

  const swap = (shown: boolean) =>
    copied === undefined ? undefined : shown ? 'swap-in' : 'swap-out';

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
          <span class={swap(copied === true)} aria-hidden={!copied || undefined}>
            Copied
          </span>
        </span>
      </button>
      {failed && <p class="copy-failed">The browser blocked copying.</p>}
    </>
  );
}
