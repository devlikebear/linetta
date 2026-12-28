import { createContext, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { writerNotes, syncApi } from "../lib/rpc";
import { useI18n } from "../lib/i18n";
import { rpcErrorMessage } from "../lib/rpcMessage";

type Notes = Record<string, string>;
const Context = createContext<{ values: Notes; save: (key: string, value: string) => void } | null>(null);

export function WriterNotes({ projectId, children }: { projectId: string; children: ReactNode }) {
  const { t } = useI18n();
  const [values, setValues] = useState<Notes | null>(null);
  const [error, setError] = useState<unknown>(null);
  const queue = useRef(Promise.resolve());
  const persisted = useRef<Notes>({});
  useEffect(() => {
    let active = true;
    writerNotes.list(projectId).then(v => { if (active) { persisted.current = v; setValues(v); } })
      .catch(e => { if (active) setError(e); });
    return () => { active = false; };
  }, [projectId]);

  const save = (key: string, value: string) => {
    setValues(prev => ({ ...prev, [key]: value }));
    queue.current = queue.current.then(async () => {
      await writerNotes.set(projectId, key, value);
      persisted.current = { ...persisted.current, [key]: value };
      setError(null);
      void syncApi.touch(projectId).catch(() => {});
    }).catch(e => {
      const previous = persisted.current[key] ?? "";
      setValues(prev => prev?.[key] === value ? { ...prev, [key]: previous } : prev);
      setError(e);
    });
  };
  return <Context.Provider value={values && { values, save }}>
    {error != null && <div className="writer-note-error" role="alert">{rpcErrorMessage(error, t)}</div>}
    {children}
  </Context.Provider>;
}

export function useWriterNotes() {
  return useContext(Context);
}

export function ReasonNote({ noteKey }: { noteKey: string }) {
  const notes = useWriterNotes();
  const { t } = useI18n();
  if (!notes) return null;
  const value = notes.values[noteKey] ?? "";
  return <input className="reason-note" key={noteKey + ":" + value} type="text" maxLength={240}
    placeholder={t("writer.reason")} aria-label={t("writer.reason")} defaultValue={value}
    onKeyDown={e => { if (e.key === "Enter" && !e.nativeEvent.isComposing) e.currentTarget.blur(); }}
    onBlur={e => {
      const next = e.currentTarget.value.trim();
      if (next !== value) notes.save(noteKey, next);
    }} />;
}
