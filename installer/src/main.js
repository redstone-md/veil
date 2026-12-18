// Veil Installer — pixel-ported from /design/sections/installer.jsx
//
// Layout:
//   - Custom titlebar with optional wizard step indicator (when in a deploy flow).
//   - Sidebar: Deploy entries + Settings.
//   - First run: full-bleed Welcome chooser (VPS / Edge / Docker compose).
//   - Deploy flows render with shared wizard chrome (header eyebrow + step nav).
//
// The SSH flow runs the real install through the Rust host (ssh_install),
// so it needs the desktop app; in a plain browser (`npm run dev`) it says
// so instead. Users are managed on the server or in the Veil panel, not
// here: the wizard can run a panel on the server (with_panel).

import { Channel, invoke, isTauri } from "@tauri-apps/api/core";
import { getCurrentWindow } from "@tauri-apps/api/window";

import { state, subscribeAll } from "./store.js";

// Without the Tauri host there is no window to drive and no Rust commands.
const desktop = isTauri();
const appWindow = desktop ? getCurrentWindow() : null;

const root = document.getElementById("app");

// ── Boot ─────────────────────────────────────────────────
// Render once + subscribe for the lifetime of the app. Subsequent
// store changes are coalesced into a single RAF render.
function boot() {
  subscribeAll(() => scheduleRender());
  render();
}

// ── Wizard step lookup ──────────────────────────────────
const WIZ_STEPS = {
  "deploy-ssh":          { step: 2, total: 5, label: "SSH" },
  "deploy-ssh-config":   { step: 3, total: 5, label: "Config" },
  "deploy-ssh-progress": { step: 4, total: 5, label: "Installing" },
  "deploy-ssh-done":     { step: 5, total: 5, label: "Done" },
  "deploy-edge":         { step: 3, total: 5, label: "Edge" },
  "deploy-edge-progress":{ step: 4, total: 5, label: "Deploying" },
  "deploy-edge-done":    { step: 5, total: 5, label: "Done" },
};

// ── Render shell (mount-once + swap-only-main) ───────────
//
// The titlebar + sidebar persist for the life of the app; only the
// main pane is rebuilt on view changes. Welcome is special-cased
// (no sidebar) and gets its own remount path.

const mounted = {
  titlebar: null, shell: null, sidebar: null, main: null,
  toast: null, shellMode: null,
};

let _renderQueued = false;
function scheduleRender() {
  if (_renderQueued) return;
  _renderQueued = true;
  requestAnimationFrame(() => { _renderQueued = false; render(); });
}

function render() {
  // Welcome is a full-bleed mode (no sidebar). Detect mode change.
  const mode = state.view === "welcome" ? "welcome" : "default";

  if (mode !== mounted.shellMode) {
    if (mounted.titlebar) mounted.titlebar.remove();
    if (mounted.shell)    mounted.shell.remove();
    mounted.titlebar = renderTitlebar();
    mounted.shell    = el("div", { class: "shell" });
    if (mode === "welcome") {
      mounted.sidebar = null;
      mounted.main    = el("div", { class: "main", style: "padding:0" });
      mounted.shell.append(mounted.main);
    } else {
      mounted.sidebar = renderSidebar();
      mounted.main    = el("div", { class: "main" });
      mounted.shell.append(mounted.sidebar, mounted.main);
    }
    root.append(mounted.titlebar, mounted.shell);
    mounted.shellMode = mode;
  } else {
    // Same shell — replace titlebar + sidebar in place (cheap), wipe main.
    const newTb = renderTitlebar();
    mounted.titlebar.replaceWith(newTb);
    mounted.titlebar = newTb;
    if (mounted.sidebar) {
      const newSb = renderSidebar();
      mounted.sidebar.replaceWith(newSb);
      mounted.sidebar = newSb;
    }
    mounted.main.innerHTML = "";
  }

  switch (state.view) {
    case "welcome":              renderWelcome(mounted.main); break;
    case "deploy-pick":          renderDeployPick(mounted.main); break;
    case "deploy-ssh":           renderDeploySSH(mounted.main); break;
    case "deploy-ssh-config":    renderDeploySSHConfig(mounted.main); break;
    case "deploy-ssh-progress":  renderDeploySSHProgress(mounted.main); break;
    case "deploy-ssh-done":      renderDeploySSHDone(mounted.main); break;
    case "deploy-edge":          renderDeployEdge(mounted.main); break;
    case "deploy-edge-progress": renderDeployEdgeProgress(mounted.main); break;
    case "deploy-edge-done":     renderDeployEdgeDone(mounted.main); break;
    case "deploy-compose":       renderDeployCompose(mounted.main); break;
    case "settings":             renderSettings(mounted.main); break;
    default:                     renderDeployPick(mounted.main);
  }

  // Overlay
  if (mounted.toast) { mounted.toast.remove(); mounted.toast = null; }
  if (state.toast) { mounted.toast = toastEl(state.toast); root.append(mounted.toast); }
}

