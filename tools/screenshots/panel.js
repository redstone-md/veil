// Renders the panel's web UI (core/internal/panel/web, built with
// `npx vp build`) against made-up API answers and saves the README
// screenshots: Users in dark and light, then Nodes and Groups.
//
//   cd core/internal/panel/web && npm install && npx vp build
//   node tools/screenshots/panel.js docs/assets/screenshots
const { chromium } = require("playwright");
const path = require("path");
const fs = require("fs");

const out = process.argv[2] || "screenshots";
fs.mkdirSync(out, { recursive: true });
const dist = path.join(__dirname, "../../core/internal/panel/web/dist");

const now = Math.floor(Date.now() / 1000);
const GB = 1024 ** 3;
const DAY = 86400;

const groups = [
  { id: "g-de", name: "Germany", nodes: 2, users: 7 },
  { id: "g-nl", name: "Netherlands", nodes: 1, users: 5 },
  { id: "g-pro", name: "Premium", nodes: 2, users: 3 },
];

const transports = (host) => [
  { type: "reality", addr: "0.0.0.0:443", sni: "www.microsoft.com" },
  { type: "quic", addr: "0.0.0.0:18443" },
];
const joined = (id, name, host, group_ids, sessions, rate, usedGB, extra = {}) => ({
  id, name, state: "online", created_at: now - 40 * DAY, last_poll: now - 4,
  remote_addr: `${host}:40000`, rate_bps: rate, used_month: usedGB * GB, group_ids,
  info: { version: "v0.7.0", uptime_s: 9 * DAY, sessions, public_host: host, static_pubkey_b64: "AAAA", transports: transports(host) },
  ...extra,
});
const nodes = [
  joined("n-fra", "fra-1", "203.0.113.24", ["g-de", "g-pro"], 14, 6.1e6, 812),
  joined("n-nue", "nue-1", "203.0.113.31", ["g-de"], 9, 3.4e6, 455),
  joined("n-ams", "ams-1", "198.51.100.7", ["g-nl", "g-pro"], 11, 4.8e6, 603),
  joined("n-hel", "hel-1", "198.51.100.40", ["g-de"], 0, 0, 37, { state: "offline", last_poll: now - 3 * 3600 }),
];

const user = (name, used, quota, groups, devices, extra = {}) => ({
  id: `u-${name}`, name, created_at: now - 60 * DAY, used_bytes: used * GB,
  quota_bytes: quota ? quota * GB : undefined, last_seen: now - 90, status: "active",
  usage_by_node: [{ node_id: "n-fra", bytes: used * 0.6 * GB }, { node_id: "n-ams", bytes: used * 0.4 * GB }],
  groups, device_limit: null, devices, ...extra,
});
const users = [
  user("anna", 182.4, 500, ["g-de", "g-pro"], 3, { expires_at: now + 210 * DAY }),
  user("boris", 96.1, 100, ["g-de"], 2),
  user("family", 341.7, 0, ["g-de", "g-nl"], 5, { device_limit: 6 }),
  user("katya", 12.3, 50, ["g-nl"], 1, { expires_at: now + 12 * DAY }),
  user("mark", 54.9, 0, ["g-de", "g-pro"], 2),
  user("office", 410.2, 1000, ["g-de", "g-nl", "g-pro"], 3),
  user("pavel", 50.0, 50, ["g-de"], 2, { status: "quota_exceeded" }),
  user("guest", 0.8, 10, ["g-nl"], 0, { status: "revoked", last_seen: now - 9 * DAY }),
];

const series = Array.from({ length: 60 }, (_, i) => ({
  t: now - (59 - i) * 5,
  bps: 1.2e7 + 5e6 * Math.sin(i / 6) ** 2 + 1.5e6 * Math.sin(i * 1.7),
}));
const api = {
  "/api/version": { version: "v0.7.0", commit: "e5ca697", date: "2026-12-08T19:00:00Z" },
  "/api/overview": {
    users_total: users.length, users_active: 6, users_with_quota: 6, users_at_quota: 1,
    bytes_used_month: 1907 * GB, nodes_total: 4, nodes_online: 3, rate_bps: 1.43e7, rate_series: series,
  },
  "/api/users": users,
  "/api/nodes": nodes,
  "/api/groups": groups,
  "/api/defaults": { group_id: "g-de", device_limit: 3 },
};

const types = { ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".woff2": "font/woff2", ".png": "image/png" };

(async () => {
  const browser = await chromium.launch();
  const shoot = async (scheme, route, file, height = 760) => {
    const page = await browser.newPage({ viewport: { width: 1280, height }, deviceScaleFactor: 2, colorScheme: scheme });
    await page.route("http://panel.example.net/**", (r) => {
      const { pathname } = new URL(r.request().url());
      if (pathname in api) return r.fulfill({ json: api[pathname] });
      if (pathname.startsWith("/api/")) return r.fulfill({ json: [] });
      const file = path.join(dist, pathname);
      if (pathname !== "/" && fs.existsSync(file) && fs.statSync(file).isFile()) {
        return r.fulfill({ body: fs.readFileSync(file), contentType: types[path.extname(file)] || "application/octet-stream" });
      }
      return r.fulfill({ body: fs.readFileSync(path.join(dist, "index.html")), contentType: "text/html" });
    });
    await page.goto(`http://panel.example.net${route}`);
    await page.waitForTimeout(1500);
    await page.screenshot({ path: path.join(out, file), animations: "disabled" });
    await page.close();
  };
  await shoot("dark", "/users", "panel-users-dark.png");
  await shoot("light", "/users", "panel-users-light.png");
  await shoot("dark", "/nodes", "panel-nodes-dark.png", 470);
  await shoot("dark", "/groups", "panel-groups-dark.png", 470);
  await browser.close();
})();
