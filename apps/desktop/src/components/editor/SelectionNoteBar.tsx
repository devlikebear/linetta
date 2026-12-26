import type { Editor } from "@tiptap/react";
import { Highlighter, StickyNote } from "lucide-react";
import { useEffect, useState } from "react";
import { createPortal } from "react-dom";

import { dispatchAppEvent } from "../../lib/appEvents";
import { useI18n } from "../../lib/i18n";
import type { NoteAt } from "../../lib/noteAnchor";

const SETTLE_MS = 150;
const BAR_WIDTH = 190;

/** While reading, picking out words offers to mark them. While editing the
 *  same actions are on the right-click menu, out of the way of typing. */
export function SelectionNoteBar({ editor, pick }: Readonly<{ editor: Editor; pick: () => NoteAt | null }>) {
  const { t } = useI18n();
  const [at, setAt] = useState<NoteAt | null>(null);

  useEffect(() => {
    let timer: number | undefined;
    let pressed = false;
    const show = () => setAt(editor.isDestroyed || editor.state.selection.empty ? null : pick());
    // Wait for the selection to settle, so the bar never chases a drag.
    const later = () => {
      window.clearTimeout(timer);
      if (!pressed) timer = window.setTimeout(show, SETTLE_MS);
    };
    const down = (e: PointerEvent) => {
      if ((e.target as HTMLElement).closest?.(".note-bar")) return;
      pressed = true;
      setAt(null);
    };
    const up = () => {
      pressed = false;
      later();
    };
    editor.on("selectionUpdate", later);
    window.addEventListener("pointerdown", down);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", up);
    window.addEventListener("scroll", later, true);
    return () => {
      window.clearTimeout(timer);
      editor.off("selectionUpdate", later);
      window.removeEventListener("pointerdown", down);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", up);
      window.removeEventListener("scroll", later, true);
    };
  }, [editor, pick]);

  if (!at) return null;
  const run = (name: "linetta:note-new" | "linetta:note-highlight") => {
    setAt(null);
    dispatchAppEvent(name, at);
  };
  // Below the words: a phone draws its own copy menu above them.
  return createPortal(
    <div
      className="note-bar"
      role="toolbar"
      aria-label={t("notes.bar")}
      style={{
        left: Math.max(8, Math.min(at.rect.left, window.innerWidth - BAR_WIDTH - 8)),
        top: Math.min(at.rect.bottom + 8, window.innerHeight - 48),
      }}
      // Keeps the selection while its button is pressed.
      onMouseDown={(e) => e.preventDefault()}
    >
      <button type="button" onClick={() => run("linetta:note-highlight")}>
        <Highlighter size={14} /> {t("notes.highlight")}
      </button>
      <button type="button" onClick={() => run("linetta:note-new")}>
        <StickyNote size={14} /> {t("notes.memo")}
      </button>
    </div>,
    document.body,
  );
}
