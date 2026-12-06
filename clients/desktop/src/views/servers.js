// The Servers tab: the saved servers with the current one checked, and
// ways to add one. With none saved it asks for the first.

import { addField, append, el, iconButton, listItem, textButton } from "../dom.js";
import { openMenu, toast } from "../dialogs.js";
import { serverSummary } from "../profiles.js";
import { state } from "../store.js";

export function renderServers(host, app) {
  if (state.profiles.length === 0) return firstRun(host, app);

  // One Tab stop for the group: the current server, or the first.
  const tabStop = state.profiles.some((p) => p.id === state.activeId) ? state.activeId : state.profiles[0].id;
  const rows = state.profiles.map((p) => {
    const { address, transports } = serverSummary(p.config);
    const current = p.id === state.activeId;
    const more = iconButton("more_vert", `More for ${p.name}`, (ev) => {
      ev.stopPropagation();
      openMenu(ev.currentTarget, [
        { label: "Edit", icon: "edit", onClick: () => app.editProfile(p) },
        { label: "Delete", icon: "delete", danger: true, onClick: () => app.deleteProfile(p) },
      ]);
    });
    // The radio and the More button sit side by side: a radio holds no
    // other control.
    return el("div", { class: "server-row" }, listItem({
      lead: el("span", { class: "radio" + (current ? " on" : "") }),
      headline: p.name,
      support: [address, transports.join(", ")].filter(Boolean).join(" · "),
      role: "radio",
      checked: current,
      tabbable: p.id === tabStop,
      onClick: () => app.selectProfile(p.id),
    }), more);
  });

  // Arrow keys move to the next or previous server and select it.
  const group = el("div", {
    role: "radiogroup", "aria-label": "Servers",
    onkeydown: (ev) => {
      const step = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }[ev.key];
      const radios = [...group.querySelectorAll('[role="radio"]')];
      const at = radios.indexOf(document.activeElement);
      if (!step || at < 0) return;
      ev.preventDefault();
      const next = radios[(at + step + radios.length) % radios.length];
      next.focus();
      next.click();
    },
  }, rows);

  append(host,
    group,
    el("div", { class: "subhead" }, "Add a server"),
    listItem({ lead: "content_paste", headline: "Paste from clipboard", support: "A veil:// link you copied", onClick: app.pasteServer }),
    listItem({ lead: "edit_note", headline: "Enter a link or config", support: "A veil:// link or a client.yaml", onClick: app.openAddServer }),
  );
}

function firstRun(host, app) {
  append(host, el("div", { class: "empty" },
    el("h2", null, "Add your first server"),
    el("p", null, "Paste the veil:// link from whoever runs your server. It carries the server's address and your key."),
    addField({
      id: "first-link", label: "Share link", placeholder: "veil://",
      onAdd: (input) => app.addServer(input.value).catch((e) => toast(e.message)),
    }),
    textButton("content_paste", "Paste from clipboard", app.pasteServer),
  ));
}

