// Dialogs, the snackbar and row menus. Each mounts its own node on
// <body>, so a re-render of the window never closes one.

import { el, icon } from "./dom.js";

let openDialog = null;
// Where focus was before the dialog opened; it goes back there on close.
let opener = null;

/** Whether a dialog is open. */
export const dialogOpen = () => openDialog !== null;

/**
 * An M3 dialog, modal: the window behind it is inert, Escape or a click
 * outside closes it, and focus returns where it was. opts: title, body
 * (text) or bodyNode, fields ({ key, label, placeholder, multiline,
 * initial }), submitLabel, cancelLabel, danger, onSubmit(values) and
 * onCancel(), either may be async; a throw from onSubmit keeps the
 * dialog open and shows the error under the fields.
 */
export function openModal(opts) {
  closeModal();
  opener = document.activeElement;
  const values = Object.fromEntries((opts.fields || []).map((f) => [f.key, f.initial ?? ""]));
  const error = el("p", { class: "dialog-error", role: "alert" });
  let busy = false;
  const submit = async () => {
    if (busy) return;
    busy = true;
    try {
      await opts.onSubmit?.(values);
    } catch (e) {
      error.textContent = String(e?.message || e);
      return;
    } finally {
      busy = false;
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
  // The content fills the dialog, so a click whose press and release
  // both land on the <dialog> itself was on the backdrop.
  let pressedOutside = false;
  const node = el("dialog", {
    class: "dialog", "aria-label": opts.title,
    onpointerdown: (ev) => { pressedOutside = ev.target === node; },
    onclick: (ev) => { if (pressedOutside && ev.target === node) closeModal(); },
    // Escape is handled here rather than left to the native close, so
    // the dialog is gone and focus is back before the next keystroke.
    onkeydown: (ev) => { if (ev.key === "Escape") { ev.preventDefault(); closeModal(); } },
    onclose: () => { if (openDialog === node) closeModal(); },
  }, el("div", { class: "dialog-content" },
    el("h2", null, opts.title),
    opts.bodyNode || (opts.body ? el("p", { class: "dialog-body" }, opts.body) : null),
    fields,
    error,
    el("div", { class: "dialog-actions" },
      el("button", { class: "text-btn", onclick: cancel }, opts.cancelLabel || "Cancel"),
      el("button", { class: "text-btn strong" + (opts.danger ? " danger" : ""), onclick: submit }, opts.submitLabel || "OK"))));
  document.body.append(node);
  openDialog = node;
  node.showModal();
  (node.querySelector("input, textarea") || node.querySelector(".dialog-actions .strong")).focus();
}

function closeModal() {
  const node = openDialog;
  if (!node) return;
  openDialog = null;
  if (node.open) node.close();
  // A message shown from inside the dialog outlives it.
  if (snackbar?.parentNode === node) document.body.append(snackbar);
  removeAfterMotion(node);
  if (opener?.isConnected) opener.focus();
  opener = null;
}

let snackbar = null;
let snackTimer = 0;

/** A one-line message at the bottom of the window for four seconds. */
export function toast(text) {
  snackbar?.remove();
  snackbar = el("div", { class: "snackbar", role: "status" }, text);
  // An open dialog sits in the top layer; inside it the snackbar shows.
  (openDialog ?? document.body).append(snackbar);
  clearTimeout(snackTimer);
  snackTimer = setTimeout(() => {
    snackbar.classList.add("leaving");
    removeAfterMotion(snackbar);
    snackbar = null;
  }, 4000);
}

// Removes node once the transitions its last change started have played
// (a closed dialog fading out, a snackbar sinking away).
function removeAfterMotion(node) {
  const running = node.getAnimations({ subtree: true });
  Promise.allSettled(running.map((a) => a.finished)).then(() => node.remove());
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
