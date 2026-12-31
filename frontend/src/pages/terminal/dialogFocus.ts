/**
 * Where the focus goes when a dialog closes.
 *
 * The element that opened it is often of no use by then: the menu item is gone with its
 * menu, the row was deleted, the toolbar button has nothing left to act on and is
 * disabled. `focus()` does nothing in those cases, and the focus stays on `<body>`, from
 * where a keyboard user has to start at the top of the page. So the dialog remembers what
 * surrounds the element too, and falls back to the nearest part that is still there.
 */

/** The element and everything around it, nearest first. Read it while the element exists. */
export function focusTrail(from: Element | null): HTMLElement[] {
  const trail: HTMLElement[] = [];
  for (let element = from; element && element !== document.body; element = element.parentElement) {
    if (element instanceof HTMLElement) trail.push(element);
  }
  return trail;
}

/** Focuses the first element of the trail that takes the focus. */
export function restoreFocus(trail: HTMLElement[]) {
  for (const element of trail) {
    element.focus();
    if (document.activeElement === element) return;
  }
}

/**
 * Focuses an element while somebody is reading elsewhere. Nothing scrolls, and the text
 * cursor stays: Firefox takes it along to the element, and with caret browsing (F7) every
 * arrow key would end there.
 */
export function focusWhileReading(element: HTMLElement) {
  const selection = document.getSelection();
  const from = selection?.anchorNode, fromOffset = selection?.anchorOffset ?? 0;
  const to = selection?.focusNode, toOffset = selection?.focusOffset ?? 0;
  element.focus({ preventScroll: true });
  if (from && to) selection?.setBaseAndExtent(from, fromOffset, to, toOffset);
}
