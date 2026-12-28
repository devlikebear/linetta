import { useEffect, useRef, useState, type ComponentProps } from "react";
import { ChevronLeft, ChevronRight, X } from "lucide-react";
import { useEngineEvent } from "../hooks/useEngineEvent";
import type { McpChangedPayload } from "../hooks/useMcpChanges";
import { style as styleApi } from "../lib/rpc";
import { useI18n } from "../lib/i18n";
import { StyleSection } from "./StyleSection";

/** The work's style on a screen of its own, opened from the work tab. */
export function StylePanel({ onBack, onClose, ...section }: Readonly<ComponentProps<typeof StyleSection> & {
  /** Back to the work tab. */
  onBack: () => void;
  onClose: () => void;
}>) {
  const { t } = useI18n();
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => { heading.current?.focus(); }, []);
  return (
    <aside
      className="panel"
      onMouseDown={(e) => e.stopPropagation()}
      onKeyDown={(e) => { if (e.key === "Escape" && !e.nativeEvent.isComposing) onBack(); }}
    >
      <div className="panel-head">
        <button type="button" className="panel-back" onClick={onBack}><ChevronLeft size={16} /> {t("workspace.contextWork")}</button>
        <h2 className="ttl" tabIndex={-1} ref={heading}>{t("style.title")}</h2>
        <button type="button" className="panel-close" onClick={onClose} aria-label={t("common.close")}><X size={16} /></button>
      </div>
      <div className="panel-scroll"><StyleSection {...section} /></div>
    </aside>
  );
}

/** "문체 ›" on the work tab. It asks only whether a proposed style waits for
 *  the writer, and only while the tab is in view; the rest is the screen's. */
export function StyleRow({ projectId, visible, onOpen }: Readonly<{ projectId: string; visible: boolean; onOpen: () => void }>) {
  const { t } = useI18n();
  const [pending, setPending] = useState(false);
  const [revision, setRevision] = useState(0);
  useEngineEvent<McpChangedPayload>("mcp-changed", (event) => {
    if (event.project_id && event.project_id !== projectId) return;
    if (event.tool === "linetta_propose_style_profile") setRevision((n) => n + 1);
  });
  useEffect(() => {
    if (!visible) return;
    let cancelled = false;
    styleApi.getDraft(projectId)
      .then((d) => { if (!cancelled) setPending(d.pending); })
      .catch(() => { /* a badge; the screen itself says what went wrong */ });
    return () => { cancelled = true; };
  }, [projectId, visible, revision]);
  return (
    <button type="button" className="sec nav-row" data-testid="open-style" onClick={onOpen}>
      <span>{t("style.title")}</span>
      {pending && <span className="style-badge">{t("style.draftBadge")}</span>}
      <ChevronRight size={15} aria-hidden="true" />
    </button>
  );
}
