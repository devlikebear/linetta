import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { usePaneWidths } from "../hooks/usePaneWidths";
import { loadPaneWidths } from "../lib/paneWidths";
import { PaneResizer } from "./PaneResizer";

function Layout() {
  const panes = usePaneWidths("wide", false);
  return (
    <div data-testid="body" style={panes.style}>
      <PaneResizer side="rail" size={panes.rail} label="rail" title="" />
      <PaneResizer side="right" size={panes.right} label="right" title="" />
    </div>
  );
}

const user = (side: string) => screen.getByTestId("body").style.getPropertyValue(`--${side}-user`);
const handle = (side: string) => screen.getByTestId(`pane-resizer-${side}`);

function drag(side: string, from: number, to: number) {
  fireEvent.pointerDown(handle(side), { button: 0, clientX: from });
  fireEvent.pointerMove(handle(side), { clientX: to });
  fireEvent.pointerUp(handle(side));
}

describe("PaneResizer", () => {
  beforeEach(() => {
    window.localStorage.clear();
    window.innerWidth = 1600;
  });

  it("widens each pane toward the editor and remembers it", () => {
    render(<Layout />);
    drag("rail", 256, 316);
    drag("right", 1180, 1080);

    expect(user("rail")).toBe("316px");
    expect(user("right")).toBe("520px");
    expect(loadPaneWidths()).toEqual({ rail: 316, wide: 520 });
  });

  it("draws during the drag but stores only on release", () => {
    render(<Layout />);
    fireEvent.pointerDown(handle("rail"), { button: 0, clientX: 256 });
    fireEvent.pointerMove(handle("rail"), { clientX: 300 });

    expect(user("rail")).toBe("300px");
    expect(loadPaneWidths()).toEqual({});
  });

  it("does not pin a width on a plain click", () => {
    render(<Layout />);
    fireEvent.pointerDown(handle("rail"), { button: 0, clientX: 256 });
    fireEvent.pointerUp(handle("rail"));

    expect(loadPaneWidths()).toEqual({});
  });

  it("moves with the arrow keys and resets on double click", () => {
    render(<Layout />);
    fireEvent.keyDown(handle("right"), { key: "ArrowLeft" });
    expect(handle("right")).toHaveAttribute("aria-valuenow", "436");

    fireEvent.doubleClick(handle("right"));
    expect(handle("right")).toHaveAttribute("aria-valuenow", "420");
    expect(user("right")).toBe("");
    expect(loadPaneWidths()).toEqual({});
  });
});
