import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vite-plus/test';

import { Toaster } from '@/shared/ui/sonner';

import { CopyButton } from './copy-button';

/** Lets or stops clipboard writes, as the browser's site setting would. */
async function clipboardWrites(state: PermissionState) {
  // TypeScript's PermissionName does not list the clipboard yet; browsers and happy-dom do.
  const name = 'clipboard-write' as PermissionName;
  Object.assign(await navigator.permissions.query({ name }), { state });
}

afterEach(() => clipboardWrites('granted'));

describe('CopyButton', () => {
  it('says Copied only for the text it copied', async () => {
    const { rerender } = render(<CopyButton text="veil://ams" />);
    fireEvent.click(screen.getByRole('button', { name: 'Copy' }));
    expect(await screen.findByRole('button', { name: 'Copied' })).toBeTruthy();
    expect(await navigator.clipboard.readText()).toBe('veil://ams');

    rerender(<CopyButton text="veil://fra" />);
    expect(screen.getByRole('button', { name: 'Copy' })).toBeTruthy();
  });

  it('keeps saying Copied for the full moment after a second click', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      render(<CopyButton text="veil://ams" />);
      const click = () => act(async () => fireEvent.click(screen.getByRole('button')));
      const wait = (ms: number) => act(async () => void vi.advanceTimersByTime(ms));
      await click();
      await wait(1000);
      await click();
      await wait(1000);
      expect(screen.getByRole('button', { name: 'Copied' })).toBeTruthy();
      await wait(1000);
      expect(screen.getByRole('button', { name: 'Copy' })).toBeTruthy();
    } finally {
      vi.useRealTimers();
    }
  });

  it('says so when the browser refuses to copy', async () => {
    await clipboardWrites('denied');
    render(
      <>
        <CopyButton text="veil://ams" />
        <Toaster />
      </>,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Copy' }));
    expect(await screen.findByText('The browser blocked copying.')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Copy' })).toBeTruthy();
  });
});
