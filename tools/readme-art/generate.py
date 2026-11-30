#!/usr/bin/env python3
# Veil VPN
# Copyright 2026 Veil VPN Project Contributors
#
# Licensed under the Apache License, Version 2.0 (the "License");
"""Generates the README infographics in docs/assets/*.svg.

Numbers come from docs/PERFORMANCE.md and docs/BRIDGES.md (measured
with tools/bench); edit DATA below and re-run:

    python3 tools/readme-art/generate.py

Every SVG carries its own light and dark theme (prefers-color-scheme),
so it follows GitHub's theme when embedded with <img>. Colours: the
validated categorical palette (blue / orange / aqua, CVD-safe in both
modes); text always uses text tokens, never series colours.
"""
from pathlib import Path
from xml.sax.saxutils import escape

OUT = Path(__file__).resolve().parents[2] / "docs" / "assets"

FONT = "-apple-system,BlinkMacSystemFont,'Segoe UI',Inter,Roboto,Helvetica,Arial,sans-serif"
MONO = "ui-monospace,SFMono-Regular,'JetBrains Mono',Menlo,Consolas,monospace"

THEME = f"""
<style>
  .surface {{ fill:#ffffff; }}
  .card    {{ fill:#f6f8fa; }}
  .stroke  {{ stroke:#d0d7de; }}
  .grid    {{ stroke:#e6e8eb; }}
  .t1 {{ fill:#191919; }} .t2 {{ fill:#595959; }} .t3 {{ fill:#767676; }}
  .s1 {{ fill:#257de0; }} .s2 {{ fill:#f47230; }} .s3 {{ fill:#00b894; }}
  .l1 {{ stroke:#257de0; }} .l2 {{ stroke:#f47230; }} .l3 {{ stroke:#00b894; }}
  .accent {{ fill:#6a4ce2; }} .accentl {{ stroke:#6a4ce2; }}
  .wash1 {{ fill:#257de0; fill-opacity:.10; }}
  .lmuted {{ stroke:#8c959f; }}
  .good {{ fill:#0a7d1d; }}
  text {{ font-family:{FONT}; }}
  .mono {{ font-family:{MONO}; }}
  @media (prefers-color-scheme: dark) {{
    .surface {{ fill:#0d1117; }}
    .card    {{ fill:#161b22; }}
    .stroke  {{ stroke:#30363d; }}
    .grid    {{ stroke:#262c34; }}
    .t1 {{ fill:#efefef; }} .t2 {{ fill:#b1b8c0; }} .t3 {{ fill:#8b949e; }}
    .s1 {{ fill:#338ced; }} .s2 {{ fill:#e76624; }} .s3 {{ fill:#00a888; }}
    .l1 {{ stroke:#338ced; }} .l2 {{ stroke:#e76624; }} .l3 {{ stroke:#00a888; }}
    .accent {{ fill:#9887ef; }} .accentl {{ stroke:#9887ef; }}
    .wash1 {{ fill:#338ced; fill-opacity:.14; }}
    .lmuted {{ stroke:#6e7681; }}
    .good {{ fill:#3fb950; }}
  }}
</style>"""


def svg(w, h, body, title):
    return (f'<svg xmlns="http://www.w3.org/2000/svg" width="{w}" height="{h}" viewBox="0 0 {w} {h}" '
            f'role="img" aria-label="{escape(title)}"><title>{escape(title)}</title>{THEME}'
            f'<rect class="surface" width="{w}" height="{h}" rx="14"/>{body}</svg>\n')


def text(x, y, s, cls="t1", size=14, weight=400, anchor="start", extra=""):
    return (f'<text x="{x}" y="{y}" class="{cls}" font-size="{size}" font-weight="{weight}" '
            f'text-anchor="{anchor}" {extra}>{escape(str(s))}</text>')


def hbar(x, y, w, h, cls):
    """Horizontal bar: square at the baseline, 4px rounded data end."""
    r = min(4, h / 2, w)
    if w <= 0:
        return ""
    return (f'<path class="{cls}" d="M{x},{y} H{x + w - r} A{r},{r} 0 0 1 {x + w},{y + r} '
            f'V{y + h - r} A{r},{r} 0 0 1 {x + w - r},{y + h} H{x} Z"/>')


