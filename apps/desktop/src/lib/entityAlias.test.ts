import { describe, expect, it } from "vitest";
import { matchedAlias, parseAliases } from "./entityAlias";

describe("matchedAlias", () => {
  const entity = { name: "강태오", aliases: ["검은 늑대", "늑대", "Wolf"] };
  it("names the alias only when the name does not match", () => {
    expect(matchedAlias(entity, "태오")).toBeUndefined();
    expect(matchedAlias(entity, "")).toBeUndefined();
    expect(matchedAlias(entity, "늑대")).toBe("늑대");
    expect(matchedAlias(entity, "wol")).toBe("Wolf");
  });
});

it("reads aliases typed with any comma, once each", () => {
  expect(parseAliases(" 태오, 검은 늑대、태오，, ")).toEqual(["태오", "검은 늑대"]);
});
