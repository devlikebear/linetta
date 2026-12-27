import { useEditor, EditorContent, type Editor } from "@tiptap/react";
import type { Schema } from "@tiptap/pm/model";
import { TextSelection } from "@tiptap/pm/state";
import StarterKit from "@tiptap/starter-kit";
import { Placeholder } from "@tiptap/extensions";
import { IllustrationExtension } from "./IllustrationExtension";
import { forwardRef, useCallback, useEffect, useImperativeHandle, useMemo, useRef, useState } from "react";
import { FocusExtension, focusKey } from "./FocusExtension";
import { RevealHighlightPluginKey, SearchHighlightExtension, SearchHighlightPluginKey } from "./SearchHighlightExtension";
import { NoteHighlightExtension, NoteHighlightPluginKey, noteRanges } from "./NoteHighlightExtension";
import { SelectionNoteBar, type SelectionActions } from "./SelectionNoteBar";
import { describeNotePosition, noteText, sentenceAt, type NoteAt } from "../../lib/noteAnchor";
import { findQuoteInParagraphs, paragraphRanges, type PassageMatch } from "../../lib/paragraphRanges";
import { findScrollableParent } from "./scroller";
import { useReadingPosition } from "./useReadingPosition";
import "./Tiptap.css";
import { countDocChars, DEFAULT_CHAR_COUNT_BASIS } from "../../lib/charCount";
import type { CharCountBasis, Note, NotePosition } from "../../lib/types";

export interface TiptapHandle {
  /** Move keyboard focus into the editor, leaving the cursor and scroll where they are. */
  focus: () => void;
  /** Take the keyboard where the writer is looking: the cursor stays if it is
   *  on screen, and otherwise moves to a line that is. Never scrolls. */
  focusInView: () => void;
  /** Return the current Tiptap JSON doc. */
  getDoc: () => object;
  /** Return the current ProseMirror selection range, or null if no editor view. */
  getSelection: () => { from: number; to: number } | null;
  /** Set the ProseMirror selection (clamped to doc size) and focus the view. */
  setSelection: (sel: { from: number; to: number }) => void;
  /** Find text matches inside the current scene, optionally selecting the first match. */
  findText: (query: string, options?: TiptapFindOptions) => TiptapFindResult;
  /** Select the next current-scene match, wrapping at the end. */
  nextMatch: () => void;
  /** Select the previous current-scene match, wrapping at the start. */
  prevMatch: () => void;
  /** Replace the selected current-scene match and return the updated doc. */
  replaceActiveMatch: (replacement: string) => object | null;
  /** Replace every current-scene text match and return the updated doc. */
  replaceAllMatches: (query: string, replacement: string) => object | null;
  /** Insert a note-marker atom at the current selection. */
  addNoteMarker: (noteId: string) => void;
  /** Remove the first note-marker atom with the given noteId. */
  removeNoteMarker: (noteId: string) => void;
  /** Insert a gallery illustration as a block at the selection. */
  insertIllustration: (id: string, caption: string) => void;
  /** Scroll to paragraphs [from, to] (numbered as the engine numbers them),
   *  put the cursor there and light the quote, or the paragraphs when the
   *  quote is not in them. See RevealResult for what was found. */
  revealParagraph: (from: number, to: number, quote?: string) => RevealResult;
  /** Underlying Tiptap Editor instance (null until first mount). Used by
   *  ghost-text + Cmd+I AI prompt bar to read selection and dispatch commands. */
  /** Goes to a note's passage. False when the page does not have it. */
  revealNote: (noteId: string) => boolean;
  /** The passage a new note would be about: the selection, or the sentence at
   *  the cursor. Null where there is no text. */
  pickNotePassage: () => NoteAt | null;
  /** Goes to where this scene was last typed in, or to its end. */
  revealLastEdit: () => void;
  /** Where each note's passage stands now, words included. */
  notePositions: () => Array<NotePosition & { id: string }>;
  editor: Editor | null;
}

/** What revealParagraph could show: the quote (in the cited paragraphs, or
 *  elsewhere in the scene when its paragraphs moved), only the cited
 *  paragraphs, or nothing because the scene no longer has them. */
export type RevealResult = "quote" | "paragraph" | "missing";

/** How long a revealed passage stays lit; Tiptap.css fades it over the same time. */
const REVEAL_MS = 3000;