function renderTitlebar() {
  const drag = el("div", { class: "tb-drag", "data-tauri-drag-region": "" },
    el("div", { class: "tb-brand" },
      el("span", { class: "mark" }, veilMark(14)),
      el("span", {}, "Veil Installer"),
    ),
  );
  // Wizard step indicator (only when in a wizard flow)
  const wiz = WIZ_STEPS[state.view];
  if (wiz) {
    const ind = el("div", { class: "tb-step-indicator" });
    for (let i = 0; i < wiz.total; i++) {
      ind.append(el("div", { class: "seg" + (i < wiz.step ? " on" : "") }));
    }
    ind.append(el("span", { class: "label" }, `${wiz.step}/${wiz.total} · ${wiz.label}`));
    drag.append(ind);
  }
  if (!appWindow) return el("div", { class: "titlebar" }, drag);
  const ctrls = el("div", { class: "tb-ctrls" },
    el("button", { class: "tb-btn", title: "Minimize", onclick: () => appWindow.minimize() }, tbIcon("min")),
    el("button", { class: "tb-btn", title: "Maximize", onclick: () => appWindow.toggleMaximize() }, tbIcon("max")),
    el("button", { class: "tb-btn close", title: "Close", onclick: () => appWindow.close() }, tbIcon("close")),
  );
  return el("div", { class: "titlebar" }, drag, ctrls);
}

function renderSidebar() {
  const sb = el("div", { class: "sidebar" });

  sb.append(el("div", { class: "side-section" }, "Deploy"));
  sb.append(sideNav("deploy-pick", "All workflows", iconFor("zap")));
  sb.append(sideNav("deploy-ssh", "VPS via SSH", iconFor("server")));
  sb.append(sideNav("deploy-edge", "Edge function", iconFor("cloud")));
  sb.append(sideNav("deploy-compose", "Docker compose", iconFor("terminal")));

  sb.append(el("div", { class: "side-section" }, "App"));
  sb.append(sideNav("settings", "Settings", iconFor("settings")));

  sb.append(el("div", { class: "foot" },
    "v0.1.0-alpha.1",
    el("br"),
    "github.com/redstone-md/veil",
  ));
  return sb;
}

function sideNav(view, label, ic) {
  return el("button", {
    class: "side-item" + (state.view === view ? " active" : ""),
    onclick: () => { state.view = view; render(); },
  },
    el("span", { class: "icon" }, ic),
    el("div", { class: "label" }, label),
  );
}

// ── Welcome (first-run / pick deployment target) ─────────
function renderWelcome(host) {
  const card = el("div", { class: "welcome" });
  // brand panel
  card.append(el("div", { class: "brand" },
    veilMark(36),
    el("div", null,
      el("h1", null, "Set up your", el("br"), "Veil server"),
      el("div", { class: "desc", style: "margin-top:8px" },
        "A 5-minute wizard to deploy a censorship-resistant VPN you fully own. ",
        "No accounts, no telemetry, fully self-hosted."),
    ),
    el("div", { class: "spacer" }),
    el("div", { class: "foot" },
      "Pre-alpha", el("br"),
      "github.com/redstone-md/veil",
    ),
  ));

  // right side
  const right = el("div", { class: "right" });
  right.append(
    el("div", { class: "eyebrow" }, "STEP 1"),
    el("div", { class: "h2", style: "margin-top:4px" }, "Pick a deployment target"),
    el("div", { class: "subtitle" }, "Where should the Veil server run?"),
  );

  const options = [
    {
      key: "ssh", icon: "server",
      title: "VPS via SSH",
      tags: ["Recommended", "Reality + WSS + QUIC", "~3 min"],
      desc: "Push a binary onto a Linux box, write a systemd unit, start the service. Full control, full bandwidth.",
      onclick: () => { state.view = "deploy-ssh"; render(); },
    },
    {
      key: "edge", icon: "cloud",
      title: "Edge function",
      tags: ["Deno · Fly", "MASQUE", "~2 min"],
      desc: "Deploy to Deno Deploy or Fly.io. No server to maintain. MASQUE transport only.",
      onclick: () => { state.view = "deploy-edge"; render(); },
    },
    {
      key: "compose", icon: "terminal",
      title: "Docker compose",
      tags: ["Any host"],
      desc: "Generate a compose.yaml and run Veil on any host that has Docker.",
      onclick: () => { state.view = "deploy-compose"; render(); },
    },
  ];
  let selectedKey = "ssh";

  const grid = el("div", { style: "display:flex; flex-direction:column; gap:10px; margin-top:14px" });
  options.forEach((o) => {
    const ch = el("button", {
      class: "choice" + (o.key === selectedKey ? " selected" : ""),
      onclick: () => { selectedKey = o.key; renderWelcome(host); },
      ondblclick: o.onclick,
    },
      el("div", { class: "ico" }, iconFor(o.icon, 20)),
      el("div", { style: "flex:1; min-width:0" },
        el("div", { class: "name" },
          el("span", null, o.title),
          ...o.tags.map((t) => el("span", { class: "tag" }, t)),
        ),
        el("div", { class: "body" }, o.desc),
      ),
      el("div", { class: "radio" }, o.key === selectedKey ? checkSvg(11) : null),
    );
    grid.append(ch);
  });
  right.append(grid);

  right.append(el("div", { class: "spacer" }));
  right.append(el("div", { class: "row right" },
    el("button", { class: "btn primary lg", onclick: () => options.find(o => o.key === selectedKey).onclick() },
      "Continue", chevronSvg(12),
    ),
  ));

  card.append(right);
  host.innerHTML = "";
  host.append(card);
}

