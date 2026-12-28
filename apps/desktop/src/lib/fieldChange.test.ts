import { expect, it } from "vitest";
import { mergeAttributes } from "./fieldChange";

const rows = (o: Record<string, string>) => Object.entries(o).map(([key, value]) => ({ key, value }));

it("takes in what changed and keeps what the writer is typing", () => {
  const old = { 말투: "짧음", 나이: "17", 소속: "문파" };
  // 나이 is being edited, 소속 was taken out, and a new row is half typed.
  const draft = [{ key: "말투", value: "짧음" }, { key: "나이", value: "18" }, { key: "", value: "반쯤" }];
  expect(mergeAttributes(draft, old, { 말투: "반말", 나이: "20", 소속: "문파", 직업: "문하생" })).toEqual([
    { key: "말투", value: "반말" }, { key: "나이", value: "18" }, { key: "", value: "반쯤" }, { key: "직업", value: "문하생" },
  ]);
});

it("drops an attribute an undo took away again", () => {
  expect(mergeAttributes(rows({ 말투: "짧음", 직업: "문하생" }), { 말투: "짧음", 직업: "문하생" }, { 말투: "짧음" })).toEqual(rows({ 말투: "짧음" }));
});
