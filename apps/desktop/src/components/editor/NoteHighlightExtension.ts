import { Extension } from "@tiptap/core";
import type { Node as PMNode } from "@tiptap/pm/model";
import { Plugin, PluginKey, type EditorState } from "@tiptap/pm/state";
import { Decoration, DecorationSet } from "@tiptap/pm/view";

import { dispatchAppEvent } from "../../lib/appEvents";
import { findNotePosition, noteText } from "../../lib/noteAnchor";
import { paragraphRanges, type PassageMatch } from "../../lib/paragraphRanges";
import type { Note } from "../../lib/types";

interface NoteHighlightState {
  notes: Note[];
  /** Where each note's passage is now. One that was not found is not here. */
  ranges: ReadonlyMap<string, PassageMatch>;
  decorations: DecorationSet;
}

/** Set the meta to the scene's open notes. A note already on the page keeps
 *  its place, which has followed the writer's edits; the others are looked up. */
export const NoteHighlightPluginKey = new PluginKey<NoteHighlightState>("linettaNoteHighlight");

export function noteRanges(state: EditorState): ReadonlyMap<string, PassageMatch> {
  return NoteHighlightPluginKey.getState(state)?.ranges ?? new Map();
}

function place(doc: PMNode, notes: Note[], known: ReadonlyMap<string, PassageMatch>): NoteHighlightState {
  const ranges = new Map<string, PassageMatch>();
  let text: ReturnType<typeof noteText> | null = null;
  for (const note of notes) {
    let range = known.get(note.id) ?? null;
    if (!range && note.quote) {
      text ??= noteText(paragraphRanges(doc));
      range = findNotePosition(text, note);
    }
    if (range) ranges.set(note.id, range);
  }
  return { notes, ranges, decorations: draw(doc, notes, ranges) };
}

function draw(doc: PMNode, notes: Note[], ranges: ReadonlyMap<string, PassageMatch>): DecorationSet {
  return DecorationSet.create(doc, notes.flatMap((note) => {
    const range = ranges.get(note.id);
    if (!range) return [];
    return [Decoration.inline(range.from, range.to, {
      class: note.body ? "note-mark has-note" : "note-mark",
      "data-note-id": note.id,
    })];
  }));
}

function markOf(event: Event): { noteId: string; target: HTMLElement } | null {
  const target = (event.target as HTMLElement | null)?.closest?.<HTMLElement>(".note-mark") ?? null;
  const noteId = target?.getAttribute("data-note-id");
  return target && noteId ? { noteId, target } : null;
}

/** Colors the passages notes and highlights are about. Decorations only: the
 *  document, and so what is saved, exported and sent to an agent, has none. */
export const NoteHighlightExtension = Extension.create({
  name: "noteHighlight",

  addProseMirrorPlugins() {
    return [
      new Plugin<NoteHighlightState>({
        key: NoteHighlightPluginKey,
        state: {
          init: () => ({ notes: [], ranges: new Map(), decorations: DecorationSet.empty }),
          apply: (tr, value) => {
            let ranges = value.ranges;
            if (tr.docChanged && ranges.size > 0) {
              const moved = new Map<string, PassageMatch>();
              ranges.forEach((range, id) => {
                const from = tr.mapping.map(range.from, 1);
                const to = tr.mapping.map(range.to, -1);
                if (from < to) moved.set(id, { from, to });
              });
              ranges = moved;
            }
            const notes = tr.getMeta(NoteHighlightPluginKey) as Note[] | undefined;
            if (notes) return place(tr.doc, notes, ranges);
            if (!tr.docChanged) return value;
            return { notes: value.notes, ranges, decorations: draw(tr.doc, value.notes, ranges) };
          },
        },
        props: {
          decorations(state) {
            return NoteHighlightPluginKey.getState(state)?.decorations ?? DecorationSet.empty;
          },
          handleDOMEvents: {
            mouseover: (view, event) => {
              const mark = markOf(event);
              const note = NoteHighlightPluginKey.getState(view.state)?.notes.find((n) => n.id === mark?.noteId);
              // Nothing to read on a bare highlight.
              if (mark && note?.body) dispatchAppEvent("linetta:note-hover", mark);
              return false;
            },
            mouseout: (_view, event) => {
              const mark = markOf(event);
              if (mark) dispatchAppEvent("linetta:note-hover-end", { noteId: mark.noteId });
              return false;
            },
            click: (view, event) => {
              // A drag that ends on a mark is a selection, not a click on it.
              const mark = view.state.selection.empty ? markOf(event) : null;
              if (mark) dispatchAppEvent("linetta:note-click", mark);
              return false;
            },
          },
        },
      }),
    ];
  },
});