// ── Deploy index (sidebar entry point) ───────────────────
function renderDeployPick(host) {
  host.append(
    el("h1", { class: "h1" }, "Deploy a server"),
    el("p", { class: "subtitle" }, "Pick the workflow that matches where you want Veil to live."),
    el("div", { class: "choicegrid", style: "margin-top:6px" },
      choiceCard("server", "VPS via SSH",      "Push veil + systemd unit + start", () => { state.view = "deploy-ssh"; render(); }, ["Recommended"]),
      choiceCard("cloud",  "Edge function",    "Deno Deploy / Fly.io worker bundle", () => { state.view = "deploy-edge"; render(); }, []),
      choiceCard("terminal","Docker compose",  "Generate compose.yaml for any host", () => { state.view = "deploy-compose"; render(); }, []),
    ),
  );
}

function choiceCard(icon, name, body, onclick, tags) {
  return el("button", { class: "choice", onclick },
    el("div", { class: "ico" }, iconFor(icon, 20)),
    el("div", { style: "flex:1" },
      el("div", { class: "name" },
        el("span", null, name),
        ...(tags || []).map((t) => el("span", { class: "tag" }, t)),
      ),
      el("div", { class: "body" }, body),
    ),
  );
}

// ── Compose flow ─────────────────────────────────────────
function renderDeployCompose(host) {
  host.append(
    el("div", { class: "eyebrow" }, "DOCKER COMPOSE"),
    el("h1", { class: "h1", style: "margin-top:4px" }, "Generate a compose.yaml"),
    el("p", { class: "subtitle" }, "Save the file and ", el("code", null, "docker compose up -d"), " on any host with Docker."),
    el("div", { class: "card" },
      el("label", { class: "field-label", for: "compose" }, "compose.yaml"),
      el("textarea", { id: "compose", spellcheck: "false",
        oninput: (ev) => { state.deploy.composeYaml = ev.target.value; },
      }),
      el("div", { class: "row right" },
        el("button", { class: "btn", onclick: () => { state.deploy.composeYaml = defaultComposeYaml(); render(); } }, "Reset"),
        el("button", { class: "btn primary", onclick: saveCompose }, iconFor("download", 12), "Save…"),
      ),
    ),
  );
  setTimeout(() => {
    const ta = document.getElementById("compose");
    if (ta) ta.value = state.deploy.composeYaml;
  }, 0);
}

async function saveCompose() {
  try { await invoke("save_compose", { content: state.deploy.composeYaml }); toast("Saved.", "success"); }
  catch (e) { toast("Save failed: " + e, "error"); }
}

// ── SSH wizard: connect ──────────────────────────────────
function renderDeploySSH(host) {
  const ssh = state.deploy.ssh;
  host.append(
    el("div", { class: "eyebrow" }, "STEP 2 · SSH"),
    el("h1", { class: "h1", style: "margin-top:4px" }, "Connect to your VPS"),
    el("p", { class: "subtitle" }, "Veil will probe the host, detect the architecture, and install systemd-managed."),
  );

  if (!desktop) {
    host.append(el("div", { class: "card tight" },
      el("p", { class: "subtitle" },
        "The SSH install runs from the desktop app: start it with ", el("code", null, "npm run tauri:dev"),
        " or install it from the releases page."),
    ));
  }

  host.append(el("div", { class: "card" },
    el("div", { class: "row gap-12" },
      sshField("host", "Host", ssh.host, "vps.example.com", false, "flex:2"),
      sshField("port", "Port", ssh.port, "22"),
    ),
    el("div", { class: "row gap-12" },
      sshField("user", "User", ssh.user, "root"),
      sshField("password", "Password", ssh.password, "••••••", true),
    ),
    el("div", { class: "row right" },
      el("button", { class: "btn", disabled: ssh.busy || !desktop, onclick: sshProbe }, ssh.busy ? "Probing…" : "Probe"),
    ),
  ));

  if (ssh.pendingKey) {
    const k = ssh.pendingKey;
    const changed = ssh.hostKey?.host === k.host && ssh.hostKey?.port === k.port;
    host.append(el("div", { class: "card" },
      el("div", { class: "cardtitle" }, changed ? "The host key changed" : "Confirm the host key"),
      el("div", { class: "kv" }, kvRow("Type", k.algorithm), kvRow("Fingerprint", k.fingerprint)),
      el("p", { class: "subtitle" },
        "Compare it with what ", el("code", null, 'for f in /etc/ssh/ssh_host_*_key.pub; do ssh-keygen -lf "$f"; done'),
        " lists on the server for its type. Trust it only if it matches: another key means someone may be intercepting the connection."),
      el("div", { class: "row right" },
        el("button", { class: "btn ghost", onclick: () => { ssh.pendingKey = null; render(); } }, "Cancel"),
        el("button", { class: "btn primary", onclick: trustHostKey }, "Trust and probe"),
      ),
    ));
  }

  if (ssh.probe) {
    host.append(el("div", { class: "card flush" },
      el("div", { class: "cardhead" },
        el("span", null, "Probe results"),
        el("span", { class: "meta" }, ssh.hostKey.fingerprint),
        el("span", { class: "pill ok" }, checkSvg(11), "ready"),
      ),
      el("pre", { class: "log", style: "border:0; border-radius:0 0 var(--radius) var(--radius)" }, ssh.probe.stdout),
    ));
  }

  host.append(el("div", { class: "row between" },
    el("button", { class: "btn ghost", onclick: () => { state.view = "welcome"; render(); } }, "← Back"),
    el("button", { class: "btn primary", disabled: !ssh.probe, onclick: () => { state.view = "deploy-ssh-config"; render(); } },
      "Continue", chevronSvg(12)),
  ));
}