export interface TiptapFindResult {
  count: number;
  activeIndex: number;
}

export interface TiptapFindOptions {
  select?: boolean;
}

interface TextMatch {
  from: number;
  to: number;
}

export type TiptapSelectionMenuPayload =
  | { kind: "selection"; from: number; to: number; text: string }
  | { kind: "cursor"; from: number; to: number; text: "" };

interface Props {
  /** Tiptap JSON doc — controls the editor's initial state. The component is
   *  uncontrolled afterwards; consumers respond to onUpdate. */
  initialDoc: object;
  /** Called whenever the document changes (every keystroke). Debounce upstream. */
  onChange: (doc: object) => void;
  /** Called with the character count after each change (whitespace-included). */
  onCharCount?: (count: number) => void;
  /** The work's basis for onCharCount; with spaces when left out. */
  charCountBasis?: CharCountBasis;
  /** Typewriter scroll: keeps the active line near the viewport center. */
  typewriter?: boolean;
  /** Manual-save hotkey handler — receives the current doc; consumer issues the RPC. */
  onManualSave?: (doc: object) => void;
  /** Extra Tiptap extensions to merge with StarterKit (e.g., MentionExtension). */
  extensions?: any[];
  /** Fired when a `.mention` atom inside the doc is double-clicked. */
  onMentionDoubleClick?: (entityId: string) => void;
  /** Focus mode: dim every paragraph except the one containing the cursor. */
  focus?: boolean;
  /** Fired when the writer right-clicks the editor selection or cursor. */
  onSelectionContextMenu?: (event: React.MouseEvent, payload: TiptapSelectionMenuPayload) => void;
  /** Shown above the editor when `initialDoc` holds nodes this editor's
   *  extensions don't define, and the editor is held read-only. */
  contentErrorNotice?: string;
  /** Hint drawn in an empty scene, so a writer on a touch screen — where the
   *  editor does not take focus on its own — can see where the text goes. */
  placeholder?: string;
  /** Fired once the editor has finished opening (autofocus included) and the
   *  handle can be used, e.g. to reveal a passage in a scene opened for it. */
  onReady?: () => void;
  /** Shows the document without letting it be typed in. Can change while the
   *  editor is open: the document, the cursor and the scroll stay as they are. */
  readOnly?: boolean;
  /** The scene whose cursor and scroll position this editor remembers: it
   *  opens where the writer left that scene. Without it, it opens at the end. */
  positionKey?: string;
  /** Another editor (ZEN) is showing the scene: leave its remembered place to
   *  that one, and take the place up again when this turns off. */
  positionPaused?: boolean;
  /** The scene's open notes and highlights, colored in the text. An editor
   *  given none, not even an empty list, does not offer to add any. */
  notes?: Note[];
  /** Offered beside the note actions on a selection. */
  selectionActions?: SelectionActions;
}


