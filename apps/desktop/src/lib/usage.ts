import type { AppLanguage, ProviderQuotaLimit } from "./types";
import type { MessageKey } from "./i18n";

type Translate = (key: MessageKey, values?: Record<string, string | number>) => string;

/** A token count short enough to compare at a glance ("1.3만", "12.8K"). */
export function formatTokens(language: AppLanguage, n: number): string {
  return new Intl.NumberFormat(language, { notation: "compact", maximumFractionDigits: 1 }).format(n);
}

/** Everything a request sent. Anthropic and Google count the part read from or
 *  written to their cache apart from `input`, so `input` alone can read as a
 *  handful of tokens on a turn that sent a hundred thousand. OpenAI counts it
 *  inside and reports no cache fields. */
export function totalInput(usage: { input: number; cache_read?: number; cache_write?: number }): number {
  return usage.input + (usage.cache_read ?? 0) + (usage.cache_write ?? 0);
}

/** The share left as a whole percent. Only an empty limit reads 0 and only an
 *  untouched one 100, whatever rounding says. */
export function remainingPercent(limit: Pick<ProviderQuotaLimit, "remaining">): number {
  const percent = Math.round(limit.remaining * 100);
  if (percent <= 0) return limit.remaining > 0 ? 1 : 0;
  if (percent >= 100) return limit.remaining < 1 ? 99 : 100;
  return percent;
}

/** How close a limit is to stopping the writer: the gauge changes colour at a
 *  quarter left and again at a tenth. */
export function quotaLevel(limit: Pick<ProviderQuotaLimit, "remaining">): "ok" | "low" | "out" {
  if (limit.remaining <= 0.1) return "out";
  return limit.remaining <= 0.25 ? "low" : "ok";
}

const FIVE_HOURS = 5 * 60;
const DAY = 24 * 60;

/** "5시간", "주간", or a length no provider uses today said plainly. */
export function windowName(t: Translate, minutes: number): string {
  if (minutes === FIVE_HOURS) return t("quota.window.5h");
  if (minutes === 7 * DAY) return t("quota.window.weekly");
  if (minutes >= DAY) return t("quota.window.days", { n: Math.round(minutes / DAY) });
  return t("quota.window.hours", { n: Math.max(1, Math.round(minutes / 60)) });
}

export function limitName(t: Translate, limit: ProviderQuotaLimit): string {
  const window = windowName(t, limit.window_minutes);
  return limit.model ? t("quota.model", { window, model: limit.model }) : window;
}

/** A moment near now: the time alone today, with the date on another day. */
export function formatMoment(language: AppLanguage, at: number, now = Date.now()): string {
  const sameDay = new Date(at).toDateString() === new Date(now).toDateString();
  return new Intl.DateTimeFormat(language, {
    ...(sameDay ? {} : { month: "short", day: "numeric", weekday: "short" }),
    hour: "numeric",
    minute: "2-digit",
  }).format(at);
}

/** Shortest window first, and a limit on some models after the one on all. */
export function sortLimits(limits: ProviderQuotaLimit[]): ProviderQuotaLimit[] {
  return [...limits].sort(
    (a, b) => a.window_minutes - b.window_minutes || (a.model ?? "").localeCompare(b.model ?? ""),
  );
}

/** Whether a limit stands in the way of `model`. The provider names a family
 *  ("Fable") and the setting holds an id ("claude-fable-5-2"). */
export function limitCovers(limit: ProviderQuotaLimit, model: string | undefined): boolean {
  return !limit.model || (model ?? "").toLowerCase().includes(limit.model.toLowerCase());
}