function sshField(key, label, value, placeholder, secret = false, extraStyle = "") {
  const wrap = el("div", { class: "field", style: extraStyle });
  wrap.append(el("label", { class: "field-label" }, label));
  wrap.append(el("input", {
    type: secret ? "password" : "text",
    placeholder, value: value || "",
    oninput: (ev) => { state.deploy.ssh[key] = ev.target.value; },
  }));
  return wrap;
}

// Host, port, user and password from the form. Throws, naming the field to
// fix, when it is incomplete.
function sshLogin(ssh) {
  const host = ssh.host.trim();
  const username = ssh.user.trim();
  const port = Number(ssh.port);
  if (!host) throw new Error("Host required.");
  if (!Number.isInteger(port) || port < 1 || port > 65535) throw new Error("Port must be a number from 1 to 65535.");
  if (!username) throw new Error("User required.");
  if (!ssh.password) throw new Error("Password required.");
  return { host, port, username, password: ssh.password };
}

// The SshTarget ssh_probe and ssh_install take: the login plus the host key
// the operator confirmed for that host and port, the only key the Rust host
// then accepts.
function sshTarget(ssh) {
  const login = sshLogin(ssh);
  const key = ssh.hostKey;
  if (key?.host !== login.host || key?.port !== login.port) throw new Error("Confirm the server's host key first.");
  return { ...login, host_key: key.fingerprint };
}

// Trust on first use: read the host key without signing in, and unless it is
// the one confirmed for this host and port, ask the operator to confirm it.
// Only then sign in and probe.
async function sshProbe() {
  const ssh = state.deploy.ssh;
  let login;
  try { login = sshLogin(ssh); } catch (e) { toast(e.message, "error"); return; }
  ssh.busy = true; ssh.probe = null; ssh.pendingKey = null; render();
  try {
    const seen = { host: login.host, port: login.port, ...await invoke("ssh_host_key", { host: login.host, port: login.port }) };
    const k = ssh.hostKey;
    if (k?.host !== seen.host || k?.port !== seen.port || k?.fingerprint !== seen.fingerprint) {
      ssh.pendingKey = seen;
      return;
    }
    const probe = await invoke("ssh_probe", { target: sshTarget(ssh) });
    if (probe.status !== 0) throw new Error(probe.stderr.trim() || `exit status ${probe.status}`);
    ssh.probe = probe;
    toast("Probe ok.", "success");
  } catch (e) {
    toast("Probe failed: " + (e.message ?? e), "error");
  } finally {
    ssh.busy = false; render();
  }
}

function trustHostKey() {
  const ssh = state.deploy.ssh;
  ssh.hostKey = ssh.pendingKey;
  ssh.pendingKey = null;
  sshProbe();
}

