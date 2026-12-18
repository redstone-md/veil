import { type ComponentType, lazy, type LazyExoticComponent } from 'react';

/**
 * The page a module exports as name, loaded on its first render. Pages load
 * on first visit: the overview's chart library alone outweighs the shell.
 */
export function lazyPage<K extends string, M extends Record<K, ComponentType>>(
  load: () => Promise<M>,
  name: K,
): LazyExoticComponent<M[K]> {
  return lazy(() => load().then((m) => ({ default: m[name] })));
}
