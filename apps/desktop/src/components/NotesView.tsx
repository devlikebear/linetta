import { Check, RotateCcw, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";

import { useI18n } from "../lib/i18n";
import type { Note } from "../lib/types";
import type { SceneChoice } from "./ReferenceView";
import "./NotesView.css";

type Filter = "open" | "resolved";

interface Props {
  /** Every note of the work. */
  notes: Note[];
  /** Every scene of the work in reading order. */
  scenes: SceneChoice[];
  onOpen: (note: Note) => void;
  onResolve: (note: Note, resolved: boolean) => void;
  onDelete: (note: Note) => void;
}

/** Every note and highlight of the work, in the order they are read in. */
export function NotesView({ notes, scenes, onOpen, onResolve, onDelete }: Readonly<Props>) {
  const { t } = useI18n();
  const [filter, setFilter] = useState<Filter>("open");

  const counts = {
    open: notes.filter((n) => !n.resolved_at).length,
    resolved: notes.filter((n) => n.resolved_at).length,
  };
  const groups = useMemo(() => {
    const shown = notes.filter((n) => Boolean(n.resolved_at) === (filter === "resolved"));
    return scenes
      .map((scene) => ({
        scene,
        notes: shown
          .filter((n) => n.node_id === scene.id)
          .sort((a, b) => a.paragraph - b.paragraph || a.created_at - b.created_at),
      }))
      .filter((group) => group.notes.length > 0);
  }, [notes, scenes, filter]);

  return (
    <>
      <div className="side-pane-bar notes-filter" role="group" aria-label={t("notes.filter")}>
        {(["open", "resolved"] as const).map((id) => (
          <button key={id} type="button" aria-pressed={filter === id} onClick={() => setFilter(id)}>
            {t(`notes.filter.${id}`, { count: String(counts[id]) })}
          </button>
        ))}
      </div>
      <div className="panel-scroll" data-testid="notes-view">
        {groups.length === 0 ? (
          <p className="side-pane-note">{t(filter === "open" ? "notes.empty" : "notes.emptyResolved")}</p>
        ) : groups.map(({ scene, notes: items }) => (
          <section key={scene.id} className="notes-scene" aria-label={scene.label}>
            <h3>{scene.label}</h3>
            <ul>
              {items.map((note) => (
                <li key={note.id} className="notes-item">
                  <button type="button" className="notes-open" onClick={() => onOpen(note)}>
                    {note.quote ? <span className="notes-quote">{note.quote}</span> : null}
                    {note.body ? <span className="notes-body">{note.body}</span> : null}
                  </button>
                  <span className="notes-actions">
                    <button
                      type="button"
                      className="side-pane-icon"
                      onClick={() => onResolve(note, filter === "open")}
                      title={t(filter === "open" ? "notes.resolve" : "notes.reopen")}
                      aria-label={t(filter === "open" ? "notes.resolve" : "notes.reopen")}
                    >
                      {filter === "open" ? <Check size={15} /> : <RotateCcw size={15} />}
                    </button>
                    <button
                      type="button"
                      className="side-pane-icon"
                      onClick={() => onDelete(note)}
                      title={t("workspace.delete")}
                      aria-label={t("workspace.delete")}
                    >
                      <Trash2 size={15} />
                    </button>
                  </span>
                </li>
              ))}
            </ul>
          </section>
        ))}
      </div>
    </>
  );
}
