import { describe, expect, it } from "vitest";
import { lastSentence } from "./lastSentence";

const doc = (...lines: string[]) =>
  JSON.stringify({ type: "doc", content: lines.map((text) => ({ type: "paragraph", content: text ? [{ type: "text", text }] : [] })) });

describe("lastSentence", () => {
  it("takes the last sentence and skips trailing blank paragraphs", () => {
    expect(lastSentence(doc("처음.", "비가 왔다. 그는 문을 닫았다.", ""))).toBe("그는 문을 닫았다.");
  });

  it("keeps a closing quote with its sentence, and an unfinished line whole", () => {
    expect(lastSentence(doc("“가자. 지금.”"))).toBe("지금.”");
    expect(lastSentence(doc("끝났다. 그리고 바다는"))).toBe("그리고 바다는");
  });

  it("shortens a very long line from its start", () => {
    const text = lastSentence(doc("가".repeat(200)));
    expect(text.startsWith("…")).toBe(true);
    expect(Array.from(text)).toHaveLength(91);
  });

  it("reads mentions as their names", () => {
    const json = JSON.stringify({ type: "doc", content: [{ type: "paragraph", content: [{ type: "mention", attrs: { label: "해인" } }, { type: "text", text: "은 웃었다." }] }] });
    expect(lastSentence(json)).toBe("해인은 웃었다.");
  });

  it("is empty for a blank or unreadable scene", () => {
    expect(lastSentence(undefined)).toBe("");
    expect(lastSentence(doc(""))).toBe("");
    expect(lastSentence("{")).toBe("");
  });
});
