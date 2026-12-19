import { describe, expect, it } from "vitest";
import { splitSentences, toReadable } from "./readableText";

describe("readable text", () => {
  it("splits Korean and Japanese sentences", () => {
    expect(splitSentences("서린이 칼을 든다. 석만종은 물러선다! 왜?")).toEqual(["서린이 칼을 든다.", "석만종은 물러선다!", "왜?"]);
    expect(splitSentences("彼は去った。雨が降る。")).toEqual(["彼は去った。", "雨が降る。"]);
  });

  it("does not split inside brackets and quotes, or at a decimal point", () => {
    expect(splitSentences("품삯(은 닷 냥. 석 달 이자)을 받는다. 끝.")).toEqual(["품삯(은 닷 냥. 석 달 이자)을 받는다.", "끝."]);
    expect(splitSentences("“간다. 막지 마.” 그가 말했다.")).toEqual(["“간다. 막지 마.” 그가 말했다."]);
    expect(splitSentences("분량은 1.5배다.")).toEqual(["분량은 1.5배다."]);
  });

  it("breaks a long paragraph up and marks its labels, keeping every word", () => {
    const source = `[환생 개편 계획] ${"서린은 젓가락으로 손목을 짚는다. ".repeat(10)}엔딩: 혈서를 띄운다.`;
    const readable = toReadable(source);
    expect(readable).toContain("**[환생 개편 계획]** 서린은");
    expect(readable).toContain("\n\n**엔딩** 혈서를 띄운다.");
    expect(readable.split("\n\n").length).toBe(11);
  });

  it("leaves a short paragraph whole and markdown alone", () => {
    expect(toReadable("간다. 온다.")).toBe("간다. 온다.");
    const md = "## 목표\n- 하나\n- 둘\n\n| a | b |\n|---|---|\n| 1 | 2 |";
    expect(toReadable(md)).toBe(md);
  });

  it("keeps plain line breaks apart", () => {
    expect(toReadable("첫 줄\n둘째 줄")).toBe("첫 줄\n\n둘째 줄");
  });
});
