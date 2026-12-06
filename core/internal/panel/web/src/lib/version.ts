const SEMVER = /^v(\d+)\.(\d+)\.(\d+)$/;

/** The numeric parts of a release version ("v0.4.1"); none for dev builds and pre-releases. */
function parts(version: string): number[] | undefined {
  return SEMVER.exec(version)?.slice(1).map(Number);
}

/**
 * Whether a node runs an older release than the panel. Only plain vX.Y.Z
 * releases compare; anything else (a dev build, a pre-release) is never
 * flagged.
 */
export function isOlder(version: string, panel: string): boolean {
  const ours = parts(version);
  const theirs = parts(panel);
  if (!ours || !theirs) return false;
  const diff = ours.map((n, i) => n - (theirs[i] ?? 0)).find((d) => d !== 0);
  return diff !== undefined && diff < 0;
}
