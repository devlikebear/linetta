import { useRef, type ReactNode } from "react";
import { X } from "lucide-react";

import { useI18n } from "../lib/i18n";
import { DEFAULT_SIDE_SHARE, clampSideShare } from "../lib/sideShare";
import "./SidePane.css";

export type SidePaneView = "reference" | "notes" | "history";

interface Props {
  view: SidePaneView;
  onViewChange: (view: SidePaneView) => void;
  /** The pane's share of the room it splits with the manuscript, 0 to 1. */
  share: number;
  onShareChange: (share: number) => void;
  onClose: () => void;
  children: ReactNode;
}

/** The pane beside the manuscript. It only ever shows text to read: the
 *  manuscript stays the one place to write, so there is never a question of
 *  which side a click or a keystroke goes to. */
export function SidePane({ view, onViewChange, share, onShareChange, onClose, children }: Props) {
  const { t } = useI18n();
  const paneRef = useRef<HTMLElement>(null);

  const shareAt = (clientX: number): number | null => {
    const pane = paneRef.current;
    const left = pane?.previousElementSibling?.getBoundingClientRect().left;
    const right = pane?.getBoundingClientRect().right;
    if (left === undefined || right === undefined || right <= left) return null;
    return clampSideShare((right - clientX) / (right - left));
  };

  return (
    <aside ref={paneRef} className="panel side-pane" aria-label={t("sidePane.label")} data-testid="side-pane">
      <div
        className="side-pane-resizer"
        role="separator"
        aria-orientation="vertical"
        aria-label={t("sidePane.resize")}
        aria-valuenow={Math.round(share * 100)}
        aria-valuemin={25}
        aria-valuemax={70}
        tabIndex={0}
        title={t("sidePane.resize")}
        onPointerDown={(e) => {
          e.preventDefault();
          e.currentTarget.setPointerCapture(e.pointerId);
        }}
        onPointerMove={(e) => {
          if (!e.currentTarget.hasPointerCapture(e.pointerId)) return;
          const next = shareAt(e.clientX);
          if (next !== null) onShareChange(next);
        }}
        onDoubleClick={() => onShareChange(DEFAULT_SIDE_SHARE)}
        onKeyDown={(e) => {
          const step = e.key === "ArrowLeft" ? 0.05 : e.key === "ArrowRight" ? -0.05 : 0;
          if (!step) return;
          e.preventDefault();
          onShareChange(clampSideShare(share + step));
        }}
      />
      <div className="panel-head side-pane-head">
        <div className="side-pane-tabs" role="tablist" aria-label={t("sidePane.label")}>
          {(["reference", "notes", "history"] as const).map((id) => (
            <button
              key={id}
              type="button"
              role="tab"
              aria-selected={view === id}
              className={view === id ? "on" : ""}
              onClick={() => onViewChange(id)}
            >
              {t(`sidePane.tab.${id}`)}
            </button>
          ))}
        </div>
        <button type="button" className="panel-close" onClick={onClose} aria-label={t("common.close")}>
          <X size={16} />
        </button>
      </div>
      {children}
    </aside>
  );
}
