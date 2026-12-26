import { describe, expect, it } from "vitest";

import { readSource } from "../test/readSource";

const workspace = () => readSource("routes/Workspace.tsx");

// Workspace.tsx is too large to mount; see Workspace.agentPanel.test.ts.
describe("Workspace reading mode wiring", () => {
  it("is reached from the top bar, the palette and Cmd+Shift+E", async () => {
    const src = await workspace();
    expect(src).toContain('data-testid="ws-tool-reading"');
    expect(src).toContain('id: "toggle-reading"');
    expect(src).toContain('e.shiftKey && e.code === "KeyE"');
  });

  it("locks the scene, its title and ZEN together", async () => {
    const src = await workspace();
    expect(src.match(/readOnly=\{reading\}/g)?.length).toBe(2);
    expect(src).toContain("reading={reading}");
  });

  it("offers no insertion at a cursor the reader cannot type at", async () => {
    const src = await workspace();
    expect(src.match(/&& !reading \? insertIllustration : undefined/g)?.length).toBe(2);
  });
});