// ── SSH wizard: config ───────────────────────────────────
function renderDeploySSHConfig(host) {
  const ssh = state.deploy.ssh;
  host.append(
    el("div", { class: "eyebrow" }, "STEP 3 · CONFIG"),
    el("h1", { class: "h1", style: "margin-top:4px" }, "Server configuration"),
    el("p", { class: "subtitle" }, "Defaults are sane. Adjust only if your host has port restrictions."),
  );

  host.append(el("div", { class: "card" },
    el("div", { class: "row gap-12" },
      configField("domain",      "Domain (optional)",              ssh.domain,      "vpn.example.net", false, "flex:2"),
      configField("admin_email", "Let's Encrypt email (optional)", ssh.admin_email, "ops@example.net"),
    ),
    el("div", { style: "font-size:11px;color:var(--textMute);margin-top:2px" },
      "With both, WSS gets a Let's Encrypt certificate; port 80 must be open."),
  ));

  // Transports. Ports follow server_config::listeners in the Rust host: WSS leaves
  // TCP 443 to Reality when both are on.
  host.append(el("div", { class: "eyebrow" }, "TRANSPORTS"));
  const tg = el("div", { style: "display:grid;grid-template-columns:1fr 1fr;gap:10px" });
  const ts = [
    { key: "reality", name: "TLS-Reality", port: "443", sub: "Splice probes to a real origin" },
    { key: "quic",    name: "QUIC",        port: "443/udp", sub: "Masquerades as HTTP/3" },
    { key: "wss",     name: "WSS",         port: ssh.transports.reality ? "2053" : "443", sub: "WebSocket over TLS, path /ws" },
  ];
  ts.forEach((t) => {
    const on = ssh.transports[t.key];
    tg.append(el("div", { style: `padding:11px 13px;border-radius:9px;background:var(--surface);border:1px solid ${on?'rgba(124,92,255,0.4)':'var(--border)'};display:flex;align-items:center;gap:10px` },
      el("div", { style: "flex:1;min-width:0" },
        el("div", { style: "display:flex;align-items:center;gap:6px" },
          el("span", { style: "font-size:12.5px;font-weight:600" }, t.name),
          el("span", { class: "tag" }, t.port),
        ),
        el("div", { style: "font-size:11px;color:var(--textDim);font-family:var(--fontMono);margin-top:2px" }, t.sub),
      ),
      el("div", {
        class: "toggle" + (on ? " on" : ""),
        onclick: () => { ssh.transports[t.key] = !on; render(); },
      }),
    ));
  });
  host.append(tg);

  host.append(el("div", { class: "eyebrow", style: "margin-top:6px" }, "USERS"));
  host.append(el("div", { class: "card tight", style: "display:flex;align-items:center;gap:10px" },
    el("div", { style: "flex:1;min-width:0" },
      el("div", { style: "font-size:12.5px;font-weight:600" }, "Run the panel on this server"),
      el("div", { style: "font-size:11px;color:var(--textDim);margin-top:2px" },
        "Manage users in a web console instead of with veil user. More servers can join it later."),
    ),
    el("div", {
      class: "toggle" + (ssh.with_panel ? " on" : ""),
      onclick: () => { ssh.with_panel = !ssh.with_panel; render(); },
    }),
  ));

  host.append(el("div", { class: "eyebrow", style: "margin-top:6px" }, "REALITY DECOY ORIGIN"));
  host.append(el("div", { class: "card tight" },
    configField("decoy", "Splice target", ssh.decoy, "www.microsoft.com:443"),
    el("div", { style: "font-size:11px;color:var(--textMute);margin-top:2px" }, "Probes without a valid auth tag get a real TLS response from this host."),
  ));

  host.append(el("div", { class: "row between" },
    el("button", { class: "btn ghost", onclick: () => { state.view = "deploy-ssh"; render(); } }, "← Back"),
    el("button", { class: "btn primary", disabled: !desktop, onclick: sshInstall }, "Install", chevronSvg(12)),
  ));
}

function configField(key, label, value, placeholder, mono = true, style = "") {
  const wrap = el("div", { class: "field", style });
  wrap.append(el("label", { class: "field-label" }, label));
  wrap.append(el("input", {
    type: "text", placeholder, value: value || "",
    style: mono ? "font-family:var(--fontMono)" : null,
    oninput: (ev) => { state.deploy.ssh[key] = ev.target.value; },
  }));
  return wrap;
}

// ── SSH wizard: progress (split: steps left, terminal right) ──
function renderDeploySSHProgress(host) {
  const run = state.deploy.ssh.install;
  host.append(
    el("div", { class: "eyebrow" }, "STEP 4 · INSTALLING"),
    el("h1", { class: "h1", style: "margin-top:4px" }, run.status === "failed" ? "The install stopped" : "Bringing up Veil"),
    el("p", { class: "subtitle" }, run.status === "failed"
      ? "Fix what the failed step reports, then retry. Steps that already ran are safe to repeat."
      : "Don't close the window."),
  );

  const grid = el("div", { style: "display:grid;grid-template-columns:1fr 1.4fr;gap:14px" });
  const stepsCard = el("div", { class: "card" });
  stepsCard.append(el("div", { class: "cardtitle" }, "Steps"));
  const list = el("div", { class: "progress-list" });
  run.steps.forEach((st) => {
    list.append(el("div", { class: "progress-step " + st.s },
      el("div", { class: "indicator" }, st.s === "done" ? checkSvg(10) : null),
      el("span", null, st.label),
    ));
  });
  stepsCard.append(list);
  grid.append(stepsCard);

  // Each step's label, then its detail or error.
  const term = el("div", { class: "term" });
  term.append(el("div", { class: "head" },
    run.status === "running" ? el("span", { class: "pulse" }) : null,
    el("span", null, "ssh ", run.login),
  ));
  run.steps.forEach((st) => {
    term.append(el("div", { class: "line cmd" }, "$ " + st.label));
    if (st.detail) term.append(el("div", { class: st.s === "failed" ? "line err" : "line" }, st.detail));
  });
  if (run.status === "failed" && !run.steps.some((st) => st.s === "failed")) {
    term.append(el("div", { class: "line err" }, run.error));
  }
  if (run.status === "running") term.append(el("span", { class: "caret" }, "▌"));
  grid.append(term);
  host.append(grid);

  const busy = run.status === "running";
  host.append(el("div", { class: "row between" },
    el("button", { class: "btn ghost", disabled: busy, onclick: () => { state.view = "deploy-ssh-config"; render(); } }, "← Back"),
    run.status === "failed"
      ? el("button", { class: "btn primary", onclick: sshInstall }, "Retry")
      : el("button", { class: "btn primary", disabled: busy, onclick: () => { state.view = "deploy-ssh-done"; render(); } },
        "Continue", chevronSvg(12)),
  ));
}

