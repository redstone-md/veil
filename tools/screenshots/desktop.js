// Renders the desktop client's web UI (clients/desktop, built with
// `npx vite build`) against a mocked Tauri runtime and saves
// screenshots for the README.
//
//   cd clients/desktop && npm install && npx vite build
//   python3 -m http.server 4173 --directory clients/desktop/dist &
//   node tools/screenshots/desktop.js docs/assets/screenshots
const { chromium } = require("playwright");
const path = require("path");
const fs = require("fs");

const out = process.argv[2] || "screenshots";
fs.mkdirSync(out, { recursive: true });
const mock = fs.readFileSync(path.join(__dirname, "tauri-mock.js"), "utf8");

(async () => {
  const browser = await chromium.launch();
  for (const scheme of ["dark", "light"]) {
    const page = await browser.newPage({ viewport: { width: 860, height: 600 }, deviceScaleFactor: 2, colorScheme: scheme });
    await page.addInitScript(mock);
    await page.goto("http://127.0.0.1:4173/");
    await page.waitForTimeout(600);

    // Connect, then stream ~3 s of traffic events.
    await page.evaluate(() => {
      window.__emit("veil-event", { type: 5, transport: "reality", remote: "203.0.113.24:443" });
      window.__emit("veil-event", { type: 1, transport: "reality", remote: "203.0.113.24:443" });
    });
    let rx = 0, tx = 0;
    for (let i = 0; i < 48; i++) {
      const t = i / 47;
      const mbps = 18 + 26 * Math.sin(t * 3.1) ** 2 + 6 * Math.sin(t * 17) + (i > 30 ? 10 : 0);
      rx += mbps * 1024 * 1024 * 0.07;
      tx += (1.2 + Math.abs(Math.sin(t * 9))) * 1024 * 1024 * 0.07;
      await page.evaluate(([rx, tx]) => window.__emit("veil-event", {
        type: 4, bytes_rx: Math.round(rx), bytes_tx: Math.round(tx),
        session: { connected: true, cipher: "aes-256-gcm", rtt_ms: 38.4, streams: 27, reconnects: 0, uptime_s: 754 },
      }), [rx + 3.2e9, tx + 2.1e8]);
      await page.waitForTimeout(70);
    }
    await page.waitForTimeout(300);
    await page.screenshot({ path: path.join(out, `desktop-home-${scheme}.png`) });

    for (const view of ["Profiles", "Settings"]) {
      await page.getByText(view, { exact: true }).first().click();
      await page.waitForTimeout(300);
      await page.screenshot({ path: path.join(out, `desktop-${view.toLowerCase()}-${scheme}.png`) });
    }
    await page.close();
  }
  await browser.close();
})();