def vbar(x, base, w, h, cls):
    """Vertical column grown from the baseline, rounded top."""
    r = min(4, w / 2, h)
    if h <= 0:
        return ""
    top = base - h
    return (f'<path class="{cls}" d="M{x},{base} V{top + r} A{r},{r} 0 0 1 {x + r},{top} '
            f'H{x + w - r} A{r},{r} 0 0 1 {x + w},{top + r} V{base} Z"/>')


SERIES = [("Veil (this release)", "s1"), ("Xray · VLESS + REALITY + Vision", "s2"), ("Veil (previous release)", "s3")]


def legend(x, y, items):
    out, cx = [], x
    for label, cls in items:
        out.append(f'<rect class="{cls}" x="{cx}" y="{y - 10}" width="12" height="12" rx="3"/>')
        out.append(text(cx + 18, y, label, "t2", 13))
        cx += 18 + len(label) * 7.1 + 26
    return "".join(out)


def bar_panel(x, y, w, title, unit, groups, fmt, note=None, maxv=None, label_w=132):
    """Grouped horizontal bars. groups = [(label, [v1, v2, v3])]."""
    out = [f'<rect class="card" x="{x}" y="{y}" width="{w}" height="{panel_h(groups)}" rx="10"/>',
           text(x + 18, y + 30, title, "t1", 15, 600)]
    if note:
        out.append(text(x + w - 18, y + 30, note, "t3", 12, anchor="end"))
    plot_x = x + 18 + label_w
    plot_w = w - 18 - label_w - 64
    vmax = maxv or max(v for _, vs in groups for v in vs)
    gy = y + 52
    bh, gap = 14, 3
    for label, vals in groups:
        out.append(text(x + 18, gy + (bh + gap) * 1.5 + 4, label, "t2", 13))
        for i, v in enumerate(vals):
            if v is None:
                continue
            by = gy + i * (bh + gap)
            bw = max(2, plot_w * v / vmax)
            out.append(hbar(plot_x, by, bw, bh, SERIES[i][1]))
            out.append(text(plot_x + bw + 6, by + bh - 2, fmt(v), ("t1" if i == 0 else "t2") + " mono",
                            12, 600 if i == 0 else 400))
        gy += 3 * (bh + gap) + 16
    out.append(f'<line class="grid" x1="{plot_x}" y1="{y + 44}" x2="{plot_x}" y2="{gy - 10}" stroke-width="1"/>')
    out.append(text(plot_x, gy + 4, unit, "t3", 11))
    return "".join(out)


def panel_h(groups):
    return 52 + len(groups) * (3 * 17 + 16) + 14


def perf():
    W = 920
    body = [text(28, 44, "Veil vs Xray on the same machine", "t1", 22, 700),
            text(28, 68, "Loopback, 4 vCPU Xeon, Reality transport on both. Higher is better unless noted.", "t3", 13),
            legend(28, 100, SERIES)]
    thr = [("Download, 1 flow", [6.7, 2.6, 3.0]), ("Download, 8 flows", [6.8, 3.3, 3.2]),
           ("Upload, 1 flow", [6.8, 6.1, 2.7])]
    body.append(bar_panel(24, 118, W - 48, "Throughput", "Gbit/s", thr, lambda v: f"{v:.1f}"))
    y2 = 118 + panel_h(thr) + 16
    pw = (W - 48 - 32) / 3
    body.append(bar_panel(24, y2, pw, "New flow → first byte", "ms, p50 · lower is better",
                          [("", [0.44, 2.27, 0.73])], lambda v: f"{v:.2f}", label_w=0))
    body.append(bar_panel(24 + pw + 16, y2, pw, "CPU for the same 3 GiB", "CPU-s, server + client · lower is better",
                          [("", [9.3, 9.3, 22.2])], lambda v: f"{v:.1f}", label_w=0))
    body.append(bar_panel(24 + 2 * (pw + 16), y2, pw, "RAM with 500 idle conns", "MiB, client RSS · lower is better",
                          [("", [40, 83, 59])], lambda v: f"{v:.0f}", label_w=0))
    H = y2 + panel_h([1]) + 44
    body.append(text(28, H - 12, "Reproduce: tools/bench/run.sh · details: docs/PERFORMANCE.md", "t3", 12))
    return svg(W, H, "".join(body), "Veil vs Xray benchmark: throughput, connection setup, CPU and memory")


