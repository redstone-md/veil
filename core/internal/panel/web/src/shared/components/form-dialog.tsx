import { type ReactNode, useId } from 'react';
import { useTranslation } from 'react-i18next';

import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/shared/ui/dialog';
import { FieldError } from '@/shared/ui/field';

/** What the dialog needs of a mutation. */
type Write = { error: Error | null; isPending: boolean; reset: () => void };

type Props = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Opens the dialog; leave it out to open it from elsewhere. */
  trigger?: ReactNode;
  title: ReactNode;
  description?: ReactNode;
  /** The dialog's width, such as sm:max-w-md. */
  className?: string;
  /** The writes the form sends: their error shows under it, a pending one disables Submit, and closing resets them. */
  write: Write | readonly Write[];
  /** Gets the submitted fields, and `close` for when the write succeeds. */
  onSubmit: (data: FormData, close: () => void) => void;
  submit: ReactNode;
  submitDisabled?: boolean;
  destructive?: boolean;
  /** Shown in place of the form once it is done, with only a Done button: a secret or codes shown once. */
  result?: ReactNode;
  /**
   * An outcome shown under the form or the result, in a live region that
   * stays mounted across both, so screen readers hear each change.
   */
  status?: ReactNode;
  /** Runs on every close, after the writes reset: forget what the dialog kept. */
  onClose?: () => void;
  /** The form's fields. */
  children: ReactNode;
};

/**
 * A dialog around one form and the write it sends: the write's error under
 * the form, Cancel and Submit below it. Every way of closing (Cancel, Done,
 * Escape, `close` after a success) resets the write, so the next opening
 * starts clean.
 */
export function FormDialog({
  open,
  onOpenChange,
  trigger,
  title,
  description,
  className,
  write,
  onSubmit,
  submit,
  submitDisabled,
  destructive,
  result,
  status,
  onClose,
  children,
}: Props) {
  const id = useId();
  const { t } = useTranslation();
  const writes = [write].flat();
  const error = writes.find((w) => w.error)?.error;
  const close = () => {
    onOpenChange(false);
    for (const w of writes) w.reset();
    onClose?.();
  };

  return (
    <Dialog open={open} onOpenChange={(next) => (next ? onOpenChange(true) : close())}>
      {trigger && <DialogTrigger asChild>{trigger}</DialogTrigger>}
      <DialogContent className={className}>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          {description && <DialogDescription>{description}</DialogDescription>}
        </DialogHeader>
        {result ? (
          result
        ) : (
          <form
            id={id}
            onSubmit={(e) => {
              e.preventDefault();
              onSubmit(new FormData(e.currentTarget), close);
            }}
          >
            {children}
          </form>
        )}
        {/* Empty, it takes back the grid gap it would add. */}
        <div aria-live="polite" className="empty:-mt-4">
          {status}
        </div>
        {error && <FieldError role="alert">{error.message}</FieldError>}
        <DialogFooter>
          {result ? (
            <Button onClick={close}>{t('done')}</Button>
          ) : (
            <>
              <Button variant="outline" onClick={close}>
                {t('cancel')}
              </Button>
              <Button
                type="submit"
                form={id}
                variant={destructive ? 'destructive' : 'default'}
                disabled={submitDisabled || writes.some((w) => w.isPending)}
              >
                {submit}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
