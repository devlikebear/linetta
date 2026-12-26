import { X } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { useNavigate } from "react-router-dom";

import { useEngineEvent } from "../hooks/useEngineEvent";
import { useUpdateRestart } from "../hooks/useUpdateRestart";
import { useUpdateStatus } from "../hooks/useUpdateStatus";
import { useI18n } from "../lib/i18n";
import { updateDismiss, updateDownload, updateOpenReleasePage } from "../lib/rpc";
import { takeUpdateResume } from "../lib/updateResume";
import { useToast } from "./ToastProvider";
import { UpdateBar } from "./UpdateBar";
import "./UpdateNotice.css";

const UP_TO_DATE_MS = 4000;

/** The app updating itself, as the writer sees it: a small card in the corner
 *  while a release downloads and once it is ready. It sits outside the engine
 *  gate, so an engine that will not start can still be replaced. */
export function UpdateNotice() {
  const { t } = useI18n();
  const { showToast } = useToast();
  const navigate = useNavigate();
  const [status, setStatus] = useUpdateStatus();
  const { restart, restarting } = useUpdateRestart(status?.current);
  const agentRunning = useAnyAgentRunning();
  const [confirming, setConfirming] = useState(false);

  // The first launch after an update opens where the writer left.
  const resumed = useRef(false);
  const current = status?.current;
  useEffect(() => {
    if (!current || resumed.current) return;
    resumed.current = true;
    const resume = takeUpdateResume();
    if (!resume) return;
    navigate(resume.path, { replace: true });
    if (resume.from !== current) {
      showToast(t("update.done", { version: current }), { durationMs: 5000 });
    }
  }, [current, navigate, showToast, t]);

  const upToDate = status?.phase === "up_to_date" && status.explicit;
  useEffect(() => {
    if (!upToDate) return undefined;
    const timer = window.setTimeout(() => void updateDismiss().then(setStatus), UP_TO_DATE_MS);
    return () => window.clearTimeout(timer);
  }, [upToDate, setStatus]);

  if (!status) return null;

  const dismiss = () => {
    setConfirming(false);
    void updateDismiss().then(setStatus);
  };
  const releasePage = (
    <button type="button" className="btn sm ghost" onClick={() => void updateOpenReleasePage()}>
      {t("update.openReleasePage")}
    </button>
  );
  const version = status.version ?? "";

  if (status.phase === "installing") {
    return (
      <div className="update-installing" role="alert" data-testid="update-installing">
        <h2>{t("update.installing", { version })}</h2>
        <p>{t("update.installingDetail")}</p>
        <div className="update-bar unknown"><i /></div>
      </div>
    );
  }
  if (status.dismissed) return null;

  switch (status.phase) {
    case "downloading":
      return (
        <Card compact>
          <UpdateBar status={status} />
        </Card>
      );
    case "available":
      return (
        <Card title={t("update.available", { version })} onClose={dismiss}>
          <p className="update-detail">{t("update.currentVersion", { version: status.current })}</p>
          <div className="update-actions">
            <button type="button" className="btn sm accent" onClick={() => void updateDownload()}>
              {t("update.download")}
            </button>
          </div>
        </Card>
      );
    case "ready": {
      const warn = confirming && agentRunning;
      return (
        <Card title={t("update.ready", { version })} onClose={dismiss}>
          <p className="update-detail">
            {warn
              ? t("update.agentRunning")
              : t(status.auto && status.applies_on_quit ? "update.readyOnQuit" : "update.readyDetail")}
          </p>
          <div className="update-actions">
            <button
              type="button"
              className="btn sm accent"
              disabled={restarting}
              onClick={() => {
                if (agentRunning && !confirming) setConfirming(true);
                else void restart();
              }}
            >
              {t(warn ? "update.restartAnyway" : "update.restart")}
            </button>
          </div>
        </Card>
      );
    }
    default:
  }

  // The rest answers a check the writer asked for.
  if (!status.explicit) return null;
  switch (status.phase) {
    case "checking":
      return <Card title={t("update.checking")} onClose={dismiss} />;
    case "up_to_date":
      return (
        <Card title={t("update.upToDate")} onClose={dismiss}>
          <p className="update-detail">{t("update.currentVersion", { version: status.current })}</p>
        </Card>
      );
    case "failed":
      return (
        <Card title={t("update.failed")} onClose={dismiss}>
          {status.error && <p className="update-detail">{status.error}</p>}
          <div className="update-actions">{releasePage}</div>
        </Card>
      );
    case "unsupported":
      return (
        <Card title={t("update.unsupported")} onClose={dismiss}>
          <p className="update-detail">{t("update.unsupportedDetail")}</p>
          <div className="update-actions">{releasePage}</div>
        </Card>
      );
    default:
      return null;
  }
}

function Card({
  title,
  compact = false,
  onClose,
  children,
}: {
  title?: string;
  compact?: boolean;
  onClose?: () => void;
  children?: ReactNode;
}) {
  const { t } = useI18n();
  return (
    <aside className={`update-notice${compact ? " compact" : ""}`} role="status" data-testid="update-notice">
      {title && <p className="update-title">{title}</p>}
      {children}
      {onClose && (
        <button type="button" className="update-close" aria-label={t("update.close")} onClick={onClose}>
          <X size={14} />
        </button>
      )}
    </aside>
  );
}

interface AgentEvent {
  project_id: string;
}

/** Whether the agent is at work on any project. This is mounted for the life
 *  of the app, so it hears every turn. */
function useAnyAgentRunning(): boolean {
  const [running, setRunning] = useState<ReadonlySet<string>>(new Set());
  const mark = (on: boolean) => ({ project_id }: AgentEvent) => {
    setRunning((before) => {
      if (before.has(project_id) === on) return before;
      const next = new Set(before);
      if (on) next.add(project_id);
      else next.delete(project_id);
      return next;
    });
  };
  useEngineEvent<AgentEvent>("agent-delta", mark(true));
  useEngineEvent<AgentEvent>("agent-tool", mark(true));
  useEngineEvent<AgentEvent>("agent-composing", mark(true));
  useEngineEvent<AgentEvent>("agent-done", mark(false));
  useEngineEvent<AgentEvent>("agent-error", mark(false));
  useEngineEvent<AgentEvent>("agent-cancelled", mark(false));
  return running.size > 0;
}
