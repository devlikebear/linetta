import { describe, expect, it } from "vitest";

import type { MessageKey } from "./i18n";
import { translate } from "./i18n";
import { formatMoment, formatTokens, limitCovers, limitName, quotaLevel, remainingPercent, sortLimits, totalInput } from "./usage";

const ko = (key: MessageKey, values?: Record<string, string | number>) => translate("ko", key, values);

describe("token counts", () => {
  it("adds the cache a provider reports apart from input", () => {
    expect(totalInput({ input: 4, cache_read: 12000, cache_write: 800 })).toBe(12804);
    expect(totalInput({ input: 500 })).toBe(500);
  });

  it("reads in the app's language", () => {
    expect(formatTokens("ko", 12804)).toBe("1.3만");
    expect(formatTokens("en", 12804)).toBe("12.8K");
  });
});

describe("limits", () => {
  it("rounds without calling a used limit full or a live one empty", () => {
    expect([0, 0.002, 0.5649, 0.998, 1].map((remaining) => remainingPercent({ remaining }))).toEqual([0, 1, 56, 99, 100]);
  });

  it("changes level at a quarter and at a tenth left", () => {
    expect([1, 0.26, 0.25, 0.11, 0.1, 0].map((remaining) => quotaLevel({ remaining }))).toEqual([
      "ok", "ok", "low", "low", "out", "out",
    ]);
  });

  it("names each window, and the models a limit is for", () => {
    const name = (window_minutes: number, model?: string) => limitName(ko, { window_minutes, model, remaining: 1 });
    expect([name(300), name(10080), name(10080, "Fable"), name(43200), name(60)]).toEqual([
      "5시간", "주간", "주간 · Fable", "30일", "1시간",
    ]);
  });

  it("puts the shortest window first and a model's own limit after everyone's", () => {
    const limits = [
      { window_minutes: 10080, model: "Fable", remaining: 1 },
      { window_minutes: 10080, remaining: 1 },
      { window_minutes: 300, remaining: 1 },
    ];
    expect(sortLimits(limits).map((l) => limitName(ko, l))).toEqual(["5시간", "주간", "주간 · Fable"]);
  });

  it("matches a model's limit to the model id in use", () => {
    const fable = { window_minutes: 10080, model: "Fable", remaining: 0 };
    expect(limitCovers(fable, "claude-fable-5-2")).toBe(true);
    expect(limitCovers(fable, "opus")).toBe(false);
    expect(limitCovers(fable, undefined)).toBe(false);
    expect(limitCovers({ window_minutes: 300, remaining: 0 }, undefined)).toBe(true);
  });

  it("dates a moment only when it is not today", () => {
    const now = new Date(2026, 11, 25, 11, 0).getTime();
    // How the time itself reads is the platform's ICU data to decide.
    const today = formatMoment("ko", new Date(2026, 11, 25, 14, 5).getTime(), now);
    expect(today).toContain("2:05");
    expect(today).not.toContain("25");
    expect(formatMoment("ko", new Date(2026, 11, 26, 23, 0).getTime(), now)).toContain("26");
  });
});
