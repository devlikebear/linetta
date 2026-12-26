import { useCallback, useEffect, useRef, useState } from "react";

import { updateStatus, type UpdateStatus } from "../lib/rpc";
import { useEngineEvent } from "./useEngineEvent";

/** The shell's update status, or null on a build that a store updates (the
 *  commands are not there and the call rejects). */
export function useUpdateStatus(): [UpdateStatus | null, (status: UpdateStatus) => void] {
  const [status, setStatus] = useState<UpdateStatus | null>(null);
  // An answer that an event has overtaken is older than the event.
  const heard = useRef(false);
  const accept = useCallback((next: UpdateStatus) => {
    heard.current = true;
    setStatus(next);
  }, []);
  useEngineEvent<UpdateStatus>("update-status", accept);

  useEffect(() => {
    let cancelled = false;
    updateStatus()
      .then((next) => {
        if (!cancelled && !heard.current) setStatus(next);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, []);

  return [status, accept];
}

/** How much is downloaded, 0–100, or null when the size is not known yet. */
export function updatePercent(status: UpdateStatus): number | null {
  if (!status.total) return null;
  return Math.min(100, Math.floor((status.downloaded * 100) / status.total));
}
