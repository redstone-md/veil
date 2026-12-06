// How the apps write core's session metrics. Pure, so it runs under
// `npm test`. Twin of clients/desktop/src/format.js; keep the two in step.

const pad2 = (n) => String(n).padStart(2, "0");

/** Seconds as a clock: "0:07", "4:07", "1:24:07". */
export function formatElapsed(seconds) {
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  const s = seconds % 60;
  return h ? `${h}:${pad2(m)}:${pad2(s)}` : `${m}:${pad2(s)}`;
}

const RATE_UNITS = ["B/s", "KB/s", "MB/s", "GB/s"];

/** Bytes per second in binary units: "512 B/s", "180 KB/s", "2.4 MB/s". */
export function formatRate(bytesPerSecond) {
  let value = bytesPerSecond;
  let unit = 0;
  while (value >= 1024 && unit < RATE_UNITS.length - 1) {
    value /= 1024;
    unit++;
  }
  const digits = unit && value < 10 ? 1 : 0;
  return `${value.toFixed(digits)} ${RATE_UNITS[unit]}`;
}

/** Round-trip time in ms, "—" until core has measured one. */
export function formatLatency(ms) {
  if (!ms) return "—";
  return `${ms < 10 ? ms.toFixed(1) : Math.round(ms)} ms`;
}
