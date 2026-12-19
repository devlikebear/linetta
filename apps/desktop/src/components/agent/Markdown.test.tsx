import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { AgentCitation } from "../../lib/types";
import { Markdown } from "./Markdown";

function strongTexts(container: HTMLElement) {
  return Array.from(container.querySelectorAll("strong")).map((el) => el.textContent);
}

describe("Markdown", () => {
  // CommonMark does not treat a closing ** as right-flanking when it follows
  // punctuation and precedes a letter, which is every particle attached to a
  // bold phrase ending in ) or 」.
  it.each([
    ["Korean after ASCII punctuation", "**백가 선대(설화의 할아버지)**이고", "백가 선대(설화의 할아버지)", "이고"],
    ["Korean after a quote", '**"설화"**는 떠났다', '"설화"', "는 떠났다"],
    ["Japanese after a full-width paren", "**百家の先代(祖父)**です", "百家の先代(祖父)", "です"],
    ["Japanese after a corner bracket", "**「説話」**は去った", "「説話」", "は去った"],
    ["Japanese after a full stop", "**これは重要。**次に進む", "これは重要。", "次に進む"],
  ])("renders bold closed before CJK text: %s", (_name, source, bold, rest) => {
    const { container } = render(<Markdown text={source} />);

    expect(strongTexts(container)).toEqual([bold]);
    expect(container.textContent).toBe(`${bold}${rest}`);
  });

  it("renders bold opened after CJK text", () => {
    const { container } = render(<Markdown text="그는**(설화의 할아버지)** 이고 彼は**「説話」** です" />);

    expect(strongTexts(container)).toEqual(["(설화의 할아버지)", "「説話」"]);
  });

  it("renders italic closed before CJK text", () => {
    const { container } = render(<Markdown text="*(祖父)*です" />);

    expect(container.querySelector("em")?.textContent).toBe("(祖父)");
  });

  it("still renders ordinary bold", () => {
    const { container } = render(<Markdown text="An **ordinary** word and **word**." />);

    expect(strongTexts(container)).toEqual(["ordinary", "word"]);
  });

  it("keeps the Latin flanking rules", () => {
    const { container } = render(<Markdown text="2 * 3 * 4 and **(word)**next" />);

    expect(strongTexts(container)).toEqual([]);
    expect(container.textContent).toBe("2 * 3 * 4 and **(word)**next");
  });

  it("leaves code spans and fenced code untouched", () => {
    const source = "`**(할아버지)**이고`\n\n```\n**「説話」**は\n```";
    const { container } = render(<Markdown text={source} />);

    expect(strongTexts(container)).toEqual([]);
    expect(Array.from(container.querySelectorAll("code")).map((el) => el.textContent?.trim())).toEqual([
      "**(할아버지)**이고",
      "**「説話」**は",
    ]);
  });

  it("renders tables and lists, the table in its own scroll box", () => {
    const { container } = render(
      <Markdown text={"| 화 | 상태 |\n|---|---|\n| 1화 | ✅ 완료 |\n\n- 하나\n- 둘\n\n- [x] 끝"} />,
    );

    expect(container.querySelector(".agent-table > table th")?.textContent).toBe("화");
    expect(container.querySelectorAll("td")[1]?.textContent).toBe("✅ 완료");
    expect(container.querySelector("li")?.textContent?.trim()).toBe("하나");
    expect(container.querySelector<HTMLInputElement>("input[type=checkbox]")?.checked).toBe(true);
  });

  it("renders the HTML a model mixes into its markdown", () => {
    const { container } = render(
      <Markdown
        text={"| 화 | 메모 |\n|---|---|\n| 1화 | 첫 줄<br>둘째 줄 |\n\n<details><summary>근거</summary>\n\n**본문**\n\n</details>\n\n<table><tr><td>셀</td></tr></table>\n\n<mark>강조</mark>"}
      />,
    );

    expect(container.querySelector("td br")).not.toBeNull();
    expect(container.querySelector("details > summary")?.textContent).toBe("근거");
    expect(container.querySelector("details strong")?.textContent).toBe("본문");
    expect(container.querySelectorAll(".agent-table")).toHaveLength(2);
    expect(container.querySelector("mark")?.textContent).toBe("강조");
    expect(container.textContent).not.toContain("<");
  });

  it("drops what could script, style or load from outside the reply", () => {
    const { container } = render(
      <Markdown
        text={'<script>alert(1)</script><style>body{display:none}</style>\n\n<p onclick="x()" style="position:fixed" class="modal">글</p>\n\n<iframe src="https://e.test"></iframe><img src="https://e.test/a.png" alt="그림">\n\n<a href="javascript:alert(1)">링크</a>'}
      />,
    );

    expect(container.querySelector("script, style, iframe, img")).toBeNull();
    expect(container.textContent).not.toMatch(/alert|display/);
    const p = Array.from(container.querySelectorAll("p")).find((el) => el.textContent === "글");
    expect(p?.getAttributeNames()).toEqual([]);
    expect(container.querySelector("a")?.hasAttribute("href")).toBe(false);
    expect(container.textContent).toContain("그림");
  });

  it("keeps Korean text in angle brackets", () => {
    const { container } = render(<Markdown text="<화산귀환>과 3 < 5" />);

    expect(container.textContent).toBe("<화산귀환>과 3 < 5");
  });

  it("turns only checked sources into chips", () => {
    const citation = { n: 1 } as AgentCitation;
    const { container } = render(<Markdown text={'앞[1] 뒤[2] <cite data-cite="3">셋</cite>'} citations={[citation]} />);

    expect(container.querySelectorAll(".agent-cite")).toHaveLength(1);
    expect(container.textContent).toContain("[2]");
  });

  it("reads a single tilde as a range, not strikethrough", () => {
    const { container } = render(<Markdown text="5~9화와 12~13화, ~~취소~~" />);

    expect(container.textContent).toBe("5~9화와 12~13화, 취소");
    expect(Array.from(container.querySelectorAll("del")).map((el) => el.textContent)).toEqual(["취소"]);
  });
});
