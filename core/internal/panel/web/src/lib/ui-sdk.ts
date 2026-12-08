import type { RefObject } from 'preact';
import { useEffect, useLayoutEffect, useRef } from 'preact/hooks';

type UiTag = 'ui-select' | 'ui-date-picker';

/** A UI SDK `valuechange`: the requested value, cancelled by `preventDefault()`. */
export type ValueChange = CustomEvent<{ value: unknown }>;

/**
 * Writes a UI SDK element's properties after every render, once its tag is
 * defined. Its data and live state (`items`, `value`) are properties, not
 * attributes, so Preact's props cannot carry them; `write` should set only
 * what differs, since a write the element already holds is not free.
 */
export function useElementProperties<K extends UiTag>(
  ref: RefObject<HTMLElementTagNameMap[K] | null>,
  tag: K,
  write: (element: HTMLElementTagNameMap[K]) => void,
) {
  useLayoutEffect(() => {
    let current = true;
    void customElements.whenDefined(tag).then(() => {
      if (current && ref.current) write(ref.current);
    });
    return () => {
      current = false;
    };
  });
}

/**
 * Hands each `valuechange` of the element to the latest `onChange`. The
 * event does not bubble, so it is heard on the element itself, through one
 * listener for the element's life.
 */
export function useValueChange(
  ref: RefObject<HTMLElement | null>,
  onChange: (event: ValueChange) => void,
) {
  const latest = useRef(onChange);
  useLayoutEffect(() => {
    latest.current = onChange;
  });
  useEffect(() => {
    const element = ref.current;
    if (!element) return;
    const listener = (event: Event) => {
      if (event instanceof CustomEvent) latest.current(event);
    };
    element.addEventListener('valuechange', listener);
    return () => element.removeEventListener('valuechange', listener);
  }, [ref]);
}
