import { useState } from "react";
import { entities as entitiesApi } from "../lib/rpc";
import type { Entity, EntityKind } from "../lib/types";
import { useI18n } from "../lib/i18n";
import { rpcErrorMessage } from "../lib/rpcMessage";

export const ENTITY_KINDS: EntityKind[] = ["character", "place", "item", "concept"];

/** A name and a kind; the rest is written on the sheet that opens next. */
export function CanonAddForm({ projectId, initialKind, onOpen, onCancel }: Readonly<{
  projectId: string;
  initialKind: EntityKind;
  /** Opens the new element, or the one that already has the name. */
  onOpen: (entityId: string) => void;
  onCancel: () => void;
}>) {
  const { t } = useI18n();
  const [name, setName] = useState("");
  const [kind, setKind] = useState(initialKind);
  const [busy, setBusy] = useState(false);
  const [taken, setTaken] = useState<Entity | null>(null);
  const [error, setError] = useState<unknown>(null);

  const submit = async () => {
    const wanted = name.trim();
    if (!wanted || busy) return;
    setBusy(true);
    setTaken(null);
    setError(null);
    try {
      // A name is unique in a work whatever the kind. Asked of the engine, not
      // of the list on screen, which an agent may have outrun.
      const same = (await entitiesApi.list(projectId)).find((e) => e.name === wanted);
      if (same) setTaken(same);
      else onOpen((await entitiesApi.create({ project_id: projectId, name: wanted, kind })).id);
    } catch (e) {
      setError(e);
    } finally {
      setBusy(false);
    }
  };

  return (
    <form
      className="canon-add"
      onSubmit={(e) => { e.preventDefault(); void submit(); }}
      onKeyDown={(e) => {
        // Enter and Escape that settle a Hangul or kana syllable are the IME's.
        if (e.nativeEvent.isComposing || e.keyCode === 229) {
          if (e.key === "Enter") e.preventDefault();
          return;
        }
        if (e.key === "Escape") { e.stopPropagation(); onCancel(); }
      }}
    >
      <input
        autoFocus
        aria-label={t("canon.add.name")}
        placeholder={t("canon.add.name")}
        value={name}
        onChange={(e) => { setName(e.target.value); setTaken(null); }}
      />
      <select aria-label={t("canon.kindsLabel")} value={kind} onChange={(e) => setKind(e.target.value as EntityKind)}>
        {ENTITY_KINDS.map((k) => <option key={k} value={k}>{t(`entity.kind.${k}`)}</option>)}
      </select>
      <button type="submit" className="btn accent sm" disabled={busy || !name.trim()}>{t("canon.add.submit")}</button>
      <button type="button" className="btn ghost sm" onClick={onCancel}>{t("common.cancel")}</button>
      {taken && (
        <p role="alert">
          {t("canon.add.taken")}{" "}
          <button type="button" className="link-btn" onClick={() => onOpen(taken.id)}>{t("canon.add.openTaken", { name: taken.name })}</button>
        </p>
      )}
      {error != null && <p role="alert">{rpcErrorMessage(error, t)}</p>}
    </form>
  );
}
