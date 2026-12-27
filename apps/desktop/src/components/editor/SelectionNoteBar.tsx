import type { Editor } from "@tiptap/react";
import { Bot, Highlighter, Image as ImageIcon, SearchCheck, StickyNote } from "lucide-react";
import { useEffect, useState } from "react";
import { createPortal } from "react-dom";

import { dispatchAppEvent } from "../../lib/appEvents";
import { useI18n } from "../../lib/i18n";
import type { NoteAt } from "../../lib/noteAnchor";

const SETTLE_MS = 150;
const BAR_HEIGHT = 44;
const EDGE = 8;

export interface SelectionPassage {
  from: number;
  to: number;
  text: string;
}

/** What else can be done with the words picked out; each is offered only
 *  where the app can do it. */
export interface SelectionActions {
  factCheck?: (passage: SelectionPassage) => void;
  askAgent?: (passage: SelectionPassage) => void;
  illustrate?: (passage: SelectionPassage) => void;
}

/** Picking out words offers what can be done with them, right where they are.
 *  While editing only a pointer brings it up: Shift and the arrows are typing,
 *  and the right-click menu has the same actions. */
export function SelectionNoteBar({ editor, pick, actions }: Readonly<{
  editor: Editor;
  pick: () => NoteAt | null;
  actions?: SelectionActions;
}>) {
  const { t } = useI18n();
  const [at, setAt] = useState<NoteAt | null>(null);

  useEffect(() => {
    let timer: number | undefined;
    let pressed = false;
    let byPointer = false;
    const show = () => {
      const empty = editor.isDestroyed || editor.state.selection.empty;
      setAt(empty || (editor.isEditable && !byPointer) ? null : pick());
    };
    // Wait for the selection to settle, so the bar never chases a drag.
    const later = () => {
      window.clearTimeout(timer);
      if (!pressed) timer = window.setTimeout(show, SETTLE_MS);
    };
    const down = (e: PointerEvent) => {
      const target = e.target as HTMLElement;
      if (target.closest?.(".note-bar")) return;
      pressed = true;
      // The right button opens the menu instead.
      byPointer = e.button === 0 && editor.view.dom.contains(target);
      setAt(null);
    };
    const up = () => {
      if (!pressed) return;
      pressed = false;
      later();
    };
    const key = () => {
      byPointer = false;
      if (editor.isEditable) setAt(null);
    };
    editor.on("selectionUpdate", later);
    window.addEventListener("pointerdown", down);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", up);
    window.addEventListener("keydown", key);
    window.addEventListener("scroll", later, true);
    return () => {
      window.clearTimeout(timer);
      editor.off("selectionUpdate", later);
      window.removeEventListener("pointerdown", down);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", up);
      window.removeEventListener("keydown", key);
      window.removeEventListener("scroll", later, true);
    };
  }, [editor, pick]);

  if (!at) return null;
  const run = (name: "linetta:note-new" | "linetta:note-highlight") => {
    setAt(null);
    dispatchAppEvent(name, at);
  };
  const act = (action: (passage: SelectionPassage) => void) => {
    const { from, to } = editor.state.selection;
    const text = editor.state.doc.textBetween(from, to, "\n").trim();
    setAt(null);
    if (text) action({ from, to, text });
  };
  // Above the words. A phone draws its own copy menu there, so below on touch.
  const start = selectionStart(editor) ?? at.rect;
  const touch = window.matchMedia?.("(hover: none)").matches ?? false;
  const above = !touch && start.top > BAR_HEIGHT + EDGE * 2;
  const buttons = 2 + Object.values(actions ?? {}).filter(Boolean).length;
  const width = buttons * 106;
  return createPortal(
    <div
      className="note-bar"
      role="toolbar"
      aria-label={t("notes.bar")}
      style={{
        left: Math.max(EDGE, Math.min(start.left, window.innerWidth - width - EDGE)),
        top: above ? start.top - BAR_HEIGHT - EDGE : Math.min(at.rect.bottom + EDGE, window.innerHeight - BAR_HEIGHT - EDGE),
      }}
      // Keeps the selection while its button is pressed. React passes a
      // portal's events to its parent, and the sheet would take a press for one
      // on its empty end and move the caret there.
      onMouseDown={(e) => {
        e.preventDefault();
        e.stopPropagation();
      }}
    >
      <button type="button" onClick={() => run("linetta:note-highlight")}>
        <Highlighter size={15} /> {t("notes.highlight")}
      </button>
      <button type="button" onClick={() => run("linetta:note-new")}>
        <StickyNote size={15} /> {t("notes.memo")}
      </button>
      {actions?.factCheck && (
        <button type="button" onClick={() => act(actions.factCheck!)}>
          <SearchCheck size={15} /> {t("notes.factCheck")}
        </button>
      )}
      {actions?.askAgent && (
        <button type="button" onClick={() => act(actions.askAgent!)}>
          <Bot size={15} /> {t("notes.askAgent")}
        </button>
      )}
      {actions?.illustrate && (
        <button type="button" onClick={() => act(actions.illustrate!)}>
          <ImageIcon size={15} /> {t("notes.illustrate")}
        </button>
      )}
    </div>,
    document.body,
  );
}

/** Where the picked-out words begin on screen. */
function selectionStart(editor: Editor): { left: number; top: number } | null {
  try {
    return editor.view.coordsAtPos(editor.state.selection.from);
  } catch {
    return null; // Not laid out.
  }
}
