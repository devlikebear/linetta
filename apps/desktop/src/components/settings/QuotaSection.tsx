import { useCallback, useEffect, useRef, useState } from "react";
import { useI18n } from "../../lib/i18n";
import { hasSubscription, isProviderReady, nameKeyFor, PROVIDER_ORDER } from "../../lib/providers";
import { providers as providersApi } from "../../lib/rpc";
import type { ProviderID, ProviderQuota } from "../../lib/types";
import { formatMoment, formatTokens, limitName, quotaLevel, remainingPercent, sortLimits } from "../../lib/usage";

/** What is left on every subscription the writer has set up, with when each
 *  limit resets and how much of it was Linetta's doing. A provider that cannot
 *  be asked is left out, and with none left the section is too. Codex is the
 *  exception: it has said nothing until it replies, which is not a failure and
 *  would look like one. */
export function QuotaSection() {
  const { t, language } = useI18n();
  const [ids, setIds] = useState<ProviderID[]>([]);
  /** null is an answer that could not be had. */
  const [quotas, setQuotas] = useState<Partial<Record<ProviderID, ProviderQuota | null>>>({});
  const [checking, setChecking] = useState(false);
  const mounted = useRef(true);

  // Each provider's row fills in as it answers: agy takes seconds, and the
  // others should not wait for it.
  const check = useCallback(async (list: ProviderID[], refresh: boolean) => {
    setChecking(true);
    await Promise.all(
      list.map((id) =>
        providersApi
          .quota(id, refresh)
          .catch(() => null)
          .then((quota) => {
            if (mounted.current) setQuotas((prev) => ({ ...prev, [id]: quota }));
          }),
      ),
    );
    if (mounted.current) setChecking(false);
  }, []);

  useEffect(() => {
    mounted.current = true;
    providersApi
      .list()
      .then((rows) => {
        if (!mounted.current) return;
        const list = PROVIDER_ORDER.map((p) => p.id).filter(
          (id) => hasSubscription(id) && isProviderReady(rows.find((row) => row.id === id)),
        );
        setIds(list);
        void check(list, false);
      })
      .catch(() => {});
    return () => {
      mounted.current = false;
    };
  }, [check]);

  const shown = ids.filter((id) => {
    const quota = quotas[id];
    return quota === undefined || (quota?.limits.length ?? 0) > 0 || (quota !== null && id === "openai-codex");
  });
  if (shown.length === 0) return null;

  return (
    <section className="settings-section" data-testid="quota-section">
      <h3>{t("settings.quota.title")}</h3>
      <p className="sd">{t("settings.quota.description")}</p>
      {shown.map((id) => {
        const quota = quotas[id];
        const limits = sortLimits(quota?.limits ?? []);
        return (
          <div className="set-row is-stacked" key={id} data-testid={`quota-${id}`}>
            <div className="quota-head">
              <span className="sk">{t(nameKeyFor(id))}</span>
              {limits.length > 0 && quota ? (
                <span className="sd">{t("settings.quota.checkedAt", { time: formatMoment(language, quota.checked_at) })}</span>
              ) : null}
            </div>
            {limits.length === 0 ? (
              <span className="sd">{t(quota ? "settings.quota.afterReply" : "settings.quota.checking")}</span>
            ) : (
              limits.map((limit) => {
                const percent = remainingPercent(limit);
                const name = limitName(t, limit);
                return (
                  <div className={`quota-limit is-${quotaLevel(limit)}`} key={name} data-testid="quota-limit">
                    <span className="quota-name">{name}</span>
                    <span
                      className="quota-track"
                      role="meter"
                      aria-label={name}
                      aria-valuemin={0}
                      aria-valuemax={100}
                      aria-valuenow={percent}
                    >
                      <span style={{ width: `${percent}%` }} />
                    </span>
                    <span className="quota-left">{t("quota.remaining", { percent })}</span>
                    <span className="quota-reset sd">
                      {limit.resets_at ? t("quota.resets", { time: formatMoment(language, limit.resets_at) }) : null}
                    </span>
                    {limit.spent === undefined ? null : (
                      <span className="quota-spent sd">
                        {t("settings.quota.spent", { tokens: formatTokens(language, limit.spent) })}
                      </span>
                    )}
                  </div>
                );
              })
            )}
          </div>
        );
      })}
      <button
        type="button"
        className="btn ghost sm"
        data-testid="quota-refresh"
        disabled={checking}
        onClick={() => void check(ids, true)}
      >
        {checking ? t("settings.quota.checking") : t("settings.quota.refresh")}
      </button>
    </section>
  );
}
