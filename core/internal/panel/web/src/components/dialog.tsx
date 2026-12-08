import { type ComponentChildren, createContext } from 'preact';
import { useContext, useEffect, useId, useRef } from 'preact/hooks';

import { ApiError } from '../api/client';
import { PendingLabel } from './pending-label';
import './dialog.css';

const FOCUSABLE =
  'input:not([disabled]), select:not([disabled]), button:not([disabled]), [href], [tabindex]:not([tabindex="-1"])';

/** Native showModal() focuses unevenly across browsers: the first [autofocus], else the first control. */
function focusInto(el: HTMLElement) {
  (
    el.querySelector<HTMLElement>('[autofocus]') ?? el.querySelector<HTMLElement>(FOCUSABLE)
  )?.focus();
}

const TitleId = createContext<string | undefined>(undefined);

/** The dialog's heading; it also names the dialog for screen readers. */
export function DialogTitle({ children }: { children: ComponentChildren }) {
  return (
    <h2 id={useContext(TitleId)} class="dialog-title">
      {children}
    </h2>
  );
}

/** What to tell the operator about a failed request: the server's own words, if it answered. */
export function failureText(error: Error): string {
  return error instanceof ApiError ? error.message : 'The panel is not answering.';
}

/** A failed request's reason, inline above the dialog's buttons. */
export function DialogError({ error }: { error: Error | null }) {
  return error && <p class="dialog-error">{failureText(error)}</p>;
}

/** The request a dialog's action sends, as a mutation reports it. */
export type DialogRequest = { isPending: boolean; error: Error | null };

type ConfirmationProps = {
  title: string;
  /** What confirming does, under the title. */
  children: ComponentChildren;
  /** The action's label, and its label while `request` is on its way. */
  idle: string;
  busy: string;
  request: DialogRequest;
  onConfirm: () => void;
  onCancel: () => void;
};

/**
 * A confirmation's content (shown as an alert dialog): the question, what
 * confirming does, and the destructive action, which shows its request's
 * progress and why it failed.
 */
export function Confirmation({
  title,
  children,
  idle,
  busy,
  request,
  onConfirm,
  onCancel,
}: ConfirmationProps) {
  return (
    <>
      <DialogTitle>{title}</DialogTitle>
      <p class="dialog-lead">{children}</p>
      <DialogError error={request.error} />
      <div class="dialog-foot">
        <button class="btn" type="button" onClick={onCancel}>
          Cancel
        </button>
        <button
          class="btn destructive"
          type="button"
          disabled={request.isPending}
          onClick={onConfirm}
        >
          <PendingLabel pending={request.isPending} idle={idle} busy={busy} />
        </button>
      </div>
    </>
  );
}

type Props = {
  /** Shown while true; on false it plays its close transition, then calls onExited. */
  open: boolean;
  /** Changes when other content replaces this one while open; focus moves into the new content. */
  step: string;
  /** A confirmation: announced as an alert dialog, and a backdrop click leaves it open. */
  alert?: boolean;
  /** As wide as its content (the link's QR code) instead of the 440px form width. */
  fit?: boolean;
  /** Escape, or a backdrop click on a dialog that is not a confirmation. */
  onDismiss: () => void;
  /** The close transition has finished; the caller can unmount the dialog. */
  onExited: () => void;
  children: ComponentChildren;
};

/**
 * A modal on the native <dialog> (top layer, inert page, Escape). One element
 * stays open while its content changes (Add user to the new user's link), so
 * focus goes back to the control that opened the first one.
 */
export function Dialog({ open, step, alert, fit, onDismiss, onExited, children }: Props) {
  const ref = useRef<HTMLDialogElement>(null);
  const opener = useRef<HTMLElement | null>(null);
  const pressedBackdrop = useRef(false);
  // Set while the close event of our own close() is on its way: browsers
  // deliver it as a later task, maybe after the dialog has opened again.
  const closing = useRef(false);
  const titleId = useId();

  // Syncs the native element, which lives outside Preact's state, with `open`.
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (open) {
      if (!el.open) {
        opener.current =
          document.activeElement instanceof HTMLElement ? document.activeElement : null;
        el.showModal();
      }
      focusInto(el);
      return;
    }
    // Already closed when the browser did it itself (onClose reported it).
    if (el.open) {
      closing.current = true;
      el.close();
    }
    if (opener.current?.isConnected) opener.current.focus();
    // The close transition keeps the element visible (display and overlay are discrete).
    let current = true;
    void Promise.allSettled(el.getAnimations({ subtree: true }).map((a) => a.finished)).then(() => {
      if (current && !el.open) onExited();
    });
    return () => {
      current = false;
    };
  }, [open, step]);

  return (
    <dialog
      ref={ref}
      class={fit ? 'dialog fit' : 'dialog'}
      role={alert ? 'alertdialog' : undefined}
      aria-labelledby={titleId}
      onCancel={(event) => {
        event.preventDefault();
        onDismiss();
      }}
      // Closed by the browser itself (a second Escape cannot always be cancelled),
      // not by the effect above.
      onClose={() => {
        if (closing.current) closing.current = false;
        else onDismiss();
      }}
      // The body fills the box, so only the backdrop targets the <dialog> itself.
      onPointerDown={(event) => (pressedBackdrop.current = event.target === event.currentTarget)}
      onClick={(event) => {
        if (!alert && pressedBackdrop.current && event.target === event.currentTarget) onDismiss();
      }}
    >
      <TitleId.Provider value={titleId}>
        <div class="dialog-body">{children}</div>
      </TitleId.Provider>
    </dialog>
  );
}
