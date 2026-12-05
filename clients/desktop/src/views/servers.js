// The Servers tab: the saved servers with the current one checked, and
// ways to add one. With none saved it asks for the first.

import { addField, append, el, iconButton, listItem, textButton } from "../dom.js";
import { openMenu, toast } from "../dialogs.js";
import { serverSummary } from "../profiles.js";
import { state } from "../store.js";

export function renderServers(host, app) {
  if (state.profiles.length === 0) return firstRun(host, app);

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
    return listItem({
      lead: el("span", { class: "radio" + (current ? " on" : "") }),
      headline: p.name,
      support: [address, transports.join(", ")].filter(Boolean).join(" · "),
      trail: more,
      role: "radio",
      checked: current,
      onClick: () => app.selectProfile(p.id),
    });
  });

  append(host,
    el("div", { role: "radiogroup", "aria-label": "Servers" }, rows),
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

