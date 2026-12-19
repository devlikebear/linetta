import { describe, expect, it } from "vitest";

import { diffParagraphs, type DiffBlock } from "./textDiff";

const changes = (blocks: DiffBlock[]) => blocks.flatMap((b) => (b.kind === "change" ? [b] : []));
const text = (p: { segments: { text: string }[] }) => p.segments.map((s) => s.text).join("");
const marked = (p: { segments: { text: string; changed: boolean }[] }) =>
  p.segments.filter((s) => s.changed).map((s) => s.text.trim());

describe("diffParagraphs", () => {
  it("marks only the words that changed inside a paragraph", () => {
    const blocks = diffParagraphs(
      ["첫 문단", "설화는 그 자리에 얼어붙었다", "끝 문단"],
      ["첫 문단", "설화는 그 자리에서 발을 멈췄다", "끝 문단"],
    );
    expect(blocks.map((b) => b.kind)).toEqual(["same", "change", "same"]);
    const [change] = changes(blocks);
    expect(change.at).toBe(2);
    expect(marked(change.before[0])).toEqual(["자리에 얼어붙었다"]);
    expect(marked(change.after[0])).toEqual(["자리에서 발을 멈췄다"]);
    expect(text(change.after[0])).toBe("설화는 그 자리에서 발을 멈췄다");
  });

  it("leaves a rewritten paragraph unmarked", () => {
    const [change] = changes(diffParagraphs(["완전히 다른 옛 문장이다"], ["새로 쓴 글에는 겹치는 말이 없었다"]));
    expect(marked(change.before[0])).toEqual([]);
    expect(marked(change.after[0])).toEqual([]);
  });

  it("numbers added, removed, split and merged paragraphs on their own side", () => {
    const [added] = changes(diffParagraphs(["가", "나"], ["가", "새 문단", "나"]));
    expect(added.before).toEqual([]);
    expect(added.after.map((p) => p.n)).toEqual([2]);

    const [removed] = changes(diffParagraphs(["가", "지울 문단", "나"], ["가", "나"]));
    expect(removed.before.map((p) => p.n)).toEqual([2]);
    expect(removed.after).toEqual([]);
    expect(removed.at).toBe(2);

    const [split] = changes(diffParagraphs(["가", "하나 둘 셋 넷", "나"], ["가", "하나 둘", "셋 넷", "나"]));
    expect(split.after.map((p) => p.n)).toEqual([2, 3]);
    expect(split.after.flatMap(marked)).toEqual([]);

    const [merged] = changes(diffParagraphs(["하나 둘", "셋 넷"], ["하나 둘 셋 넷"]));
    expect(merged.before.map((p) => p.n)).toEqual([1, 2]);
  });

  it("keeps neighbouring edited paragraphs apart", () => {
    const blocks = changes(diffParagraphs(
      ["설화는 문을 천천히 열었다", "백호가 낮게 으르렁거리며 다가왔다", "사라질 짧은 문장"],
      ["설화는 문을 벌컥 열었다", "백호가 낮게 울며 다가왔다"],
    ));
    expect(blocks.map((b) => [b.before.map((p) => p.n), b.after.map((p) => p.n)])).toEqual([
      [[1], [1]], [[2], [2]], [[3], []],
    ]);
    expect(blocks.map((b) => b.at)).toEqual([1, 2, 3]);
  });

  it("handles empty and identical texts", () => {
    expect(diffParagraphs([], [])).toEqual([]);
    expect(changes(diffParagraphs(["가", "나"], ["가", "나"]))).toEqual([]);
    expect(changes(diffParagraphs([], ["가"]))[0].after).toHaveLength(1);
    expect(changes(diffParagraphs(["가"], []))[0].before).toHaveLength(1);
  });

  it("compares a whole rewritten 20,000-character episode quickly", () => {
    const episode = (seed: string) =>
      Array.from({ length: 400 }, (_, i) => Array.from({ length: 12 }, (_, w) => `${seed}${i * w}`).join(" "));
    const started = performance.now();
    expect(changes(diffParagraphs(episode("가"), episode("나"))).length).toBeGreaterThan(0);
    expect(performance.now() - started).toBeLessThan(2000);
  });
});
