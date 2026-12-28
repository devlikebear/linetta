import { useCallback, useEffect, useRef, useState } from "react";

import { useEngineEvent } from "../../hooks/useEngineEvent";
import { displayNodeLabel, useI18n } from "../../lib/i18n";
import { agent } from "../../lib/rpc";
import type { AgentReviewStatus } from "../../lib/types";

interface ChangedPayload {
  project_id?: string;
  node_ids?: string[];
}

/** The stored label ("씬 1 — 제목") in the app's language. */
function sceneName(language: Parameters<typeof displayNodeLabel>[0], label: string): string {
  const [head, ...title] = label.split(" — ");
  return [displayNodeLabel(language, head), ...title].join(" — ");
}

/** One flat line per scene a reply wrote or revised: how the independent
 *  review of it stands. Nothing is drawn when no scene has been reviewed at
 *  all, so a writer who has the review off sees no line under each reply. */
export function ReviewStatus({ projectId, nodeIds }: Readonly<{ projectId: string; nodeIds: string[] }>) {
  const { t, language } = useI18n();
  const [items, setItems] = useState<AgentReviewStatus[]>([]);
  const key = nodeIds.join(",");
  const keyRef = useRef(key);
  keyRef.current = key;

  const load = useCallback(async () => {
    try {
      const rows = await agent.reviewStatus(projectId, key.split(","));
      if (keyRef.current === key) setItems(rows);
    } catch {
      // A status line is a courtesy; the reply stands without it.
    }
  }, [projectId, key]);

  useEffect(() => {
    void load();
  }, [load]);

  // The review moves under the reply: it starts, ends or fails (agent-review),
  // records its findings (mcp-changed from the reviewer's report, continuity
  // changes from the writer), or the scene is edited, which makes it stale.
  const touches = (payload: ChangedPayload | undefined) => {
    if (payload?.project_id && payload.project_id !== projectId) return false;
    return !payload?.node_ids || payload.node_ids.length === 0 || payload.node_ids.some((id) => nodeIds.includes(id));
  };
  useEngineEvent<ChangedPayload>("agent-review", (payload) => {
    if (touches(payload)) void load();
  });
  useEngineEvent<ChangedPayload>("continuity-changed", (payload) => {
    if (touches(payload)) void load();
  });
  useEngineEvent<ChangedPayload>("mcp-changed", (payload) => {
    if (touches(payload)) void load();
  });

  if (items.length === 0 || items.every((s) => s.state === "not_run")) return null;

  const text = (s: AgentReviewStatus): string => {
    switch (s.state) {
      case "pending":
        return t("agentReview.pending");
      case "done":
        return s.findings > 0 ? t("agentReview.found", { count: String(s.findings) }) : t("agentReview.clean");
      case "failed":
        return t("agentReview.failed", { reason: reasonText(s.reason) });
      case "stale":
        return t("agentReview.stale");
      case "skipped":
        return t("agentReview.skipped");
      default:
        return t("agentReview.notRun");
    }
  };
  const reasonText = (reason: string): string => {
    switch (reason) {
      case "timeout":
        return t("agentReview.reason.timeout");
      case "cancelled":
        return t("agentReview.reason.cancelled");
      case "provider":
        return t("agentReview.reason.provider");
      case "budget":
        return t("agentReview.reason.budget");
      case "no_report":
        return t("agentReview.reason.no_report");
      case "scene_changed":
        return t("agentReview.reason.scene_changed");
      case "partial_read":
        return t("agentReview.reason.partial_read");
      default:
        return t("agentReview.reason.other");
    }
  };

  return (
    <div className="agent-review" data-testid="agent-review">
      {items.map((s) => (
        <div key={s.node_id} className={`agent-review-line agent-review-${s.state}`} data-testid="agent-review-line" data-state={s.state}>
          {t("agentReview.line", { label: sceneName(language, s.label), status: text(s) })}
        </div>
      ))}
    </div>
  );
}