export const TiptapEditor = forwardRef<TiptapHandle, Props>(function TiptapEditor(
  { initialDoc, onChange, onCharCount, charCountBasis = DEFAULT_CHAR_COUNT_BASIS, typewriter, onManualSave, extensions, onMentionDoubleClick, focus, onSelectionContextMenu, contentErrorNotice, placeholder, onReady, readOnly = false, positionKey, positionPaused = false, notes, selectionActions },
  ref,
) {
  // Stable reference for the initial doc to avoid resetting on every render.
  // The whole text, not its length: ZEN hands its edits back through
  // `initialDoc`, and swapping one letter for another keeps the length.
  const initialKey = useMemo(() => JSON.stringify(initialDoc), [initialDoc]);
  const [emptyFocused, setEmptyFocused] = useState(false);
  const matchesRef = useRef<TextMatch[]>([]);
  const activeMatchRef = useRef(-1);
  const lastFindQueryRef = useRef("");
  // Tiptap opens a doc with a node type its schema lacks as an empty
  // paragraph and only logs a warning. Saving that would erase the scene, so
  // such an editor is held read-only and keeps reporting the doc it was given.
  // `enableContentCheck` would catch this too, but it also runs ProseMirror's
  // stricter `check()`, which rejects docs Tiptap reads fine today.
  const unreadDocRef = useRef<object | null>(null);
  // onUpdate is bound once per editor; it reads the basis the work has now.
  const basisRef = useRef(charCountBasis);
  basisRef.current = charCountBasis;
  // Read at draw time, so a language change shows without recreating the editor.
  const placeholderRef = useRef(placeholder ?? "");
  placeholderRef.current = placeholder ?? "";
  const onReadyRef = useRef(onReady);
  onReadyRef.current = onReady;
  const revealTimerRef = useRef<number | undefined>(undefined);
  const lastEditRef = useRef<number | null>(null);

  const editor = useEditor(
    {
      extensions: [
        StarterKit.configure({}),
        SearchHighlightExtension,
        NoteHighlightExtension,
        // In the base set rather than `sceneEditorExtensions`: it needs no
        // per-project setup, so every editor gets it whatever it is passed.
        IllustrationExtension,
        Placeholder.configure({ placeholder: () => placeholderRef.current }),
        ...(extensions ?? []),
        // Always present — toggling `focus` flips its `enabled` plugin state
        // via a transaction meta below instead of adding/removing the
        // extension, which would force an editor re-init (see deps note).
        FocusExtension.configure({ enabled: !!focus }),
      ],
      content: initialDoc,
      editable: !readOnly,
      onBeforeCreate: ({ editor }) => {
        const unread = !readsWithSchema(editor.schema, initialDoc);
        unreadDocRef.current = unread ? initialDoc : null;
        if (unread) editor.setOptions({ editable: false });
      },
      // On touch, focusing raises the on-screen keyboard over a scene the
      // writer has only just opened; let them tap in when they want to type.
      // With a remembered place, useReadingPosition focuses it instead.
      autofocus: positionKey || readOnly || isTouchPrimary() ? false : "end",
      editorProps: {
        // Apply the global design-system prose typography to the editable area
        // so the real Tiptap surface matches the redesign's `.prose` styling.
        attributes: { class: "prose" },
      },
      onUpdate: ({ editor }) => {
        if (unreadDocRef.current) return;
        lastEditRef.current = editor.state.selection.head;
        const doc = editor.getJSON();
        onChange(doc);
        if (onCharCount) onCharCount(countDocChars(doc, basisRef.current));
      },
    },
    // Re-create the editor only when the initial doc actually changes id —
    // avoids cursor jumps from upstream re-renders. `focus` is deliberately
    // NOT a dep (#103): recreating the editor on every toggle re-injected the
    // stale `initialDoc` prop instead of the live, possibly-edited document.
    // The focus effect below reacts to the prop instead of remounting.
    [initialKey],
  );

  const releasePosition = useReadingPosition(editor, positionPaused ? undefined : positionKey, !readOnly && !isTouchPrimary());

  // React to `focus` toggling without recreating the editor (#103) — dispatch
  // a no-op-to-history transaction meta that flips the FocusExtension plugin
  // state in place, keeping the live document and cursor untouched.
  useEffect(() => {
    if (!editor) return;
    editor.view.dispatch(editor.state.tr.setMeta(focusKey, { enabled: !!focus }));
  }, [editor, focus]);

  // Before the ready effect below, so a note asked for in a scene opened for
  // it is on the page by then.
  useEffect(() => {
    if (!editor || !notes) return;
    editor.view.dispatch(editor.state.tr.setMeta(NoteHighlightPluginKey, notes));
  }, [editor, notes]);

  const pickNotePassage = useCallback(() => (editor ? notePassage(editor) : null), [editor]);

  useEffect(() => {
    if (!editor) return;
    if (onCharCount) onCharCount(countDocChars(unreadDocRef.current ?? editor.getJSON(), charCountBasis));
  }, [editor, onCharCount, charCountBasis]);

  useEffect(() => {
    if (!editor) {
      setEmptyFocused(false);
      return;
    }

    const updateEmptyFocused = () => setEmptyFocused(editor.isFocused && editor.isEmpty);
    updateEmptyFocused();
    editor.on("focus", updateEmptyFocused);
    editor.on("blur", updateEmptyFocused);
    editor.on("update", updateEmptyFocused);
    editor.on("selectionUpdate", updateEmptyFocused);

    return () => {
      editor.off("focus", updateEmptyFocused);
      editor.off("blur", updateEmptyFocused);
      editor.off("update", updateEmptyFocused);
      editor.off("selectionUpdate", updateEmptyFocused);
    };
  }, [editor]);

  // Follow `readOnly` in place, like `focus` above. setEditable would announce
  // an update by default, and that would save a scene nobody edited.
  useEffect(() => {
    if (!editor) return;
    const editable = !readOnly && !unreadDocRef.current;
    if (editor.isEditable === editable) return;
    editor.setEditable(editable, false);
    // Node views draw themselves again on a transaction, not on an option.
    editor.view.dispatch(editor.state.tr);
  }, [editor, readOnly]);

  // Cmd+S → manual save (intercept before browser save dialog). A pane that
  // only shows a scene passes no handler and leaves the key alone.
  useEffect(() => {
    if (!editor || (readOnly && !onManualSave)) return;
    const handler = (e: KeyboardEvent) => {
      const isMac = navigator.platform.toLowerCase().includes("mac");
      const isSave = (isMac ? e.metaKey : e.ctrlKey) && e.key.toLowerCase() === "s";
      if (!isSave) return;
      e.preventDefault();
      if (unreadDocRef.current) return;
      if (onManualSave) onManualSave(editor.getJSON());
    };
    window.addEventListener("keydown", handler);
    return () => window.removeEventListener("keydown", handler);
  }, [editor, onManualSave, readOnly]);

  // Ready once Tiptap has run its autofocus ("create"), which comes a tick
  // after mount: a passage revealed before that would have its cursor and
  // scroll thrown to the end of the scene.
  useEffect(() => {
    if (!editor) return;
    const ready = () => onReadyRef.current?.();
    if (editor.isInitialized) {
      ready();
      return;
    }
    editor.on("create", ready);
    return () => {
      editor.off("create", ready);
    };
  }, [editor]);

  useEffect(() => () => window.clearTimeout(revealTimerRef.current), []);

  // Expose a tiny imperative API so parents can refocus the editor (e.g. after
  // the outline auto-retracts or a dialog closes).
  useImperativeHandle(
    ref,
    () => ({
      // Nothing to type into while reading.
      focus: () => {
        if (editor?.isEditable) editor.commands.focus(null, { scrollIntoView: false });
      },
      focusInView: () => {
        // On touch, focus raises the keyboard over the text; see autofocus.
        if (!editor?.isEditable || isTouchPrimary()) return;
        const pos = visiblePositionFor(editor);
        if (pos !== null) editor.commands.setTextSelection(pos);
        editor.view.focus();
      },
      getDoc: () => unreadDocRef.current ?? editor?.getJSON() ?? {},
      getSelection: () => {
        if (!editor) return null;
        const { from, to } = editor.state.selection;
        return { from, to };
      },
      setSelection: (sel) => {
        if (!editor) return;
        const size = editor.state.doc.content.size;
        const from = Math.min(Math.max(0, sel.from), size);
        const to = Math.min(Math.max(from, sel.to), size);
        editor.commands.setTextSelection({ from, to });
        editor.view.focus();
      },
      findText: (query, options) => {
        if (!editor) return { count: 0, activeIndex: -1 };
        const matches = findTextMatches(editor, query);
        matchesRef.current = matches;
        activeMatchRef.current = matches.length > 0 ? 0 : -1;
        lastFindQueryRef.current = query;
        setSearchHighlights(editor, matches, activeMatchRef.current);
        if (options?.select !== false) selectMatch(editor, matches, activeMatchRef.current);
        return { count: matches.length, activeIndex: activeMatchRef.current };
      },
      nextMatch: () => {
        if (!editor || matchesRef.current.length === 0) return;
        activeMatchRef.current = (activeMatchRef.current + 1) % matchesRef.current.length;
        setSearchHighlights(editor, matchesRef.current, activeMatchRef.current);
        selectMatch(editor, matchesRef.current, activeMatchRef.current);
      },
      prevMatch: () => {
        if (!editor || matchesRef.current.length === 0) return;
        activeMatchRef.current = (activeMatchRef.current - 1 + matchesRef.current.length) % matchesRef.current.length;
        setSearchHighlights(editor, matchesRef.current, activeMatchRef.current);
        selectMatch(editor, matchesRef.current, activeMatchRef.current);
      },
      replaceActiveMatch: (replacement) => {
        if (!editor || unreadDocRef.current) return null;
        const match = matchesRef.current[activeMatchRef.current];
        if (!match) return null;

        const previousIndex = activeMatchRef.current;
        editor.commands.insertContentAt({ from: match.from, to: match.to }, replacement);

        const matches = findTextMatches(editor, lastFindQueryRef.current);
        matchesRef.current = matches;
        activeMatchRef.current = matches.length > 0 ? Math.min(previousIndex, matches.length - 1) : -1;
        setSearchHighlights(editor, matches, activeMatchRef.current);
        selectMatch(editor, matches, activeMatchRef.current);
        return editor.getJSON();
      },
      replaceAllMatches: (query, replacement) => {
        if (!editor || unreadDocRef.current) return null;
        const matches = findTextMatches(editor, query);
        if (matches.length === 0) return null;

        let tr = editor.state.tr;
        for (const match of [...matches].reverse()) {
          tr = tr.insertText(replacement, match.from, match.to);
        }
        editor.view.dispatch(tr);

        matchesRef.current = findTextMatches(editor, query);
        activeMatchRef.current = matchesRef.current.length > 0 ? 0 : -1;
        lastFindQueryRef.current = query;
        setSearchHighlights(editor, matchesRef.current, activeMatchRef.current);
        selectMatch(editor, matchesRef.current, activeMatchRef.current);
        return editor.getJSON();
      },
      addNoteMarker: (noteId: string) => {
        (editor?.commands as any)?.addNoteMarker?.(noteId);
      },
      insertIllustration: (id: string, caption: string) => {
        editor?.chain().focus().insertIllustration(id, caption).run();
      },
      removeNoteMarker: (noteId: string) => {
        (editor?.commands as any)?.removeNoteMarker?.(noteId);
      },
      revealParagraph: (from, to, quote) => {
        if (!editor) return "missing";
        const ranges = paragraphRanges(editor.state.doc);
        const inRange = from >= 1 && to >= from && to <= ranges.length;
        const cited = quote?.trim() ?? "";
        // The quote where it was cited; failing that, anywhere in the scene,
        // since an edit above it shifts every paragraph number below.
        const found = cited
          ? findQuoteInParagraphs(ranges, from, to, cited)
            ?? findQuoteInParagraphs(ranges, 1, ranges.length, cited)
          : null;
        let target: { from: number; to: number; kind: "quote" | "paragraph" } | null = null;
        if (found) target = { ...found, kind: "quote" };
        else if (inRange) target = { from: ranges[from - 1].from, to: ranges[to - 1].to, kind: "paragraph" };
        if (!target) return "missing";

        releasePosition();
        window.clearTimeout(revealTimerRef.current);
        editor.view.dispatch(editor.state.tr
          .setSelection(TextSelection.create(editor.state.doc, target.from))
          .setMeta(RevealHighlightPluginKey, target));
        editor.view.focus();
        scrollPositionIntoView(editor, target.from);
        revealTimerRef.current = window.setTimeout(() => {
          if (!editor.isDestroyed) editor.view.dispatch(editor.state.tr.setMeta(RevealHighlightPluginKey, null));
        }, REVEAL_MS);
        return target.kind;
      },
      revealNote: (noteId) => {
        const range = editor ? noteRanges(editor.state).get(noteId) ?? markerRange(editor, noteId) : null;
        if (!editor || !range) return false;
        releasePosition();
        window.clearTimeout(revealTimerRef.current);
        editor.view.dispatch(editor.state.tr
          .setSelection(TextSelection.create(editor.state.doc, range.from))
          .setMeta(RevealHighlightPluginKey, { ...range, kind: "quote" }));
        editor.view.focus();
        scrollPositionIntoView(editor, range.from);
        revealTimerRef.current = window.setTimeout(() => {
          if (!editor.isDestroyed) editor.view.dispatch(editor.state.tr.setMeta(RevealHighlightPluginKey, null));
        }, REVEAL_MS);
        return true;
      },
      pickNotePassage,
      revealLastEdit: () => {
        if (!editor) return;
        releasePosition();
        const end = editor.state.doc.content.size;
        const pos = Math.min(lastEditRef.current ?? end, end);
        editor.view.dispatch(editor.state.tr.setSelection(TextSelection.near(editor.state.doc.resolve(pos), -1)));
        if (editor.isEditable && !isTouchPrimary()) editor.view.focus();
        scrollPositionIntoView(editor, editor.state.selection.head);
      },
      notePositions: () => (editor && !unreadDocRef.current ? currentNotePositions(editor) : []),
      editor,
    }),
    [editor, pickNotePassage, releasePosition],
  );

  // Clicking anywhere in the wrap (including the generous margins / typewriter
  // padding) should focus the editor — otherwise the writer can't tell where
  // the editable area starts.
  const onWrapMouseDown = (e: React.MouseEvent) => {
    if (readOnly) return;
    if ((e.target as HTMLElement).closest(".ProseMirror")) return;
    e.preventDefault(); // keep focus from jumping to the wrap itself
    editor?.commands.focus("end");
  };

  const onWrapContextMenu = (e: React.MouseEvent) => {
    if (!editor || !onSelectionContextMenu) return;
    if (!(e.target as HTMLElement).closest(".ProseMirror")) return;
    const menuPos = clampDocPosition(editor, contextMenuPos(editor, e));
    const { from, to, empty } = editor.state.selection;
    e.preventDefault();
    if (!empty && from !== to && menuPos >= from && menuPos <= to) {
      const text = editor.state.doc.textBetween(from, to, "\n").trim();
      if (text) {
        onSelectionContextMenu(e, { kind: "selection", from, to, text });
        return;
      }
    }
    editor.commands.setTextSelection(menuPos);
    editor.view.focus();
    onSelectionContextMenu(e, { kind: "cursor", from: menuPos, to: menuPos, text: "" });
  };

  return (
    <div
      className={`tiptap-wrap${typewriter ? " typewriter" : ""}${emptyFocused ? " empty-focused" : ""}`}
      onMouseDown={onWrapMouseDown}
      onContextMenu={onWrapContextMenu}
      onDoubleClick={(e) => {
        const t = (e.target as HTMLElement).closest(".mention");
        if (t && onMentionDoubleClick) {
          const id = t.getAttribute("data-entity-id") || t.getAttribute("data-id");
          if (id) onMentionDoubleClick(id);
        }
      }}
    >
      {editor && unreadDocRef.current && contentErrorNotice && (
        <div role="alert" className="tiptap-content-error">{contentErrorNotice}</div>
      )}
      <EditorContent editor={editor} className="tiptap-editor" />
      {editor && notes && <SelectionNoteBar editor={editor} pick={pickNotePassage} actions={selectionActions} />}
      <TypewriterScroll editor={editor} enabled={!!typewriter} />
    </div>
  );
});

