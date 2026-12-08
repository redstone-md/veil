// happy-dom has no ElementInternals, which the UI SDK's form controls
// (ui-select, ui-date-picker) attach in their constructors. The polyfill
// dispatches their disabled state a microtask late; browsers do it at once.
// Tests on the node environment have no DOM to patch.
if (typeof customElements !== 'undefined') {
  await import('element-internals-polyfill');
}

export {};
