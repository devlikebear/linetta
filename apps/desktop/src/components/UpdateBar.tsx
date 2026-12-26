import { updatePercent } from "../hooks/useUpdateStatus";
import { useI18n } from "../lib/i18n";
import type { UpdateStatus } from "../lib/rpc";

export function UpdateBar({ status }: { status: UpdateStatus }) {
  const { t } = useI18n();
  const percent = updatePercent(status);
  return (
    <>
      <div className="update-progress-line">
        <span>{t("update.downloading")}</span>
        <span>{percent === null ? "" : `${percent}%`}</span>
      </div>
      <div
        className={`update-bar${percent === null ? " unknown" : ""}`}
        role="progressbar"
        aria-label={t("update.downloading")}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={percent ?? undefined}
      >
        <i style={percent === null ? undefined : { width: `${percent}%` }} />
      </div>
    </>
  );
}
