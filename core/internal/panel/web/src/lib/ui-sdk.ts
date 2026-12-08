import type { RefObject } from 'preact';
import { useLayoutEffect } from 'preact/hooks';

type UiTag = 'ui-select' | 'ui-date-picker';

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