/** The span of a marker an older note left in the document. */
function markerRange(editor: Editor, noteId: string): PassageMatch | null {
  let found: PassageMatch | null = null;
  editor.state.doc.descendants((node, pos) => {
    if (!found && node.type.name === "noteMarker" && node.attrs.noteId === noteId) {
      found = { from: pos, to: pos + node.nodeSize };
    }
    return !found;
  });
  return found;
}

function notePassage(editor: Editor): NoteAt | null {
  const ranges = paragraphRanges(editor.state.doc);
  const { from, to, empty } = editor.state.selection;
  const range = empty ? sentenceAt(ranges, from) : { from, to };
  const position = range && describeNotePosition(noteText(ranges), range.from, range.to);
  if (!range || !position) return null;
  return { position, rect: endRect(editor, range.to) };
}

function endRect(editor: Editor, pos: number): DOMRect {
  try {
    const at = editor.view.coordsAtPos(pos, -1);
    return new DOMRect(at.left, at.top, 0, at.bottom - at.top);
  } catch {
    // Nothing is laid out to measure.
    return editor.view.dom.getBoundingClientRect();
  }
}

function currentNotePositions(editor: Editor): Array<NotePosition & { id: string }> {
  const { state } = editor;
  const notes = NoteHighlightPluginKey.getState(state)?.notes ?? [];
  if (notes.length === 0) return [];
  const ranges = paragraphRanges(state.doc);
  const text = noteText(ranges);
  const known = noteRanges(state);
  return notes.flatMap((note) => {
    let range = known.get(note.id) ?? null;
    if (!range && !note.quote) {
      // From before notes quoted anything: take the sentence its marker is in,
      // so it no longer depends on the marker.
      const marker = markerRange(editor, note.id);
      range = marker && sentenceAt(ranges, marker.from);
    }
    const position = range && describeNotePosition(text, range.from, range.to);
    return position ? [{ id: note.id, ...position }] : [];
  });
}