def rtt():
    W, H = 920, 380
    body = [text(28, 44, "One flow over a long path", "t1", 22, 700),
            text(28, 68, "Single TCP download through a relay adding the RTT shown. Flow-control windows now auto-tune to the path.", "t3", 13),
            legend(28, 100, [SERIES[0], SERIES[2]])]
    base, top = 320, 130
    px0, pw = 110, W - 160
    vmax = 1600
    for v in (0, 400, 800, 1200, 1600):
        yy = base - (base - top) * v / vmax
        body.append(f'<line class="grid" x1="{px0}" x2="{px0 + pw}" y1="{yy}" y2="{yy}" stroke-width="1"/>')
        body.append(text(px0 - 10, yy + 4, f"{v:,}", "t3", 11, anchor="end"))
    body.append(text(px0 - 10, top - 14, "Mbit/s", "t3", 11, anchor="end"))
    cats = [("50 ms", 1525, 40), ("100 ms", 800, None), ("200 ms", 392, None)]
    slot = pw / len(cats)
    for i, (lab, now, prev) in enumerate(cats):
        cx = px0 + slot * i + slot / 2
        bw = 24
        h1 = (base - top) * now / vmax
        body.append(vbar(cx - bw - 1, base, bw, h1, "s1"))
        body.append(text(cx - bw / 2 - 1, base - h1 - 8, f"{now:,}", "t1", 12, 700, "middle"))
        if prev is not None:
            h2 = max(3, (base - top) * prev / vmax)
            body.append(vbar(cx + 1, base, bw, h2, "s3"))
            body.append(text(cx + bw / 2 + 1, base - h2 - 8, f"{prev}", "t2", 12, 400, "middle"))
            body.append(text(cx + bw + 12, base - 26, "38× faster", "t1", 13, 700))
            body.append(text(cx + bw + 12, base - 10, "old 256 KiB window never grew", "t3", 11))
        body.append(text(cx, base + 22, lab, "t2", 13, 600, "middle"))
    body.append(f'<line class="stroke" x1="{px0}" x2="{px0 + pw}" y1="{base}" y2="{base}" stroke-width="1"/>')
    body.append(text(28, H - 14, "Previous release measured at 50 ms only. Details: docs/PERFORMANCE.md §1.", "t3", 12))
    return svg(W, H, "".join(body), "Single-flow throughput versus RTT")


def users_column(x, y, n, step):
    out = []
    for i in range(n):
        cy = y + i * step
        out.append(f'<circle class="t3" cx="{x}" cy="{cy}" r="2.6"/>')
    return "".join(out)


def box(x, y, w, h, title, sub, accent=False):
    cls = "accentl" if accent else "stroke"
    return (f'<rect class="card {cls}" x="{x}" y="{y}" width="{w}" height="{h}" rx="10" stroke-width="{2 if accent else 1}"/>'
            + text(x + w / 2, y + h / 2 - 2, title, "t1", 14, 700, "middle")
            + text(x + w / 2, y + h / 2 + 16, sub, "t3", 11, anchor="middle"))


def bridges():
    W, H = 920, 420
    body = [text(28, 44, "Bridges: one channel instead of a thousand", "t1", 22, 700),
            text(28, 68, "30 users with 10 connections each, through a node in front of the exit server.", "t3", 13)]
    halves = [(28, "L4 forward  ·  nginx stream / socat / DNAT", 30, "30 TCP connections + 30 handshakes across the border"),
              (476, "Veil bridge  ·  multiplexed upstream sessions", 2, "2 long-lived sessions, every flow is a stream inside")]
    for x0, title, links, caption in halves:
        hw = 416
        body.append(f'<rect class="card" x="{x0}" y="92" width="{hw}" height="290" rx="12"/>')
        body.append(text(x0 + 18, 120, title, "t1", 14, 700))
        uy0, ustep = 142, 5.8
        body.append(users_column(x0 + 30, uy0, 30, ustep))
        body.append(text(x0 + 30, uy0 + 30 * ustep + 12, "users", "t3", 11, anchor="middle"))
        nx, ny, nw, nh = x0 + 110, 200, 112, 74
        for i in range(30):
            body.append(f'<line class="stroke" x1="{x0 + 36}" y1="{uy0 + i * ustep}" x2="{nx}" y2="{ny + nh / 2}" stroke-width="1"/>')
        body.append(box(nx, ny, nw, nh, "bridge" if links == 2 else "forwarder", "allowed network"))
        ex, ew = x0 + hw - 112, 94
        if links == 2:
            for k, dy in enumerate((-10, 10)):
                body.append(f'<line class="l1" x1="{nx + nw}" y1="{ny + nh / 2 + dy}" x2="{ex}" y2="{ny + nh / 2 + dy}" stroke-width="5" stroke-linecap="round"/>')
        else:
            for i in range(30):
                yy = ny + 6 + i * (nh - 12) / 29
                body.append(f'<line class="lmuted" x1="{nx + nw}" y1="{yy}" x2="{ex}" y2="{yy}" stroke-width="1"/>')
        body.append(box(ex, ny, ew, nh, "exit", "abroad"))
        big = "30" if links == 30 else "2"
        body.append(text(x0 + hw - 18, 158, big, "t1", 44, 800, "end"))
        body.append(text(x0 + hw - 18, 178, "TCP connections to the exit", "t3", 11, anchor="end"))
        body.append(text(x0 + 18, 368, caption, "t2", 12))
    body.append(text(28, H - 14, "Measured: 30 client processes × 10 flows (docs/BRIDGES.md). tunnel mode: bridge sees no keys or destinations.", "t3", 12))
    return svg(W, H, "".join(body), "L4 forwarding versus Veil bridge connection count")


