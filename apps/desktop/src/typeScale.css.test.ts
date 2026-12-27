import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

const root = __dirname;
const sheets = (readdirSync(root, { recursive: true }) as string[])
  .filter((f) => f.endsWith(".css"))
  .map((f) => ({ f, css: readFileSync(join(root, f), "utf8").replace(/\/\*[\s\S]*?\*\//g, "") }));

describe("type scale", () => {
  it("keeps small text on the shared size tokens", () => {
    const stray = sheets.flatMap(({ f, css }) =>
      [...css.matchAll(/font-size:\s*(\d+(?:\.\d+)?)px/g)]
        .filter((m) => Number(m[1]) < 14 || !Number.isInteger(Number(m[1])))
        .map((m) => `${f}: ${m[0]}`),
    );
    expect(stray).toEqual([]);
  });

  it("lets the manuscript column shrink instead of pushing the panel off the window", () => {
    const app = sheets.find((s) => s.f === "App.css")!.css;
    expect(app).toMatch(/\.workspace\s*\{[^}]*minmax\(0,\s*1fr\)/);
  });
});