function readsWithSchema(schema: Schema, doc: object): boolean {
  try {
    schema.nodeFromJSON(doc);
    return true;
  } catch {
    return false;
  }
}

// True when the primary input cannot hover — phones and tablets used by touch.
function isTouchPrimary(): boolean {
  return typeof window !== "undefined" && !!window.matchMedia?.("(hover: none)").matches;
}

function contextMenuPos(editor: Editor, e: React.MouseEvent): number {
  try {
    return editor.view.posAtCoords({ left: e.clientX, top: e.clientY })?.pos ?? editor.state.selection.from;
  } catch {
    return editor.state.selection.from;
  }
}

function clampDocPosition(editor: Editor, pos: number): number {
  const size = editor.state.doc.content.size;
  return Math.min(Math.max(0, pos), size);
}

/** Scrolls the editor so the current cursor line stays near the column's center.
 *  Scrolls only the editor's nearest scrollable ancestor (never the page),
 *  so the right context panel is unaffected. */
function TypewriterScroll({ editor, enabled }: { editor: Editor | null; enabled: boolean }) {
  const lastDelta = useRef<number>(-1);
  useEffect(() => {
    if (!editor || !enabled) return;
    const handler = () => {
      const view = editor.view;
      const pos = view.state.selection.head;
      const coords = view.coordsAtPos(pos);
      const scroller = findScrollableParent(view.dom);
      if (!scroller) return;
      const rect = scroller.getBoundingClientRect();
      const target = rect.top + rect.height / 2;
      const delta = coords.top - target;
      if (Math.abs(delta) < 4) return;
      if (delta === lastDelta.current) return;
      lastDelta.current = delta;
      scroller.scrollBy({ top: delta, behavior: "smooth" });
    };
    editor.on("selectionUpdate", handler);
    editor.on("update", handler);
    return () => {
      editor.off("selectionUpdate", handler);
      editor.off("update", handler);
    };
  }, [editor, enabled]);
  return null;
}

