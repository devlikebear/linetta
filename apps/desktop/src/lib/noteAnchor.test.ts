import { getSchema } from "@tiptap/core";
import StarterKit from "@tiptap/starter-kit";
import { describe, expect, it } from "vitest";

import { describeNotePosition, findNotePosition, noteText, sentenceAt } from "./noteAnchor";
import { paragraphRanges } from "./paragraphRanges";

const schema = getSchema([StarterKit.configure({})]);
function scene(...paragraphs: string[]) {
  const doc = schema.nodeFromJSON({
    type: "doc",
    content: paragraphs.map((text) => ({ type: "paragraph", ...(text ? { content: [{ type: "text", text }] } : {}) })),
  });
  const ranges = paragraphRanges(doc);
  return { doc, ranges, text: noteText(ranges), words: (r: { from: number; to: number } | null) => r && doc.textBetween(r.from, r.to, "|") };
}

/** The position of the nth time `words` appear. */
function pick(s: ReturnType<typeof scene>, words: string, nth = 0) {
  let at = -1;
  for (let i = 0; i <= nth; i++) at = s.text.all.text.indexOf(words, at + 1);
  return describeNotePosition(s.text, s.text.all.starts[at], s.text.all.ends[at + words.length - 1])!;
}

describe("note anchors", () => {
  it("tells repeats of the same words apart", () => {
    const s = scene("그는 웃었다. 그녀도 웃었다.", "모두 웃었다.");
    const second = pick(s, "웃었다", 1);
    expect(second.paragraph).toBe(1);
    const found = findNotePosition(s.text, second)!;
    expect(found.from).toBe(s.text.all.starts[s.text.all.text.indexOf("웃었다", 6)]);
  });

  it("follows its passage through a rewritten document", () => {
    const note = pick(scene("비가 왔다.", "창가에 앉은 남자가 고개를 들었다."), "남자가 고개를 들었다");
    const after = scene("새 문단이다.", "비가 그쳤다.", "창가에 앉은 남자가 고개를 들었다.");
    expect(after.words(findNotePosition(after.text, note))).toBe("남자가 고개를 들었다");
  });

  it("does not settle for the same short word elsewhere", () => {
    const note = pick(scene("민호가 문을 닫았다."), "문을");
    const after = scene("비가 왔다.", "수진은 창문을 보았다.");
    expect(findNotePosition(after.text, note)).toBeNull();
  });

  it("covers a passage across paragraphs and leaves the edges' spaces out", () => {
    const s = scene("첫 문장.", "둘째 문장.");
    const position = describeNotePosition(s.text, 0, s.doc.content.size)!;
    expect(position).toEqual({ quote: "첫 문장. 둘째 문장.", prefix: "", paragraph: 1 });
    expect(s.words(findNotePosition(s.text, position))).toBe("첫 문장.|둘째 문장.");
  });

  it("takes the sentence at the cursor, and nothing on an empty line", () => {
    const s = scene("첫 문장. “둘째 문장?” 셋째 문장", "", "끝.");
    const at = (words: string) => s.text.all.starts[s.text.all.text.indexOf(words)];
    expect(s.words(sentenceAt(s.ranges, at("둘째") + 1))).toBe("“둘째 문장?”");
    expect(s.words(sentenceAt(s.ranges, at("셋째") + 1))).toBe("셋째 문장");
    expect(sentenceAt(s.ranges, s.ranges[0].to + 2)).toBeNull();
  });
});
