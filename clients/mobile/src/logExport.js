// The text a user shares from Settings → Export log: why the system
// last took the tunnel down, then the tunnel's session log as libveil
// keeps it on the device, the rotated-out file first. Pure, so it runs
// under `npm test` without React Native.

/**
 * previous and current are the contents of veil.log.1 and veil.log
 * ("" when a file is missing); disconnectError is the system's last
 * disconnect error ("" when it recorded none).
 */
export function composeLogExport({ previous, current, disconnectError, exportedAt }) {
  return [
    `Veil session log, exported ${exportedAt.toISOString()}`,
    `Last disconnect error: ${disconnectError || "none"}`,
    "",
    "--- veil.log.1 ---",
    previous || "(empty)\n",
    "--- veil.log ---",
    current || "(empty)\n",
  ].join("\n");
}