/** Scrolls the editor's scroller so `pos` sits a third of the way down,
 *  where a reader's eye goes first, once layout has settled. */
function scrollPositionIntoView(editor: Editor, pos: number) {
  window.requestAnimationFrame(() => {
    if (editor.isDestroyed) return;
    // Measuring needs a laid-out view; without one there is nothing to scroll.
    try {
      const scroller = findScrollableParent(editor.view.dom);
      if (!scroller) {
        editor.commands.scrollIntoView();
        return;
      }
      const coords = editor.view.coordsAtPos(pos);
      const rect = scroller.getBoundingClientRect();
      scroller.scrollBy({ top: coords.top - (rect.top + rect.height / 3), behavior: "smooth" });
    } catch {
      // Not laid out (a hidden pane, a test DOM): the selection is still set.
    }
  });
}

/** Where the cursor should go to be on screen: null when it already is, or
 *  when nothing can be measured. */
function visiblePositionFor(editor: Editor): number | null {
  try {
    const { view } = editor;
    const scroller = findScrollableParent(view.dom);
    if (!scroller) return null;
    const rect = scroller.getBoundingClientRect();
    const cursor = view.coordsAtPos(view.state.selection.head);
    if (cursor.top >= rect.top && cursor.bottom <= rect.bottom) return null;
    // A third of the way down, as in scrollPositionIntoView.
    const left = view.dom.getBoundingClientRect().left + 1;
    return view.posAtCoords({ left, top: rect.top + rect.height / 3 })?.pos ?? null;
  } catch {
    return null;
  }
}

function findTextMatches(editor: Editor, query: string): TextMatch[] {
  const needle = query.trim();
  if (!needle) return [];

  const normalizedNeedle = needle.toLocaleLowerCase();
  const matches: TextMatch[] = [];

  editor.state.doc.descendants((node, pos) => {
    if (!node.isText || !node.text) return;
    const normalizedText = node.text.toLocaleLowerCase();
    let index = normalizedText.indexOf(normalizedNeedle);
    while (index >= 0) {
      matches.push({ from: pos + index, to: pos + index + needle.length });
      index = normalizedText.indexOf(normalizedNeedle, index + normalizedNeedle.length);
    }
  });

  return matches;
}

function selectMatch(editor: Editor, matches: TextMatch[], activeIndex: number) {
  const match = matches[activeIndex];
  if (!match) return;
  editor.commands.setTextSelection({ from: match.from, to: match.to });
  editor.view.focus();
}

function setSearchHighlights(editor: Editor, matches: TextMatch[], activeIndex: number) {
  editor.view.dispatch(editor.state.tr.setMeta(SearchHighlightPluginKey, {
    matches,
    activeIndex,
  }));
}

