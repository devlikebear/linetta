import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { notes as notesApi } from "../lib/rpc";
import type { NewNoteInput, Note, NotePosition } from "../lib/types";

export type MovedNote = NotePosition & { id: string };

/** Every note of the open work: the list shows them all, the editor the open
 *  scene's. Read again when the scene changes, which is when a synced or
 *  restored work would show. */
export function useWorkNotes(projectId: string | undefined, nodeId: string | undefined) {
  const [notes, setNotes] = useState<Note[]>([]);
  const notesRef = useRef(notes);
  notesRef.current = notes;
  // Bumped by every change made here, so a list asked for before the change
  // does not undo it on the page.
  const changesRef = useRef(0);

  const change = useCallback((next: (prev: Note[]) => Note[]) => {
    changesRef.current += 1;
    setNotes(next);
  }, []);

  useEffect(() => { setNotes([]); }, [projectId]);
  useEffect(() => {
    if (!projectId || !nodeId) return undefined;
    let cancelled = false;
    const read = async (): Promise<void> => {
      const before = changesRef.current;
      const list = await notesApi.listForProject(projectId);
      if (cancelled) return;
      if (before !== changesRef.current) return read();
      setNotes(list);
    };
    read().catch((e) => console.warn("notes", e));
    return () => { cancelled = true; };
  }, [projectId, nodeId]);

  const replace = useCallback((note: Note) => {
    change((prev) => prev.map((n) => (n.id === note.id ? note : n)));
  }, [change]);

  const create = useCallback(async (input: NewNoteInput) => {
    const note = await notesApi.create(input);
    change((prev) => [...prev, note]);
  }, [change]);
  const update = useCallback(async (id: string, body: string) => {
    replace(await notesApi.update({ id, body }));
  }, [replace]);
  const setResolved = useCallback(async (id: string, resolved: boolean) => {
    replace(await notesApi.setResolved(id, resolved));
  }, [replace]);
  const remove = useCallback(async (id: string) => {
    await notesApi.delete(id);
    change((prev) => prev.filter((n) => n.id !== id));
  }, [change]);

  /** Keeps up with passages the writer edited, so they are found by their new
   *  words. The page changes at once; the save is best-effort, since the next
   *  one carries the same news. */
  const move = useCallback((positions: MovedNote[]) => {
    const moved = positions.filter((p) => {
      const note = notesRef.current.find((n) => n.id === p.id);
      return note && (note.quote !== p.quote || note.prefix !== p.prefix || note.paragraph !== p.paragraph);
    });
    if (moved.length === 0) return;
    const byId = new Map(moved.map((m) => [m.id, m]));
    change((prev) => prev.map((n) => ({ ...n, ...byId.get(n.id) })));
    notesApi.move(moved).catch((e) => console.warn("notes.move", e));
  }, [change]);

  const sceneNotes = useMemo(
    () => notes.filter((n) => n.node_id === nodeId && !n.resolved_at),
    [notes, nodeId],
  );
  return { notes, sceneNotes, create, update, setResolved, remove, move };
}