// Runs ssh_install and mirrors the steps it streams into ssh.install for the
// progress screen: {label, s: "active" | "done" | "failed", detail}.
async function sshInstall() {
  const ssh = state.deploy.ssh;
  if (ssh.install?.status === "running") { state.view = "deploy-ssh-progress"; render(); return; }
  let target;
  // Without a confirmed host key, go back and probe, which asks for one.
  try { target = sshTarget(ssh); } catch { state.view = "deploy-ssh"; sshProbe(); return; }

  const run = { status: "running", login: `${target.username}@${target.host}`, steps: [], report: null, error: null };
  ssh.install = run;
  state.view = "deploy-ssh-progress";
  render();

  const onEvent = new Channel();
  onEvent.onmessage = ({ event, data }) => {
    const current = run.steps[run.steps.length - 1];
    if (event === "started") run.steps.push({ label: data.label, s: "active", detail: "" });
    else if (event === "done") Object.assign(current, { s: "done", detail: data.detail });
    else if (event === "failed") Object.assign(current, { s: "failed", detail: data.error });
    scheduleRender();
  };
  const plan = {
    target,
    server: {
      domain: ssh.domain.trim(),
      acme_email: ssh.admin_email.trim(),
      reality_target: ssh.decoy.trim(),
      ...ssh.transports,
    },
    with_panel: ssh.with_panel,
  };
  try {
    run.report = await invoke("ssh_install", { plan, onEvent });
    run.status = "done";
  } catch (e) {
    run.status = "failed";
    run.error = String(e);
  }
  render();
}

// ── Done screens ─────────────────────────────────────────
// What ssh_install reported: the host clients reach, the release, the
// listeners and how to add the first users.
function renderDeploySSHDone(host) {
  const { report } = state.deploy.ssh.install;

  host.append(
    el("div", { class: "success-pill" }, checkSvg(12), "INSTALLED"),
    el("h1", { class: "h1", style: "margin-top:12px" }, "Your server is live."),
    el("p", { class: "subtitle" },
      "veil ", el("code", null, report.release), " is running on ", el("code", null, report.public_host), "."),
    el("div", { class: "card" },
      el("div", { class: "kv" },
        kvRow("Host", report.public_host),
        ...report.listeners.map((l) => kvRow(l.transport, `${l.proto}/${l.port}`)),
      ),
    ),
    el("div", { class: "eyebrow", style: "margin-top:6px" }, "USERS"),
    el("div", { class: "card flush" },
      el("pre", { class: "log", style: "border:0; border-radius:var(--radius)" }, report.users_help),
    ),
    el("div", { class: "row right", style: "margin-top:6px" },
      el("button", { class: "btn primary", onclick: () => { state.view = "deploy-pick"; render(); } }, "Done"),
    ),
  );
}

function renderDeployEdgeDone(host) {
  host.append(
    el("div", { class: "success-pill" }, checkSvg(12), "INSTALLED"),
    el("h1", { class: "h1", style: "margin-top:12px" }, "Your server is live."),
    el("p", { class: "subtitle" },
      el("code", null, state.deploy.edge.app_name + ".deno.dev"),
      " is now reachable as a MASQUE edge worker."),
    el("div", { class: "row right", style: "margin-top:6px" },
      el("button", { class: "btn primary", onclick: () => { state.view = "deploy-pick"; render(); } }, "Done"),
    ),
  );
}

