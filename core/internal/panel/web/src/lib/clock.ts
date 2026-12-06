import { useSyncExternalStore } from 'preact/compat';
import { useRef } from 'preact/hooks';

/** How often clock-derived values are re-checked; relative times step by the minute. */
const TICK_MS = 10_000;

const listeners = new Set<() => void>();
let timer: ReturnType<typeof setInterval> | undefined;

// One shared timer, running only while something on screen reads the clock.
function subscribe(listener: () => void) {
  listeners.add(listener);
  timer ??= setInterval(() => listeners.forEach((notify) => notify()), TICK_MS);
  return () => {
    listeners.delete(listener);
    if (listeners.size === 0) {
      clearInterval(timer);
      timer = undefined;
    }
  };
}

/**
 * A value derived from the current time (unix seconds), such as "2 min ago".
 * The component re-renders only when the derived value changes: primitives
 * compare with Object.is, objects need `same` to say when two are equal.
 */
export function useClock<T>(
  derive: (now: number) => T,
  same: (a: T, b: T) => boolean = Object.is,
): T {
  const last = useRef<{ value: T }>(undefined);
  return useSyncExternalStore(subscribe, () => {
    const next = derive(Math.floor(Date.now() / 1000));
    // The store needs a stable snapshot: keep the previous one while it is the same.
    if (last.current && same(last.current.value, next)) return last.current.value;
    last.current = { value: next };
    return next;
  });
}
