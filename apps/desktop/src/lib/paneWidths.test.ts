import { beforeEach, describe, expect, it } from "vitest";
import { clampPaneWidth, fitPaneWidths, loadPaneWidths, savePaneWidths } from "./paneWidths";

describe("pane widths", () => {
  beforeEach(() => window.localStorage.clear());

  it("leaves an undragged pane to the stylesheet", () => {
    expect(fitPaneWidths({}, "wide", 1600, false)).toEqual({ rail: undefined, right: undefined });
  });

  it("draws each kind of right panel at its own width", () => {
    const stored = { context: 300, wide: 600 };
    expect(fitPaneWidths(stored, "context", 1600, false).right).toBe(300);
    expect(fitPaneWidths(stored, "wide", 1600, false).right).toBe(600);
    expect(fitPaneWidths(stored, "history", 1600, false).right).toBeUndefined();
  });

  it("keeps room for the editor when the window is smaller than the dragged widths", () => {
    const { rail, right } = fitPaneWidths({ rail: 480, wide: 900 }, "wide", 1300, false);
    expect(1300 - rail! - right!).toBeGreaterThanOrEqual(360);
  });

  it("gives a collapsed rail's room to the right panel", () => {
    const stored = { wide: 900 };
    expect(fitPaneWidths(stored, "wide", 1300, true).right).toBeGreaterThan(
      fitPaneWidths(stored, "wide", 1300, false).right!,
    );
  });

  it("never goes below a pane's minimum", () => {
    expect(clampPaneWidth("rail", 10, 1600, 340)).toBe(200);
    expect(clampPaneWidth("wide", 900, 700, 256)).toBe(320);
  });

  it("remembers widths and ignores a damaged record", () => {
    savePaneWidths({ rail: 300, wide: 500 });
    expect(loadPaneWidths()).toEqual({ rail: 300, wide: 500 });
    for (const bad of ["{", "null", '{"rail":"wide","other":3}']) {
      window.localStorage.setItem("linetta.workspace.paneWidths.v1", bad);
      expect(loadPaneWidths()).toEqual({});
    }
  });
});
