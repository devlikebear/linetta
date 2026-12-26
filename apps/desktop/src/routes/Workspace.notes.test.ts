import { describe, expect, it } from "vitest";

import { readSource } from "../test/readSource";

const workspace = () => readSource("routes/Workspace.tsx");

// Workspace.tsx is too large to mount; see Workspace.agentPanel.test.ts.
describe("Workspace note wiring", () => {
  it("shows the scene's notes in the editor and in ZEN", async () => {
    expect((await workspace()).match(/notes=\{sceneNotes\}/g)?.length).toBe(2);
  });

  it("records moved passages on every save and on the way in and out of ZEN", async () => {
    const src = await workspace();
    expect(src.match(/moveNotes\(notePositions\)/g)?.length).toBe(2);
    expect(src).toContain("moveNotes(editorRef.current?.notePositions() ?? [])");
    expect(src).toContain("moveNotes(zenEditorRef.current?.notePositions() ?? [])");
  });

  it("adds a note by key position, so a Korean input source works", async () => {
    expect(await workspace()).toContain('e.shiftKey && e.code === "KeyM"');
  });
});
