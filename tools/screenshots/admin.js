// Screenshots of the embedded admin web UI (`veil admin serve`).
//   node tools/screenshots/admin.js http://127.0.0.1:8099 admin <password> <outdir> [seconds]
// The optional wait lets the live throughput chart fill (run traffic
// through the server meanwhile).
const { chromium } = require("playwright");
const path = require("path");
(async () => {
  const [base, user, pass, out, wait] = process.argv.slice(2);
  const browser = await chromium.launch();
  const page = await browser.newPage({ viewport: { width: 1280, height: 760 }, deviceScaleFactor: 2, colorScheme: "dark" });
  await page.goto(base + "/");
  await page.fill("#u", user);
  await page.fill("#p", pass);
  await page.click("#loginForm button[type=submit], #loginForm button");
  await page.waitForTimeout(1000 * Number(wait || 1.2));
  await page.screenshot({ path: path.join(out, "admin-dashboard.png") });
  await page.getByText("Users", { exact: true }).first().click();
  await page.waitForTimeout(800);
  await page.screenshot({ path: path.join(out, "admin-users.png") });
  await browser.close();
})();
