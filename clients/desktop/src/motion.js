// Motion between the window's scenes. render() rebuilds the whole window
// on every state change, a new log line included, so nothing inside it
// can transition on its own. Instead a render that changes the scene (the
// connection's status, the tab, a page opening or closing) runs as a view
// transition, which crossfades and slides the snapshots before and after
// it; style.css styles it by the kind of change, set on <html> as
// data-motion. Other renders draw at once.

/** What the window shows, as far as motion is concerned. */
export function sceneOf(state, narrow) {
  return { status: state.status, tab: state.tab, subpage: state.subpage, page: narrow && state.pageOpen };
}

/**
 * The kind of change from one scene to the next: "forward" or "back"
 * when a page opens or closes, "tab", "status", or null when the scene
 * is the same or there was none before.
 */
export function motionBetween(from, to) {
  if (!from) return null;
  if (from.subpage !== to.subpage) return to.subpage ? "forward" : "back";
  if (from.page !== to.page) return to.page ? "forward" : "back";
  if (from.tab !== to.tab) return "tab";
  if (from.status !== to.status) return "status";
  return null;
}

let latest = 0;

/** Runs draw inside a view transition of the given kind, or at once without one. */
export function play(kind, draw) {
  if (!kind || !document.startViewTransition) return draw();
  const html = document.documentElement;
  const id = ++latest;
  html.dataset.motion = kind;
  document.startViewTransition(draw).finished.finally(() => {
    if (id === latest) delete html.dataset.motion;
  });
}
