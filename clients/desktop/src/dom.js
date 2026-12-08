// DOM building blocks for the Material 3 parts the views share: an
// element builder, icons, list items, the switch, the segmented button,
// the select row and text buttons. Styles live in style.css under the
// same names.

import "@ui-sdk/web/select";
import { ICONS } from "./icons.js";

/** An element with props (class, on<event>, attributes) and children. */
export function el(tag, props, ...children) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (k === "class") e.className = v;
    else if (k.startsWith("on")) e.addEventListener(k.slice(2).toLowerCase(), v);
    else if (v === false || v === null || v === undefined) continue;
    else if (v === true) e.setAttribute(k, "");
    else e.setAttribute(k, v);
  }
  return append(e, ...children);
}

/** Appends children to parent, flattening arrays and skipping null and false. */
export function append(parent, ...children) {
  for (const c of children.flat()) {
    if (c == null || c === false) continue;
    parent.append(typeof c === "string" ? document.createTextNode(c) : c);
  }
  return parent;
}

const SVG = "http://www.w3.org/2000/svg";

/** A Material Symbols icon from icons.js, coloured by currentColor. */
export function icon(name, size = 20) {
  const svg = document.createElementNS(SVG, "svg");
  svg.setAttribute("class", "i");
  svg.setAttribute("width", size);
  svg.setAttribute("height", size);
  svg.setAttribute("viewBox", "0 -960 960 960");
  svg.setAttribute("aria-hidden", "true");
  const path = document.createElementNS(SVG, "path");
  path.setAttribute("d", ICONS[name] ?? "");
  path.setAttribute("fill", "currentColor");
  svg.append(path);
  return svg;
}

/**
 * An M3 list item: a leading icon name or element, headline, supporting
 * text and a trailing element. With onClick the row is focusable and
 * Enter or Space activates it; role and checked describe it (a radio
 * row in a list of servers), and tabbable false leaves it out of the
 * Tab order (a radio group's other rows, reached with the arrows).
 */
export function listItem({ lead, headline, support, trail, onClick, role, checked, tabbable = true }) {
  const leading = typeof lead === "string" ? icon(lead) : lead;
  const props = onClick ? {
    class: "item clickable", tabindex: tabbable ? "0" : "-1", role: role || "button",
    "aria-checked": checked === undefined ? null : String(checked),
    onclick: onClick,
    onkeydown: (ev) => { if (ev.target === ev.currentTarget && (ev.key === "Enter" || ev.key === " ")) { ev.preventDefault(); onClick(ev); } },
  } : { class: "item" };
  return el("div", props,
    leading,
    el("span", { class: "text" },
      el("span", { class: "headline" }, headline),
      support ? el("span", { class: "support" }, support) : null),
    trail);
}

/** An M3 switch; label names it for screen readers. */
export function switchControl(on, onChange, label, disabled = false) {
  return el("button", {
    class: "switch" + (on ? " on" : ""), role: "switch", "aria-checked": String(on), "aria-label": label, disabled,
    onclick: (ev) => { ev.stopPropagation(); onChange(!on); },
  }, on ? icon("check", 16) : null);
}

/** An M3 segmented button, single select; options are { value, label }. */
export function segmented(options, value, onChange, label) {
  return el("div", { class: "seg", role: "group", "aria-label": label },
    options.map((o) => el("button", {
      class: o.value === value ? "on" : "", "aria-pressed": String(o.value === value),
      onclick: () => { if (o.value !== value) onChange(o.value); },
    }, o.value === value ? icon("check", 18) : null, o.label)));
}

/**
 * A list item that opens a list of options to choose one (ui-sdk's
 * Select): label is the row's name, and the chosen option's label shows
 * under it. options are { value, label }; onChange gets the value the
 * user chose. disabled keeps the choice as it is. id names the trigger,
 * so keyboard focus survives a render.
 */
export function selectRow({ id, lead, label, options, value, onChange, disabled = false }) {
  const select = el("ui-select", { class: "select-row" },
    el("ui-select-trigger", null, el("button", { class: "item clickable", type: "button", id },
      icon(lead),
      el("span", { class: "text" },
        el("span", { class: "headline" }, label),
        el("span", { class: "support" }, el("ui-select-value"))),
      icon("arrow_drop_down"))),
    el("ui-select-content", { class: "select-menu", align: "end", "aria-label": label },
      options.map((o) => el("ui-select-item", { value: o.value },
        o.label,
        el("ui-select-item-indicator", null, icon("check", 18))))));
  // The options go in twice: the select reads its values and their labels
  // (for ui-select-value) from `items` or <option> children, not from
  // ui-select-item markup; the ui-select-item children are the menu
  // itself, with the check mark. A disabled select refuses a new value,
  // so it is disabled after.
  customElements.whenDefined("ui-select").then(() => {
    select.items = options;
    select.value = value;
    select.disabled = disabled;
  });
  select.addEventListener("valuechange", (ev) => {
    if (ev.detail.value !== null && ev.detail.value !== value) onChange(ev.detail.value);
  });
  return select;
}

/** A text button with a leading icon. */
export const textButton = (name, label, onClick) =>
  el("button", { class: "text-btn", onclick: onClick }, name ? icon(name, 18) : null, label);

/**
 * A small outlined or tonal button, for actions at the end of a row;
 * label names it for screen readers when the text alone repeats.
 */
export const smallButton = (text, onClick, { tonal = false, label = null, disabled = false } = {}) =>
  el("button", { class: "small-btn" + (tonal ? " tonal" : ""), "aria-label": label, disabled, onclick: onClick }, text);

/**
 * A text field with an Add button; Enter adds too. onAdd gets the
 * input. code sets it in monospace, for network addresses.
 */
export function addField({ id, label, placeholder, code = false, onAdd }) {
  const input = el("input", {
    type: "text", class: "box" + (code ? " code" : ""), id, placeholder, spellcheck: "false", "aria-label": label,
    onkeydown: (ev) => { if (ev.key === "Enter") onAdd(input); },
  });
  return el("div", { class: "field-row" }, input, smallButton("Add", () => onAdd(input), { tonal: true }));
}

/** An icon-only button. */
export const iconButton = (name, label, onClick) =>
  el("button", { class: "icon-btn", title: label, "aria-label": label, onclick: onClick }, icon(name));
