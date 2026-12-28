import { expect, it, vi } from "vitest";
import { getSchema } from "@tiptap/core";
import StarterKit from "@tiptap/starter-kit";
import { revertBlock, weekday, idleBackup, parkSidePane } from "./writerTools";
import { diffParagraphs } from "./textDiff";

const schema = getSchema([StarterKit]);
const doc = (lines: string[]) => schema.nodeFromJSON({
  type: "doc",
  content: lines.map(text => ({ type: "paragraph", content: text ? [{ type: "text", text }] : [] })),
});

function change(before: string[], after: string[]) {
  const block = diffParagraphs(before, after).find(b => b.kind === "change");
  if (!block || block.kind !== "change") throw new Error("Expected a change");
  return block;
}

it("reverts only one change and preserves blank paragraphs", () => {
  const before = ["old", "keep", "also old"];
  const after = ["new", "keep", "also new"];
  const block = change(before, after);
  const current = doc(["new", "", ...after.slice(1)]);
  expect(revertBlock(current, doc(before), before, after, block)?.toJSON())
    .toEqual(doc(["old", "", "keep", "also new"]).toJSON());
  expect(revertBlock(doc(["typed"]), doc(before), before, after, block)).toBeNull();
});

it.each([
  [["A", "B"], ["A"]],
  [["A"], ["A", "B"]],
  [["A", "B"], ["B"]],
])("restores insertions and deletions", (before, after) => {
  expect(revertBlock(doc(after), doc(before), before, after, change(before, after))?.eq(doc(before))).toBe(true);
});

it("restores a deleted scene without an extra empty starter paragraph", () => {
  const block = change(["old"], []);
  expect(revertBlock(doc([""]), doc(["old"]), ["old"], [], block)?.eq(doc(["old"]))).toBe(true);
});

it("restores original marks and keeps current marks outside the change", () => {
  const bold = (text: string) => schema.node("paragraph", null, schema.text(text, [schema.mark("bold")]));
  const before = ["old", "keep"];
  const after = ["new", "keep"];
  const current = schema.node("doc", null, [doc(after).child(0), bold("keep")]);
  const original = schema.node("doc", null, [bold("old"), doc(before).child(1)]);
  const next = revertBlock(current, original, before, after, change(before, after));
  expect(next?.child(0).eq(bold("old"))).toBe(true);
  expect(next?.child(1)).toBe(current.child(1));
});

it("uses day one and wraps backwards", () => {
  expect(weekday(1, "6", "ko")).toBe("토");
  expect(weekday(2, "6", "ko")).toBe("일");
  expect(weekday(0, "0", "ko")).toBe("토");
  expect(weekday(1, "", "ko")).toBe("");
});

it("coalesces saves and drains on leave", async () => {
  vi.useFakeTimers();
  try {
    const run = vi.fn().mockResolvedValue(undefined);
    const backup = idleBackup(run);
    backup.touch();
    backup.touch();
    await vi.advanceTimersByTimeAsync(30000);
    expect(run).toHaveBeenCalledTimes(1);
    backup.touch();
    await backup.flush();
    await backup.flush();
    expect(run).toHaveBeenCalledTimes(2);
  } finally {
    vi.useRealTimers();
  }
});

it("parks the reference pane only while the inspector needs its space", () => {
  expect(parkSidePane(true, false)).toBe(true);
  expect(parkSidePane(false, false)).toBe(false);
  expect(parkSidePane(true, true)).toBe(false);
});
