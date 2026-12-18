import type { QueryKey } from '@tanstack/react-query';

/** Query keys shared across domains, so a write in one refreshes what the others show. */
export const KEYS = {
  overview: ['overview'],
  users: ['users'],
  nodes: ['nodes'],
  groups: ['groups'],
  defaults: ['defaults'],
  version: ['version'],
  me: ['me'],
  admins: ['admins'],
  tokens: ['tokens'],
  roles: ['roles'],
  audit: ['audit'],
  usage: ['usage'],
  channels: ['notifications'],
  profiles: ['node-profiles'],
  commands: ['node-commands'],
  workspaces: ['workspaces'],
  billing: ['node-billing'],
  backups: ['backups'],
  signIn: ['my-sign-in'],
  signInSettings: ['sign-in-settings'],
} as const satisfies Record<string, QueryKey>;

/** Polling of the live figures on the overview. */
export const OVERVIEW_POLL_MS = 5_000;
/** Polling of the users, nodes and groups lists. */
export const LIST_POLL_MS = 10_000;
