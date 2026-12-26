import { Schema } from "@tiptap/pm/model";
import { beforeEach, describe, expect, it } from "vitest";
import {
  describeCursor,
  readReadingPosition,
  resolveCursor,
  resolveLine,
  saveReadingPosition,
  textBlocks,
  type LineAnchor,
  type ReadingPosition,
} from "./readingPosition";

const schema = new Schema({
  nodes: {
    doc: { content: "paragraph+" },
    paragraph: { content: "text*" },
    text: {},
  },
});

const blocksOf = (...texts: string[]) =>
  textBlocks(schema.node("doc", null, texts.map((t) => schema.node("paragraph", null, t ? [schema.text(t)] : []))));

const lines = (blocks: ReturnType<typeof blocksOf>, from: number): LineAnchor[] =>
  blocks.slice(from).map(({ hash }, i) => ({ index: from + i, hash, offset: 0, y: i * 40 }));

describe("reading position after an edit", () => {
  const before = blocksOf("하나", "둘", "셋", "넷", "다섯");

  it("keeps the cursor in its sentence when paragraphs are added above", () => {
    const cursor = describeCursor(before, before[3].start + 1);
    const after = blocksOf("새 문단", "또 새 문단", "하나", "둘", "셋", "넷", "다섯");
    expect(resolveCursor(after, cursor)).toBe(after[5].start + 1);
  });

  it("finds the cursor's paragraph by its neighbours when it was rewritten itself", () => {
    const cursor = describeCursor(before, before[2].start + 1);
    const after = blocksOf("새 문단", "하나", "둘", "완전히 다른 문장", "넷", "다섯");
    expect(resolveCursor(after, cursor)).toBe(after[3].start + 1);
  });

  it("keeps the first line that survived at its own height", () => {
    const after = blocksOf("새 문단", "하나", "고친 둘", "셋", "넷", "다섯");
    expect(resolveLine(after, lines(before, 1))).toEqual({ pos: after[3].start, y: 40 });
  });

  it("is not pulled away by a repeated line", () => {
    const repeated = blocksOf("가", "……", "나", "……", "다", "라");
    const after = blocksOf("새 1", "새 2", "가", "……", "나", "……", "다", "라");
    expect(resolveLine(after, lines(repeated, 3))).toEqual({ pos: after[5].start, y: 0 });
  });

  it("falls back to the paragraph number, inside a shorter scene", () => {
    const after = blocksOf("전부", "새로 씀");
    expect(resolveLine(after, lines(before, 4))).toEqual({ pos: after[1].start, y: 0 });
    expect(resolveCursor(after, describeCursor(before, before[4].start + 2))).toBe(after[1].start + 2);
  });
});

describe("stored reading positions", () => {
  const position: ReadingPosition = { cursor: { index: 0, offset: 3, around: [] }, view: "top" };
  beforeEach(() => window.localStorage.clear());

  it("keeps each scene's own place", () => {
    saveReadingPosition("a", position);
    saveReadingPosition("b", { ...position, cursor: { index: 4, offset: 0, around: [] } });
    expect(readReadingPosition("a")).toEqual(position);
    expect(readReadingPosition("c")).toBeNull();
  });

  it("drops the scene left longest ago once there are too many", () => {
    for (let i = 0; i < 200; i++) saveReadingPosition(`s${i}`, position);
    saveReadingPosition("s0", position);
    saveReadingPosition("new", position);
    expect(readReadingPosition("s0")).not.toBeNull();
    expect(readReadingPosition("s1")).toBeNull();
  });

  it("ignores what it cannot read", () => {
    window.localStorage.setItem("linetta.readingPosition.v1", '[["a",{"view":1}],["b"],7]');
    expect(readReadingPosition("a")).toBeNull();
    window.localStorage.setItem("linetta.readingPosition.v1", "{oops");
    expect(readReadingPosition("a")).toBeNull();
  });
});
