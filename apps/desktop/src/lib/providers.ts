import type { MessageKey } from "./i18n";
import type { ProviderID, ProviderStatus } from "./types";

/** The order the engine's providers.list returns, kept explicit so a control
 *  listing them does not silently reorder when a response is cached.
 *  labelKey is written as a literal (not a template string) so a typo fails
 *  type-checking instead of silently falling through at render time. Shared
 *  by the settings pane and the agent panel's picker, so the two can never
 *  name the same provider differently. */
export const PROVIDER_ORDER: { id: ProviderID; labelKey: MessageKey }[] = [
  { id: "linetta-trial", labelKey: "settings.providers.name.linetta-trial" },
  { id: "openai-codex", labelKey: "settings.providers.name.openai-codex" },
  { id: "anthropic", labelKey: "settings.providers.name.anthropic" },
  { id: "gemini-native", labelKey: "settings.providers.name.gemini-native" },
  { id: "openai", labelKey: "settings.providers.name.openai" },
  { id: "claude-code", labelKey: "settings.providers.name.claude-code" },
  { id: "antigravity", labelKey: "settings.providers.name.antigravity" },
];

/** Providers that run the writer's own CLI (Claude Code's `claude`,
 *  Antigravity's `agy`) rather than an API. */
export const isCliProvider = (id: ProviderID | undefined) => id === "claude-code" || id === "antigravity";

/** The providers this build actually offers, in PROVIDER_ORDER. The App Store
 *  and mobile builds cannot spawn a CLI and leave the CLI providers out of
 *  providers.list, so a control listing providers follows the rows rather
 *  than the full list. Before any rows have arrived, the CLIs are held back
 *  rather than shown and then taken away. */
export const offeredProviders = (rows: ProviderStatus[]) =>
  rows.length > 0
    ? PROVIDER_ORDER.filter((p) => rows.some((r) => r.id === p.id))
    : PROVIDER_ORDER.filter((p) => !isCliProvider(p.id));

/** Whether a provider takes an API key typed into the settings pane. Codex
 *  signs in through the browser, Claude Code and Antigravity through their own
 *  CLIs, and the trial through the Linetta Works connection. */
export const takesApiKey = (id: ProviderID) =>
  id !== "openai-codex" && !isCliProvider(id) && id !== "linetta-trial";

/** The Linetta trial: the site picks the model and every request spends the
 *  writer's trial tokens, so it has no model choice and no connection test. */
export const isTrial = (id: ProviderID | undefined) => id === "linetta-trial";

/** Providers used on a subscription with usage limits, which the engine can
 *  report on (providers.quota). The rest are billed by the token. */
export const hasSubscription = (id: ProviderID | undefined) => id === "openai-codex" || isCliProvider(id);

/** The i18n key naming one provider, for interpolation into a sentence that
 *  has to say which company it means. */
export const nameKeyFor = (id: ProviderID): MessageKey =>
  PROVIDER_ORDER.find((p) => p.id === id)!.labelKey;

/** Whether the agent can start a turn on this provider: a credential and the
 *  writer's consent to send it manuscript text. The engine refuses a turn
 *  without either (provider_not_configured / provider_consent_required), so
 *  anything that offers a provider to talk to checks the same two fields. */
export const isProviderReady = (row: ProviderStatus | undefined): boolean =>
  Boolean(row?.configured && row?.consented);
