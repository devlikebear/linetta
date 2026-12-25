import { useEffect, useRef, useState } from "react";
import { useI18n } from "../../lib/i18n";
import { nameKeyFor } from "../../lib/providers";
import { providers as providersApi } from "../../lib/rpc";
import type { ProviderID, ProviderQuota } from "../../lib/types";
import { formatMoment, limitCovers, limitName, quotaLevel, remainingPercent, sortLimits } from "../../lib/usage";
import "./QuotaGauge.css";

/** What is left of the subscription the next turn spends, under the picker
 *  that chooses it. Renders nothing until the engine knows, and nothing when it
 *  cannot find out: a gauge is not worth an error in the conversation.
 *
 *  The panel mounts it with the provider's id as its key, so a gauge never
 *  shows one account's numbers under another's name. */
export function QuotaGauge({
  provider,
  model,
  turns,
}: {
  provider: ProviderID;
  model?: string;
  /** Goes up when a turn ends, which is when the numbers have moved. */
  turns: number;
}) {
  const { t, language } = useI18n();
  const [quota, setQuota] = useState<ProviderQuota | null>(null);
  const [again, setAgain] = useState(0);
  const askedForTurn = useRef(turns);

  useEffect(() => {
    let stale = false;
    const refresh = askedForTurn.current !== turns;
    askedForTurn.current = turns;
    providersApi
      .quota(provider, refresh)
      .then((next) => {
        if (!stale) setQuota(next);
      })
      .catch(() => {
        if (!stale) setQuota(null);
      });
    return () => {
      stale = true;
    };
  }, [provider, turns, again]);

  // The account is used elsewhere too, so coming back to the window asks
  // again. The engine answers from its cache when it asked recently.
  useEffect(() => {
    const ask = () => setAgain((n) => n + 1);
    window.addEventListener("focus", ask);
    return () => window.removeEventListener("focus", ask);
  }, []);

  // A limit that resets while the panel sits open would keep its old number.
  const limits = sortLimits((quota?.limits ?? []).filter((l) => limitCovers(l, model)));
  const nextReset = Math.min(...limits.map((l) => l.resets_at ?? Infinity));
  useEffect(() => {
    if (!Number.isFinite(nextReset)) return;
    const timer = setTimeout(() => setAgain((n) => n + 1), Math.max(nextReset - Date.now(), 0) + 1000);
    return () => clearTimeout(timer);
  }, [nextReset]);

  if (!quota || limits.length === 0) return null;
  const hint = t("quota.hint", {
    provider: t(nameKeyFor(provider)),
    time: formatMoment(language, quota.checked_at),
  });
  return (
    <div className="agent-quota" role="group" aria-label={t("quota.label")} title={hint} data-testid="agent-quota">
      {limits.map((limit) => {
        const percent = remainingPercent(limit);
        const level = quotaLevel(limit);
        const name = limitName(t, limit);
        return (
          <span key={name} className={`agent-quota-item is-${level}`} data-testid="agent-quota-item">
            <span className="agent-quota-name">{name}</span>
            <span
              className="agent-quota-track"
              role="meter"
              aria-label={name}
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={percent}
            >
              <span style={{ width: `${percent}%` }} />
            </span>
            <span className="agent-quota-left">{t("quota.remaining", { percent })}</span>
            {/* Said only once it matters: a writer running out needs to know
                how long, and the rest of the time it is noise. */}
            {level !== "ok" && limit.resets_at ? (
              <span className="agent-quota-reset">{t("quota.resets", { time: formatMoment(language, limit.resets_at) })}</span>
            ) : null}
          </span>
        );
      })}
    </div>
  );
}
