// Dialogs, the snackbar and row menus. Each mounts its own node on
// <body>, so a re-render of the window never closes one.

import { el, icon } from "./dom.js";

let openDialog = null;

/**
 * An M3 dialog. opts: title, body (text) or bodyNode, fields
 * ({ key, label, placeholder, multiline, initial }), submitLabel,
 * cancelLabel, danger, onSubmit(values) and onCancel(), either may be
 * async; a throw from onSubmit keeps the dialog open and shows the
 * error under the fields.
 */
export function openModal(opts) {
  closeModal();
  const values = Object.fromEntries((opts.fields || []).map((f) => [f.key, f.initial ?? ""]));
  const error = el("p", { class: "dialog-error", role: "alert" });
  const submit = async () => {
    try {
      await opts.onSubmit?.(values);
    } catch (e) {
      error.textContent = String(e?.message || e);
      return;
    }
    if (openDialog === node) closeModal();
  };
  const cancel = async () => {
    closeModal();
    try { await opts.onCancel?.(); } catch (e) { toast(String(e?.message || e)); }
  };
  const fields = (opts.fields || []).map((f) => {
    const props = {
      placeholder: f.placeholder || "", spellcheck: "false", "aria-label": f.label,
      oninput: (ev) => { values[f.key] = ev.target.value; },
      onkeydown: (ev) => {
        if (ev.key === "Enter" && !f.multiline) { ev.preventDefault(); submit(); }
      },
    };
    const input = f.multiline ? el("textarea", props) : el("input", { type: "text", ...props });
    input.value = values[f.key];
    return el("label", { class: "field" }, el("span", { class: "field-label" }, f.label), input);
  });
  const node = el("div", {
    class: "scrim",
    onclick: (ev) => { if (ev.target === ev.currentTarget) closeModal(); },
    onkeydown: (ev) => { if (ev.key === "Escape") closeModal(); },
  }, el("div", { class: "dialog", role: "dialog", "aria-modal": "true", "aria-label": opts.title },
    el("h2", null, opts.title),
    opts.bodyNode || (opts.body ? el("p", { class: "dialog-body" }, opts.body) : null),
    fields,
    error,
    el("div", { class: "dialog-actions" },
      el("button", { class: "text-btn", onclick: cancel }, opts.cancelLabel || "Cancel"),
      el("button", { class: "text-btn strong" + (opts.danger ? " danger" : ""), onclick: submit }, opts.submitLabel || "OK"))));
  document.body.append(node);
  openDialog = node;
  (node.querySelector("input, textarea") || node.querySelector(".dialog-actions .strong")).focus();
}

export function closeModal() {
  openDialog?.remove();
  openDialog = null;
}

let snackbar = null;
let snackTimer = 0;

/** A one-line message at the bottom of the window for four seconds. */
export function toast(text) {
  snackbar?.remove();
  snackbar = el("div", { class: "snackbar", role: "status" }, text);
  document.body.append(snackbar);
  clearTimeout(snackTimer);
  snackTimer = setTimeout(() => { snackbar?.remove(); snackbar = null; }, 4000);
}

/** A menu under anchor; items are { label, icon, onClick, danger }. */
export function openMenu(anchor, items) {
  const close = () => { menu.remove(); document.removeEventListener("pointerdown", outside, true); };
  const outside = (ev) => { if (!menu.contains(ev.target)) close(); };
  const menu = el("div", { class: "menu", role: "menu", onkeydown: (ev) => { if (ev.key === "Escape") close(); } },
    items.map((it) => el("button", {
      class: "menu-item" + (it.danger ? " danger" : ""), role: "menuitem",
      onclick: () => { close(); it.onClick(); },
    }, icon(it.icon), it.label)));
  const r = anchor.getBoundingClientRect();
  menu.style.top = `${r.bottom + 4}px`;
  menu.style.right = `${document.documentElement.clientWidth - r.right}px`;
  document.body.append(menu);
  document.addEventListener("pointerdown", outside, true);
  menu.querySelector("button")?.focus();
}