def arrow(x1, y, x2):
    return (f'<line class="accentl" x1="{x1}" y1="{y}" x2="{x2 - 7}" y2="{y}" stroke-width="2" stroke-linecap="round"/>'
            f'<path class="accent" d="M{x2},{y} l-9,-5 v10 z"/>')


def architecture():
    W, H = 920, 420
    body = [text(28, 44, "How Veil moves your traffic", "t1", 22, 700)]
    cols = [
        ("Your devices", ["Desktop: Win, macOS, Linux", "Android · iOS", "CLI · SDKs (Rust, Py, Node)"]),
        ("On the wire", ["TLS-Reality on TCP 443", "WebSocket via a CDN", "QUIC · HTTP/3 MASQUE"]),
        ("Optional bridge", ["tunnel: blind, end-to-end", "relay: RU sites direct", "2 multiplexed links"]),
        ("Your exit server", ["per-user Noise keys", "quotas · admin web UI", "→ the open internet"]),
    ]
    gap, cw = 30, (W - 56 - 3 * 30) / 4
    for i, (title, items) in enumerate(cols):
        x = 28 + i * (cw + gap)
        body.append(f'<rect class="card stroke" x="{x}" y="70" width="{cw}" height="176" rx="12" stroke-width="1"/>')
        body.append(text(x + 16, 98, title, "t1", 14, 700))
        for j, it in enumerate(items):
            body.append(f'<circle class="accent" cx="{x + 20}" cy="{128 + j * 36}" r="3.5"/>')
            body.append(text(x + 32, 132 + j * 36, it, "t2", 12))
        if i < 3:
            body.append(arrow(x + cw + 4, 158, x + cw + gap - 4))
    body.append(text(28, 290, "Inside every connection", "t1", 14, 700))
    layers = [("Outer camouflage", "TLS 1.3 shaped like the real site,", "browser ClientHello via uTLS"),
              ("Noise XK", "server pinned by key; AES-256-GCM", "(hardware) or ChaCha20-Poly1305"),
              ("VWP/1 streams", "thousands of flows, one connection;", "flow control, padding, keep-alive")]
    lw = (W - 56 - 16) / 3
    for k, (name, d1, d2) in enumerate(layers):
        x = 28 + k * (lw + 8)
        body.append(f'<rect class="card" x="{x}" y="304" width="{lw}" height="80" rx="10"/>')
        body.append(f'<rect class="s{k + 1}" x="{x}" y="304" width="4" height="80" rx="2"/>')
        body.append(text(x + 16, 330, name, "t1", 13, 700))
        body.append(text(x + 16, 352, d1, "t3", 12))
        body.append(text(x + 16, 370, d2, "t3", 12))
    body.append(text(28, H - 14, "outermost layer first: what the censor sees → what authenticates → what carries your apps", "t3", 12))
    return svg(W, H, "".join(body), "Veil architecture overview")


