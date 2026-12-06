import { useSyncExternalStore } from 'preact/compat';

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
 * The component re-renders only when the derived value changes, so derive a
 * primitive (compared with Object.is).
 */
export function useClock<T extends string | number | undefined>(derive: (now: number) => T): T {
  return useSyncExternalStore(subscribe, () => derive(Math.floor(Date.now() / 1000)));
}
