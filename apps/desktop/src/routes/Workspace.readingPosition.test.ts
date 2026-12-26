import { expect, it } from "vitest";

import { readSource } from "../test/readSource";

// Workspace.tsx is too large to mount; without this prop every scene change
// and every agent edit opens the editor at the bottom again.
it("tells the scene editor which scene's position to restore", async () => {
  expect(await readSource("routes/Workspace.tsx")).toContain("positionKey={load.node.id}");
});
