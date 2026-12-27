import { useCallback, useEffect, useState, type CSSProperties } from "react";
import {
  COLLAPSED_RAIL,
  DOCK_WIDTH,
  EDITOR_MIN,
  PANE_MIN,
  clampPaneWidth,
  defaultPaneWidth,
  fitPaneWidths,
  loadPaneWidths,
  maxPaneWidth,
  savePaneWidths,
  type Pane,
  type PaneWidths,
  type RightPane,
} from "../lib/paneWidths";

export interface PaneSize {
  pane: Pane;
  width: number;
  min: number;
  max: number;
  clamp: (width: number) => number;
  /** Keeps a width; undefined goes back to the stylesheet's. */
  commit: (width: number | undefined) => void;
}

/** The workspace's draggable pane widths: what to draw and how far each goes.
 *  `split` says a reading pane shares the editor's room, so the dragged panes
 *  leave enough for both. */
export function usePaneWidths(right: RightPane, railCollapsed: boolean, split = false) {
  const [stored, setStored] = useState<PaneWidths>(loadPaneWidths);
  const [windowWidth, setViewport] = useState(() => window.innerWidth);
  useEffect(() => {
    const update = () => setViewport(window.innerWidth);
    window.addEventListener("resize", update);
    return () => window.removeEventListener("resize", update);
  }, []);

  const commit = useCallback((pane: Pane, width: number | undefined) => {
    setStored((prev) => {
      const next = { ...prev };
      if (width === undefined) delete next[pane];
      else next[pane] = width;
      savePaneWidths(next);
      return next;
    });
  }, []);

  const viewport = windowWidth - DOCK_WIDTH - (split ? EDITOR_MIN : 0);
  const fitted = fitPaneWidths(stored, right, viewport, railCollapsed);
  const railWidth = fitted.rail ?? defaultPaneWidth("rail");
  const rightWidth = fitted.right ?? defaultPaneWidth(right);
  const size = (pane: Pane, width: number, other: number): PaneSize => ({
    pane,
    width: Math.round(width),
    min: PANE_MIN[pane],
    max: maxPaneWidth(pane, viewport, other),
    clamp: (next) => clampPaneWidth(pane, next, viewport, other),
    commit: (next) => commit(pane, next),
  });

  // Separate variables from --rail and --right, which the compact and iPad
  // layouts set themselves: an inline --right would win over both.
  const style: Record<string, string> = {};
  if (fitted.rail !== undefined) style["--rail-user"] = `${fitted.rail}px`;
  if (fitted.right !== undefined) style["--right-user"] = `${fitted.right}px`;

  return {
    style: style as CSSProperties,
    rail: size("rail", railWidth, rightWidth),
    right: size(right, rightWidth, railCollapsed ? COLLAPSED_RAIL : railWidth),
  };
}
