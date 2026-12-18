import { useSearchParams } from 'react-router';

/**
 * A page's filters in the address, so a view can be shared. `set` changes
 * one in place, without a new history entry; an empty value or "all" removes
 * it. `clear` removes them all.
 */
export function useSearchParam() {
  const [params, setParams] = useSearchParams();
  const set = (key: string, value: string | undefined) =>
    setParams(
      (p) => {
        if (!value || value === 'all') p.delete(key);
        else p.set(key, value);
        return p;
      },
      { replace: true },
    );
  const clear = () => setParams(new URLSearchParams(), { replace: true });
  return { params, set, clear };
}
