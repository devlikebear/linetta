import type { Editor } from "@tiptap/react";
import { Selection, TextSelection } from "@tiptap/pm/state";
import { useCallback, useLayoutEffect, useRef } from "react";
import {
  describeCursor,
  readReadingPosition,
  resolveCursor,
  resolveLine,
  saveReadingPosition,
  textBlocks,
  type LineAnchor,
  type ReadingPosition,
} from "../../lib/readingPosition";
import { findScrollableParent } from "./scroller";

/** Lines recorded from the top of the screen, enough to outlive an agent
 *  rewriting the first few. */
const MAX_LINES = 8;
const SAVE_DELAY_MS = 300;
/** How long the place is held while pictures and fonts above it load. */
const SETTLE_MS = 1500;
const USER_INPUT = ["wheel", "touchstart", "pointerdown", "keydown"] as const;

/**
 * Opens the editor where the writer left this scene and keeps that place up to
 * date. A scene never opened here starts at its top with the cursor at the end,
 * ready to go on writing. Does nothing without a `sceneId`.
 *
 * Returns a function that stops holding the place; call it before scrolling
 * the editor somewhere on purpose.
 */
export function useReadingPosition(editor: Editor | null, sceneId: string | undefined, takesFocus: boolean): () => void {
  const releaseRef = useRef<() => void>(() => {});
  const takesFocusRef = useRef(takesFocus);
  takesFocusRef.current = takesFocus;

  // Before paint, so the scene never shows at the wrong place first.
  useLayoutEffect(() => {
    if (!editor || !sceneId) return undefined;
    const scroller = findScrollableParent(editor.view.dom);
    const saved = readReadingPosition(sceneId);
    let position: ReadingPosition | null = saved;
    let holding = true;
    let saveTimer: number | undefined;
    let frame = 0;

    const cursor = saved ? resolveCursor(textBlocks(editor.state.doc), saved.cursor) : null;
    const { doc, tr } = editor.state;
    editor.view.dispatch(tr.setSelection(cursor === null ? Selection.atEnd(doc) : TextSelection.create(doc, cursor)));

    const place = () => {
      if (holding && scroller) scrollToView(editor, scroller, saved?.view ?? "top");
    };
    place();

    const flush = () => {
      if (saveTimer === undefined) return;
      window.clearTimeout(saveTimer);
      saveTimer = undefined;
      if (position) saveReadingPosition(sceneId, position);
    };
    const capture = () => {
      if (holding || editor.isDestroyed) return;
      position = {
        cursor: describeCursor(textBlocks(editor.state.doc), editor.state.selection.head),
        view: (scroller && captureView(editor, scroller)) ?? position?.view ?? "top",
      };
      window.clearTimeout(saveTimer);
      saveTimer = window.setTimeout(flush, SAVE_DELAY_MS);
    };
    // Measured once per frame: a keystroke must not force a layout of its own.
    const captureSoon = () => {
      if (holding || frame) return;
      frame = window.requestAnimationFrame(() => {
        frame = 0;
        capture();
      });
    };

    const settling = new ResizeObserver(place);
    settling.observe(editor.view.dom);
    const release = () => {
      if (!holding) return;
      holding = false;
      settling.disconnect();
      window.clearTimeout(settleTimer);
      USER_INPUT.forEach((type) => window.removeEventListener(type, release, true));
      // The doc may have changed since the place was saved; describe it anew.
      capture();
    };
    const settleTimer = window.setTimeout(release, SETTLE_MS);
    USER_INPUT.forEach((type) => window.addEventListener(type, release, { capture: true, passive: true }));
    releaseRef.current = release;

    // Tiptap's own autofocus would scroll to the cursor.
    const focus = () => {
      if (takesFocusRef.current) editor.commands.focus(null, { scrollIntoView: false });
    };
    if (editor.isInitialized) focus();
    else editor.on("create", focus);

    scroller?.addEventListener("scroll", captureSoon, { passive: true });
    editor.on("selectionUpdate", captureSoon);
    editor.on("update", captureSoon);
    window.addEventListener("pagehide", flush);

    return () => {
      holding = false;
      settling.disconnect();
      window.clearTimeout(settleTimer);
      USER_INPUT.forEach((type) => window.removeEventListener(type, release, true));
      window.cancelAnimationFrame(frame);
      scroller?.removeEventListener("scroll", captureSoon);
      editor.off("create", focus);
      editor.off("selectionUpdate", captureSoon);
      editor.off("update", captureSoon);
      window.removeEventListener("pagehide", flush);
      flush();
    };
  }, [editor, sceneId]);

  return useCallback(() => releaseRef.current(), []);
}

/** The lines at the top of the screen, or null when nothing is laid out. */
function captureView(editor: Editor, scroller: HTMLElement): ReadingPosition["view"] | null {
  if (scroller.clientHeight === 0) return null;
  if (scroller.scrollTop <= 0) return "top";
  try {
    const { view } = editor;
    const blocks = textBlocks(view.state.doc);
    const { top, bottom } = scroller.getBoundingClientRect();
    const rectOf = (i: number) => (view.nodeDOM(blocks[i].start - 1) as HTMLElement).getBoundingClientRect();

    // First paragraph reaching below the scroller's top edge.
    let low = 0;
    let high = blocks.length;
    while (low < high) {
      const mid = (low + high) >> 1;
      if (rectOf(mid).bottom > top) high = mid;
      else low = mid + 1;
    }
    // Scrolled past the text, into the space under it.
    const first = Math.min(low, blocks.length - 1);

    const lines: LineAnchor[] = [];
    for (let i = first; i >= 0 && i < blocks.length && lines.length < MAX_LINES; i++) {
      const rect = rectOf(i);
      if (i > first && rect.top >= bottom) break;
      const { start, size, hash } = blocks[i];
      let offset = 0;
      if (rect.top < top && rect.bottom > top) {
        const hit = view.posAtCoords({ left: rect.left + 1, top: top + 1 });
        if (hit && hit.pos >= start && hit.pos <= start + size) offset = hit.pos - start;
      }
      lines.push({ index: i, hash, offset, y: Math.round(view.coordsAtPos(start + offset).top - top) });
    }
    return lines.length > 0 ? lines : null;
  } catch {
    // Not laid out (a hidden pane, a test DOM).
    return null;
  }
}

function scrollToView(editor: Editor, scroller: HTMLElement, view: ReadingPosition["view"]) {
  if (view === "top") {
    scroller.scrollTop = 0;
    return;
  }
  const line = resolveLine(textBlocks(editor.state.doc), view);
  if (!line) return;
  try {
    const delta = editor.view.coordsAtPos(line.pos).top - scroller.getBoundingClientRect().top - line.y;
    if (Math.abs(delta) >= 1) scroller.scrollTop += delta;
  } catch {
    // Not laid out; the cursor is still set.
  }
}
