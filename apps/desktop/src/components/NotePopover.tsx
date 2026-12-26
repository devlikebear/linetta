import { useCallback, useEffect, useRef, useState } from "react";

import { useI18n } from "../lib/i18n";
import "./NotePopover.css";

const WIDTH = 280;
const ROOM = 220;

interface Props {
  /** What the note says; empty for a highlight or a note being made. */
  body: string;
  /** Not saved yet: the passage was only just picked. */
  isNew?: boolean;
  /** Where the passage is on screen. */
  rect: DOMRect;
  mode: "read" | "edit";
  onSave: (body: string) => Promise<void>;
  onDelete?: () => Promise<void>;
  onResolve?: () => Promise<void>;
  onClose: () => void;
}

export function NotePopover({ body, isNew = false, rect, mode, onSave, onDelete, onResolve, onClose }: Readonly<Props>) {
  const { t } = useI18n();
  const popoverRef = useRef<HTMLDivElement | null>(null);
  const [draft, setDraft] = useState(body);
  const [busy, setBusy] = useState(false);

  const run = useCallback(async (action: () => Promise<void>) => {
    setBusy(true);
    try {
      await action();
      onClose();
    } catch {
      // The caller has said what went wrong; the words stay here to try again.
      setBusy(false);
    }
  }, [onClose]);

  // Going elsewhere keeps what was written. Nothing written leaves nothing.
  const leave = useCallback(() => {
    if (busy) return;
    const text = draft.trim();
    if (text && text !== body) void run(() => onSave(text));
    else onClose();
  }, [body, busy, draft, onClose, onSave, run]);

  useEffect(() => {
    if (mode !== "edit") return undefined;
    const outside = (e: Event) => !popoverRef.current?.contains(e.target as Node);
    const onMouseDown = (e: MouseEvent) => {
      if (outside(e)) leave();
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        // Ahead of ZEN, which would close on the same key.
        e.preventDefault();
        e.stopPropagation();
        onClose();
      } else if (outside(e)) {
        leave();
      }
    };
    window.addEventListener("mousedown", onMouseDown);
    window.addEventListener("keydown", onKeyDown, true);
    return () => {
      window.removeEventListener("mousedown", onMouseDown);
      window.removeEventListener("keydown", onKeyDown, true);
    };
  }, [leave, mode, onClose]);

  const above = rect.bottom + ROOM > window.innerHeight && rect.top > ROOM;
  const place = {
    left: Math.max(12, Math.min(rect.left, window.innerWidth - WIDTH - 12)),
    ...(above ? { bottom: window.innerHeight - rect.top + 6 } : { top: rect.bottom + 6 }),
  };

  return (
    <div
      ref={popoverRef}
      className={`note-popover${mode === "read" ? " is-read" : ""}`}
      style={place}
      data-testid="note-popover"
    >
      {mode === "read" ? (
        <div className="note-body">{body}</div>
      ) : (
        <>
          <textarea
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && !e.nativeEvent.isComposing) {
                e.preventDefault();
                void run(() => onSave(draft.trim()));
              }
            }}
            // A click on a passage must not take the keyboard from the text.
            autoFocus={isNew}
            aria-label={t("notes.memo")}
            placeholder={t("notes.placeholder")}
            disabled={busy}
          />
          <div className="note-actions">
            {onDelete && (
              <button type="button" className="btn ghost sm note-danger" onClick={() => void run(onDelete)} disabled={busy}>
                {t("workspace.delete")}
              </button>
            )}
            <span className="spacer" />
            {onResolve && (
              <button type="button" className="btn ghost sm" onClick={() => void run(onResolve)} disabled={busy}>
                {t("notes.resolve")}
              </button>
            )}
            <button type="button" className="btn accent sm" onClick={() => void run(() => onSave(draft.trim()))} disabled={busy}>
              {t("common.save")}
            </button>
          </div>
        </>
      )}
    </div>
  );
}