// ── Edge wizard ──────────────────────────────────────────
function renderDeployEdge(host) {
  const e = state.deploy.edge;
  host.append(
    el("div", { class: "eyebrow" }, "STEP 3 · EDGE"),
    el("h1", { class: "h1", style: "margin-top:4px" }, "Edge function deployment"),
    el("p", { class: "subtitle" }, "The bundle is generated locally. Token stays in process memory only."),
  );

  // Provider chooser
  const providers = [
    { key: "deno", glyph: "🦕", title: "Deno Deploy", sub: "Free tier · 100k req/day · 35 regions" },
    { key: "fly",  glyph: "◬",  title: "Fly.io Machines", sub: "Pay-as-you-go · global anycast · debuggable" },
  ];
  const grid = el("div", { style: "display:grid;grid-template-columns:1fr 1fr;gap:10px" });
  providers.forEach((p) => {
    grid.append(el("button", {
      class: "choice" + (e.provider === p.key ? " selected" : ""),
      style: "padding:14px",
      onclick: () => { state.deploy.edge.provider = p.key; render(); },
    },
      el("div", { class: "ico", style: "font-size:18px" }, p.glyph),
      el("div", { style: "flex:1;min-width:0" },
        el("div", { class: "name" }, p.title),
        el("div", { class: "body" }, p.sub),
      ),
    ));
  });
  host.append(grid);

  host.append(el("div", { class: "card" },
    el("div", { class: "row gap-12" },
      edgeField("app_name",    "App / project name", e.app_name,    "veil-edge-prod", "flex:2"),
      edgeField("origin_host", "Origin host",        e.origin_host, "vps.example.com:443"),
    ),
    el("div", { class: "row gap-12" },
      edgeField("origin_port", "Origin port", e.origin_port, "443"),
      edgeField("path",        "Path",        e.path,        "/ws"),
    ),
  ));

  if (e.files) {
    const items = Object.keys(e.files).map((name) => `${name} (${e.files[name].length} bytes)`).join("\n");
    host.append(el("div", { class: "card flush" },
      el("div", { class: "cardhead" }, el("span", null, "Generated bundle"), el("span", { class: "meta" }, `${Object.keys(e.files).length} files`)),
      el("pre", { class: "log", style: "border:0; border-radius:0 0 var(--radius) var(--radius)" }, items),
    ));
  }

  host.append(el("div", { class: "row between" },
    el("button", { class: "btn ghost", onclick: () => { state.view = "welcome"; render(); } }, "← Back"),
    el("div", { class: "row" },
      el("button", { class: "btn", onclick: edgeGenerate }, "Generate bundle"),
      el("button", { class: "btn", onclick: edgeSave, disabled: !e.files }, iconFor("download", 12), "Save to folder…"),
      el("button", { class: "btn primary", disabled: !e.files, onclick: () => { state.view = "deploy-edge-progress"; render(); edgeDeploy(); } },
        "Deploy now", iconFor("cloud", 12)),
    ),
  ));
}

function edgeField(key, label, value, placeholder, style) {
  const wrap = el("div", { class: "field", style });
  wrap.append(el("label", { class: "field-label" }, label));
  wrap.append(el("input", {
    type: "text", value, placeholder,
    style: "font-family:var(--fontMono)",
    oninput: (ev) => { state.deploy.edge[key] = ev.target.value; },
  }));
  return wrap;
}

async function edgeGenerate() {
  const e = state.deploy.edge;
  try {
    state.deploy.edge.files = await invoke("edge_generate", {
      params: {
        provider: e.provider,
        origin_host: e.origin_host,
        origin_port: parseInt(e.origin_port, 10) || 443,
        path: e.path,
        app_name: e.app_name,
      },
    });
    toast("Bundle generated.", "success");
  } catch (err) { toast("Generate failed: " + err, "error"); }
  render();
}

async function edgeSave() {
  try {
    const dir = await invoke("edge_save", { files: state.deploy.edge.files });
    if (dir) toast("Saved to " + dir, "success");
  } catch (err) { toast("Save failed: " + err, "error"); }
}

async function edgeDeploy() {
  toast("Direct deploy needs a paste-in PAT — left as scaffolding for v0.", "info");
}

function renderDeployEdgeProgress(host) {
  host.append(
    el("div", { class: "eyebrow" }, "STEP 4 · DEPLOYING"),
    el("h1", { class: "h1", style: "margin-top:4px" }, "Pushing to provider"),
  );
  host.append(el("div", { class: "card" },
    el("div", { class: "term" },
      el("div", { class: "head" }, el("span", { class: "pulse" }), "deploy log"),
      el("div", { class: "line cmd" }, "POST /v1/projects → 201 created (preview)"),
      el("div", { class: "line cmd" }, "POST /v1/deployments → 202 accepted"),
      el("div", { class: "line ok" },  "OK · bundle uploaded (4 files, 18.2 KB)"),
      el("span", { class: "caret" }, "▌"),
    ),
  ));
  host.append(el("div", { class: "row between" },
    el("button", { class: "btn ghost", onclick: () => { state.view = "deploy-edge"; render(); } }, "← Back"),
    el("button", { class: "btn primary", onclick: () => { state.view = "deploy-edge-done"; render(); } }, "Continue", chevronSvg(12)),
  ));
}

