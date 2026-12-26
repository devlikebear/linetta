import { useCallback, useState } from "react";
import { useLocation } from "react-router-dom";

import { useToast } from "../components/ToastProvider";
import { saveBeforeRestart } from "../lib/beforeRestart";
import { useI18n } from "../lib/i18n";
import { updateRestart } from "../lib/rpc";
import { keepUpdateResume, takeUpdateResume } from "../lib/updateResume";

/** Restarts into the downloaded release: saves what is open first, and leaves
 *  a note so the new version opens where the writer was. */
export function useUpdateRestart(current: string | undefined) {
  const { t } = useI18n();
  const { showToast } = useToast();
  const { pathname, search } = useLocation();
  const [restarting, setRestarting] = useState(false);

  const restart = useCallback(async () => {
    setRestarting(true);
    try {
      if (!(await saveBeforeRestart())) {
        showToast(t("update.saveFailed"), { durationMs: 5000 });
        return;
      }
      keepUpdateResume({ path: pathname + search, from: current ?? "" });
      await updateRestart();
    } catch {
      // The shell reports why through the update status.
      takeUpdateResume();
    } finally {
      setRestarting(false);
    }
  }, [current, pathname, search, showToast, t]);

  return { restart, restarting };
}