def antidpi():
    W = 920
    rows = [
        ("Outdated Chrome ClientHello cut (05.2026)", "rotate: a realistic browser ClientHello per connection"),
        ("TLS-in-TLS record-size patterns", "random padding of the handshake and first frames"),
        ("Server cert doesn't look like the SNI's", "forged cert mimics the real site's key and chain size"),
        ("Active spoofing with the site's real cert", "cert bound to the secret; if not ours, act like a browser"),
        ("Probes and replayed ClientHellos", "spliced to the real site: the server looks normal"),
        ("“16–20 KB” TCP block of hosting ASNs", "stall detector reconnects in ~10 s and says why"),
        ("Mobile IP whitelists", "native bridges in an allowed network, multiplexed"),
    ]
    rh = 46
    H = 120 + len(rows) * rh + 40
    body = [text(28, 44, "Built against how DPI actually blocks", "t1", 22, 700),
            text(28, 68, "Techniques observed on Russian TSPU in 2026 (docs/RUSSIA.md) and what Veil does about each.", "t3", 13),
            text(44, 102, "WHAT THE CENSOR DOES", "t3", 11, 700, extra='letter-spacing="1"'),
            text(470, 102, "WHAT VEIL DOES", "t3", 11, 700, extra='letter-spacing="1"')]
    for i, (a, b) in enumerate(rows):
        y = 116 + i * rh
        body.append(f'<rect class="card" x="28" y="{y}" width="{W - 56}" height="{rh - 6}" rx="8"/>')
        body.append(text(44, y + 25, a, "t2", 13))
        body.append(f'<circle class="good" cx="451" cy="{y + 20}" r="9" fill-opacity=".15"/>')
        body.append(f'<path d="M446,{y + 20} l4,4 l7,-8" fill="none" stroke-width="2" class="l3" stroke-linecap="round" stroke-linejoin="round"/>')
        body.append(text(470, y + 25, b, "t1", 13, 500))
    body.append(text(28, H - 16, "Protocol-level limits (ASN blocks, whitelists) are solved by deployment: hosting choice and bridges.", "t3", 12))
    return svg(W, H, "".join(body), "DPI techniques and Veil countermeasures")


def banner():
    W, H = 920, 260
    mark = ('<g transform="translate(64,62) scale(5.2)" fill="none" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.6">'
            '<path d="M3 4 L12 21 L21 4" stroke="#ffffff"/>'
            '<path d="M6 4 L12 16.5 L18 4" stroke="#9b85ff" opacity=".95"/>'
            '<path d="M9 4 L12 12 L15 4" stroke="#ffffff" opacity=".45"/></g>')
    chips = ["Reality · WSS · QUIC", "Noise XK", "AES-256-GCM", "bridges", "self-hosted"]
    cx, out = 230, []
    for c in chips:
        w = len(c) * 7.4 + 26
        out.append(f'<rect x="{cx}" y="176" width="{w}" height="28" rx="14" fill="#ffffff" fill-opacity=".08" stroke="#9b85ff" stroke-opacity=".45"/>')
        out.append(f'<text x="{cx + w / 2}" y="195" text-anchor="middle" font-size="12.5" fill="#e6e1ff" font-family="{MONO}">{escape(c)}</text>')
        cx += w + 10
    body = (f'<defs><linearGradient id="bg" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#14101f"/>'
            f'<stop offset=".55" stop-color="#1c1533"/><stop offset="1" stop-color="#0d1117"/></linearGradient>'
            f'<radialGradient id="glow" cx=".18" cy=".35" r=".5"><stop offset="0" stop-color="#7c5cff" stop-opacity=".45"/>'
            f'<stop offset="1" stop-color="#7c5cff" stop-opacity="0"/></radialGradient></defs>'
            f'<rect width="{W}" height="{H}" rx="16" fill="url(#bg)"/><rect width="{W}" height="{H}" rx="16" fill="url(#glow)"/>'
            + mark
            + f'<text x="230" y="104" font-size="58" font-weight="800" fill="#ffffff" font-family="{FONT}" letter-spacing="-1">Veil</text>'
            + f'<text x="232" y="142" font-size="19" fill="#cfc8ee" font-family="{FONT}">Self-hosted VPN that stays up when DPI is hunting for it.</text>'
            + "".join(out))
    return (f'<svg xmlns="http://www.w3.org/2000/svg" width="{W}" height="{H}" viewBox="0 0 {W} {H}" role="img" '
            f'aria-label="Veil — censorship-resistant self-hosted VPN"><title>Veil</title>{body}</svg>\n')


def main():
    OUT.mkdir(parents=True, exist_ok=True)
    for name, fn in [("banner", banner), ("perf", perf), ("rtt", rtt), ("bridges", bridges),
                     ("architecture", architecture), ("anti-dpi", antidpi)]:
        (OUT / f"{name}.svg").write_text(fn(), encoding="utf-8")
        print("wrote", OUT / f"{name}.svg")


if __name__ == "__main__":
    main()
