import { useState } from "react";

import { useUpdateRestart } from "../../hooks/useUpdateRestart";
import { useUpdateStatus } from "../../hooks/useUpdateStatus";
import { useI18n } from "../../lib/i18n";
import { updateCheck, updateDownload, updateSetAuto, type UpdateStatus } from "../../lib/rpc";
import { UpdateBar } from "../UpdateBar";
import "../UpdateNotice.css";

/** App updates: which version this is, whether new ones go in by themselves,
 *  and the one that is waiting. Hidden where a store does the updating. */
export function UpdateSection() {
  const [status, setStatus] = useUpdateStatus();
  return status && <UpdatePane status={status} onStatus={setStatus} />;
}

function UpdatePane({
  status,
  onStatus,
}: {
  status: UpdateStatus;
  onStatus: (status: UpdateStatus) => void;
}) {
  const { t } = useI18n();
  const { restart, restarting } = useUpdateRestart(status.current);
  const [error, setError] = useState<string | null>(null);

  const { phase } = status;
  const version = status.version ?? "";
  const toggle = async () => {
    setError(null);
    try {
      onStatus(await updateSetAuto(!status.auto));
    } catch (e) {
      setError(String(e));
    }
  };

  return (
    <section className="settings-section" data-testid="update-section">
      <h3>{t("update.settingsTitle")}</h3>
      <div className="set-row">
        <span className="sk-wrap">
          <span className="sk">Linetta {status.current}</span>
          <span className="sd">
            {phase === "ready"
              ? t("update.ready", { version })
              : phase === "available"
                ? t("update.available", { version })
                : phase === "up_to_date"
                  ? t("update.upToDate")
                  : phase === "unsupported"
                    ? t("update.unsupportedDetail")
                    : t("update.settingsSchedule")}
          </span>
        </span>
        {phase === "ready" ? (
          <button type="button" className="btn sm" disabled={restarting} onClick={() => void restart()}>
            {t("update.restart")}
          </button>
        ) : phase === "available" ? (
          <button type="button" className="btn sm" onClick={() => void updateDownload()}>
            {t("update.download")}
          </button>
        ) : phase !== "unsupported" && phase !== "downloading" ? (
          <button
            type="button"
            className="btn sm ghost"
            disabled={phase === "checking"}
            onClick={() => void updateCheck()}
          >
            {t(phase === "checking" ? "update.checking" : "update.check")}
          </button>
        ) : null}
      </div>
      {phase === "downloading" && (
        <div className="update-settings-progress"><UpdateBar status={status} /></div>
      )}
      {phase !== "unsupported" && (
        <button
          type="button"
          className="set-row set-row-btn"
          role="switch"
          aria-checked={status.auto}
          onClick={() => void toggle()}
          data-testid="update-auto"
        >
          <span className="sk-wrap">
            <span className="sk">{t("update.auto")}</span>
            <span className="sd">
              {t(status.applies_on_quit ? "update.autoDescription" : "update.autoDescriptionManual")}
            </span>
          </span>
          <span className={`switch${status.auto ? " on" : ""}`} />
        </button>
      )}
      {error && <p className="settings-error">{error}</p>}
    </section>
  );
}
