/**
 * The widths the writer dragged the workspace's side panes to. The right slot
 * keeps one width per kind of panel, because what they hold differs so much:
 * a width that suits scene details is too narrow for the agent's tables, and
 * the history view shows two texts side by side.
 */
export type RightPane = "context" | "wide" | "history";
export type Pane = "rail" | RightPane;
export type PaneWidths = Partial<Record<Pane, number>>;

const KEY = "linetta.workspace.paneWidths.v1";

export const PANE_MIN: Record<Pane, number> = { rail: 200, context: 280, wide: 320, history: 420 };
const PANE_MAX: Record<Pane, number> = { rail: 480, context: 640, wide: 900, history: 1000 };

/** What the editor keeps however wide the panes are dragged. */
const EDITOR_MIN = 360;

/** The collapsed rail's fixed width, as in `.ws-body.rail-collapsed`. */
export const COLLAPSED_RAIL = 52;

/** The stylesheet's width for a pane the writer never dragged (`.ws-body`). */
export function defaultPaneWidth(pane: Pane, viewport: number): number {
  if (pane === "rail") return 256;
  if (pane === "context") return 340;
  if (pane === "wide") return 420;
  return Math.min(760, Math.max(520, viewport * 0.54));
}

/** The widest a pane may be while `other`, the opposite pane, stays put. */
export function maxPaneWidth(pane: Pane, viewport: number, other: number): number {
  return Math.max(PANE_MIN[pane], Math.min(PANE_MAX[pane], Math.round(viewport - other - EDITOR_MIN)));
}

export function clampPaneWidth(pane: Pane, width: number, viewport: number, other: number): number {
  return Math.round(Math.max(PANE_MIN[pane], Math.min(maxPaneWidth(pane, viewport, other), width)));
}

/**
 * The widths to draw at this window size. A stored width is kept as dragged and
 * only drawn narrower, so a window made small and then large again gets its
 * panes back. An undragged pane stays undefined: the stylesheet sizes it.
 */
export function fitPaneWidths(
  stored: PaneWidths,
  right: RightPane,
  viewport: number,
  railCollapsed: boolean,
): { rail?: number; right?: number } {
  const rightNow = stored[right] ?? defaultPaneWidth(right, viewport);
  const rail = stored.rail === undefined
    ? undefined
    : clampPaneWidth("rail", stored.rail, viewport, Math.min(rightNow, defaultPaneWidth(right, viewport)));
  const railNow = railCollapsed ? COLLAPSED_RAIL : rail ?? defaultPaneWidth("rail", viewport);
  return {
    rail,
    right: stored[right] === undefined ? undefined : clampPaneWidth(right, stored[right], viewport, railNow),
  };
}

export function loadPaneWidths(): PaneWidths {
  try {
    const raw = JSON.parse(window.localStorage.getItem(KEY) ?? "{}") as Record<string, unknown> | null;
    const out: PaneWidths = {};
    for (const pane of Object.keys(PANE_MIN) as Pane[]) {
      const width = raw?.[pane];
      if (typeof width === "number" && Number.isFinite(width)) out[pane] = width;
    }
    return out;
  } catch {
    return {};
  }
}

export function savePaneWidths(widths: PaneWidths): void {
  try {
    window.localStorage.setItem(KEY, JSON.stringify(widths));
  } catch {
    // Storage is unavailable: the widths last as long as this window.
  }
}
