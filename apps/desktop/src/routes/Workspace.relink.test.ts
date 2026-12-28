import { expect, it } from "vitest";

import { readSource } from "../test/readSource";

/** Rebuilding the appearance index writes into the manuscript, so the order it
 *  goes in is what keeps the writer's text. Workspace.tsx is too large to
 *  mount; Workspace.saveContract.test.ts has the reasons. */
it("saves, shows what will change, asks, and only then rebuilds and reloads", async () => {
  const src = await readSource("routes/Workspace.tsx");
  const start = src.indexOf("const rebuildAppearanceIndex = useCallback(");
  const body = src.slice(start, src.indexOf("const handleSceneTitleCommit", start));
  const order = [
    "await saved();", "relinkPreview(projectId)", "await confirmDialog(", "setEditable(false",
    "await saved();", "relinkWork(projectId, plan.versions)", "reloadSceneFromEngine(open)", "setEditable(wasEditable",
  ];
  let at = -1;
  for (const step of order) {
    at = body.indexOf(step, at + 1);
    expect(at, step).toBeGreaterThan(-1);
  }
  expect(body).toContain("unsavedScenesRef.current.size > 0");
  expect(src).toContain("onRebuildIndex={rebuildAppearanceIndex}");
});