// ── Settings ─────────────────────────────────────────────
function renderSettings(host) {
  host.append(
    el("h1", { class: "h1" }, "Settings"),
    el("p", { class: "subtitle" }, "About this installer."),
    el("div", { class: "card" },
      el("div", { class: "cardtitle" }, "Veil Installer"),
      el("p", { class: "subtitle" }, "Deploys Veil servers. Manage users in the Veil panel."),
      el("div", { class: "kv", style: "margin-top:8px" },
        kvRow("Version", "v0.1.0-alpha.1"),
        kvRow("Source",  el("a", { href: "https://github.com/redstone-md/veil", target: "_blank" }, "github.com/redstone-md/veil")),
      ),
    ),
  );
}

// ── Toast ────────────────────────────────────────────────
function toast(text, kind = "info") {
  state.toast = { text, kind };
  render();
  setTimeout(() => { if (state.toast?.text === text) { state.toast = null; render(); } }, 3500);
}
function toastEl(t) { return el("div", { class: "toast " + t.kind }, t.text); }

function defaultComposeYaml() {
  return `version: "3.9"
services:
  veil:
    image: ghcr.io/redstone-md/veil:latest
    restart: unless-stopped
    network_mode: host
    volumes:
      - veil-state:/var/lib/veil
      - ./server.yaml:/etc/veil/server.yaml:ro
volumes:
  veil-state: {}
`;
}

// ── DOM + SVG primitives ─────────────────────────────────
function el(tag, props = {}, ...children) {
  const e = document.createElement(tag);
  if (props) for (const [k, v] of Object.entries(props)) {
    if (v === false || v === null || v === undefined) continue;
    if (k === "class") e.className = v;
    else if (k.startsWith("on")) e.addEventListener(k.slice(2).toLowerCase(), v);
    else if (v === true) e.setAttribute(k, "");
    else e.setAttribute(k, v);
  }
  for (const c of children) {
    if (c == null || c === false) continue;
    if (Array.isArray(c)) for (const cc of c) e.append(typeof cc === "string" ? document.createTextNode(cc) : cc);
    else e.append(typeof c === "string" ? document.createTextNode(c) : c);
  }
  return e;
}
function kvRow(k, v) { return [el("div", { class: "k" }, k), el("div", { class: "v" }, v ?? "—")]; }
function tbIcon(kind) {
  const wrap = document.createElement("span");
  wrap.style.display = "inline-flex";
  const svgs = {
    min:   `<svg viewBox="0 0 12 12" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.2"><line x1="2.5" y1="6" x2="9.5" y2="6"/></svg>`,
    max:   `<svg viewBox="0 0 12 12" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.2"><rect x="2.5" y="2.5" width="7" height="7" rx="0.5"/></svg>`,
    close: `<svg viewBox="0 0 12 12" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.2"><line x1="3" y1="3" x2="9" y2="9"/><line x1="9" y1="3" x2="3" y2="9"/></svg>`,
  };
  wrap.innerHTML = svgs[kind] || "";
  return wrap;
}
function svgFromString(s) { const t = document.createElement("template"); t.innerHTML = s.trim(); return t.content.firstChild; }

function veilMark(size = 18) {
  return svgFromString(`<svg width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" style="display:inline-flex">
    <path d="M3 4 L12 21 L21 4" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/>
    <path d="M6 4 L12 16.5 L18 4" stroke="#7C5CFF" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" opacity="0.85"/>
    <path d="M9 4 L12 12 L15 4" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" opacity="0.4"/>
  </svg>`);
}
function checkSvg(s) { return svgFromString(`<svg width="${s}" height="${s}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12 L 10 17 L 19 7"/></svg>`); }
function chevronSvg(s) { return svgFromString(`<svg width="${s}" height="${s}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M9 6 L 15 12 L 9 18"/></svg>`); }

const ICONS = {
  zap:      `<path d="M13 3 L4 14 H 12 L 11 21 L 20 10 H 12 Z"/>`,
  shield:   `<path d="M12 3 L4 6 V12 C4 16.5 7.5 20 12 21 C16.5 20 20 16.5 20 12 V6 Z"/>`,
  terminal: `<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M7 9 L 10 12 L 7 15 M12 15 H 16"/>`,
  settings: `<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 0 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 0 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 0 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 0 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 0 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 0 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 0 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 0 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/>`,
  download: `<path d="M12 4 V 16 M5 10 L 12 16 L 19 10 M4 20 H 20"/>`,
  cloud:    `<path d="M7 18 H 17 A 4 4 0 0 0 17.5 10 A 6 6 0 0 0 5.5 11 A 4 4 0 0 0 7 18 Z"/>`,
  server:   `<rect x="3" y="4" width="18" height="7" rx="1.5"/><rect x="3" y="13" width="18" height="7" rx="1.5"/><circle cx="7" cy="7.5" r="0.6" fill="currentColor"/><circle cx="7" cy="16.5" r="0.6" fill="currentColor"/>`,
};
function iconFor(name, s = 14) {
  const body = ICONS[name] || ICONS.shield;
  return svgFromString(`<svg width="${s}" height="${s}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" style="display:inline-flex">${body}</svg>`);
}

// ── Boot ─────────────────────────────────────────────────
boot();
