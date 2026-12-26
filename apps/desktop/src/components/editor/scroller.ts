/** The nearest ancestor that scrolls vertically, never the page itself. */
export function findScrollableParent(el: HTMLElement | null): HTMLElement | null {
  while (el && el !== document.body) {
    const style = window.getComputedStyle(el);
    if (style.overflowY === "auto" || style.overflowY === "scroll") {
      return el;
    }
    el = el.parentElement;
  }
  return null;
}
