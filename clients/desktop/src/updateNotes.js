// Release notes from the update manifest, as DOM for the update dialog.

import { el } from "./dom.js";

// Tiny markdown → DOM renderer scoped to what release notes contain
// in practice. Splits on blank lines for paragraphs, recognises
// `## heading`, `- item`, and inline `code`. Anything more exotic
// renders as a plain paragraph — a markdown lib would be overkill.
export function renderUpdateNotes(text) {
  const root = el("div", { class: "update-notes" });
  const paragraphs = text.replace(/\r\n/g, "\n").split(/\n{2,}/);
  for (const p of paragraphs) {
    const trimmed = p.trim();
    if (!trimmed) continue;

    // Heading
    const h = trimmed.match(/^#{1,6}\s+(.+)$/);
    if (h) {
      root.append(el("h3", { class: "update-h" }, h[1]));
      continue;
    }

    // Bullet list — every line in this paragraph starts with - or *
    const lines = trimmed.split("\n");
    if (lines.every((l) => /^\s*[-*]\s+/.test(l))) {
      const ul = el("ul", { class: "update-ul" });
      for (const l of lines) {
        const item = el("li", null);
        appendInline(item, l.replace(/^\s*[-*]\s+/, ""));
        ul.append(item);
      }
      root.append(ul);
      continue;
    }

    // Plain paragraph; collapse single newlines into spaces (typical
    // hard-wrapped commit/tag messages) so the text reflows in the
    // narrower modal width.
    const para = el("p", { class: "update-p" });
    appendInline(para, lines.join(" "));
    root.append(para);
  }
  return root;
}

// Walk a string of inline content, breaking out backtick-quoted
// spans into <code> elements. Everything else lands as a text node.
function appendInline(parent, s) {
  const parts = s.split(/(`[^`]+`)/g);
  for (const part of parts) {
    if (part.startsWith("`") && part.endsWith("`") && part.length >= 2) {
      parent.append(el("code", { class: "update-code" }, part.slice(1, -1)));
    } else if (part) {
      parent.append(document.createTextNode(part));
    }
  }
}
