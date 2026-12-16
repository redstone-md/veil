import { isJoined, useNodes } from '@/domains/nodes/api';

/**
 * How the panel presents itself. One server reads as a single box to look
 * after; from the second node on, the panel shows the fleet: node lists,
 * groups and per-node figures.
 */
export type Mode = 'single' | 'fleet';

/** The panel's mode, from the number of joined nodes; fleet while the list loads, so nothing hides and reappears. */
export function useMode(): Mode {
  const { data } = useNodes();
  if (!data) return 'fleet';
  return data.filter(isJoined).length <= 1 ? 'single' : 'fleet';
}
