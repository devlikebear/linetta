import { CharacterVisualSection } from "./CharacterVisualSection";
import { rpcErrorMessage } from "../lib/rpcMessage";
import { useCallback, useEffect, useMemo, useState, type FocusEvent } from "react";
import type { CharacterVisualSheet, Entity, EntityKind, LedgerEntry, SceneMention, UpdateEntityInput } from "../lib/types";
import { entities, ledger, relationships, visuals } from "../lib/rpc";
import { RelationshipPicker } from "./RelationshipPicker";
import { relationshipChains, type RelationshipChain } from "../lib/relationshipHistory";
import { MoreMenu } from "./MoreMenu";
import { SheetPublishToggle } from "./SheetPublishToggle";
import { WorldAiButton, WorldAiResults, WorldAiStrip, type WorldAiBlock } from "./WorldAi";
import { fieldSlot, mergeAttributes } from "../lib/fieldChange";
import { useWorldAi } from "../lib/worldAi";
import { parseAliases } from "../lib/entityAlias";
import { ChevronDown, ChevronRight } from "lucide-react";
import { X, Plus, User, MapPin, Box, Lightbulb } from "../lib/icons";
import { displayNodeLabel, entityAttributePresets, entityKindLabel, entityRolePresets, useI18n } from "../lib/i18n";
import "./EntitySheet.css";

interface Props {
  entityId: string | null;
  onClose: () => void;
  onSaved?: (entity: Entity) => void;
  onNavigate?: (nodeId: string) => void;
  onContextChange?: (entityId: string) => void;
  /** Asks before a delete. Supplied together with onDeleted; without them the
   *  sheet offers no delete. */
  confirm?: (title: string) => Promise<boolean>;
  onDeleted?: (entityId: string) => void;
  /** The scene open in the editor: a relationship can change from there on
   *  (#386). Without it the sheet offers no change. */
  currentSceneId?: string;
  /** How a scene is named in "3화 · 씬 2부터". */
  sceneLabel?: (nodeId: string) => string | undefined;
  /** Opens the scene a change happened in, lighting the line it rests on. */
  onReveal?: (nodeId: string, quote?: string) => void;
  /** Opens another element's sheet: the other side of a relationship. */
  onOpenEntity?: (entityId: string) => void;
  /** Told whether something typed here is not saved yet, so that whatever
   *  else takes the panel's place can ask first. */
  onDirtyChange?: (dirty: boolean) => void;
  /** The AI button; without it, there is no agent here to run it. */
  ai?: { blocked: WorldAiBlock };
}

/** The attributes as they are stored: trimmed keys, no empty ones. */
function attributesOf(rows: { key: string; value: string }[]): Record<string, string> {
  const out: Record<string, string> = {};
  for (const row of rows) if (row.key.trim() !== "") out[row.key.trim()] = row.value;
  return out;
}

/** A field opened from its text goes on where the text ends. */
const caretToEnd = (e: FocusEvent<HTMLInputElement | HTMLTextAreaElement>) => {
  const end = e.currentTarget.value.length;
  e.currentTarget.setSelectionRange(end, end);
};

const sorted = (attributes: Record<string, string>) =>
  JSON.stringify(Object.entries(attributes).sort(([a], [b]) => (a < b ? -1 : 1)));

/** What the ledger compares by subject. What the story owes and cut plans keep
 *  the wording they were written in. */
const FACT_KINDS = new Set<LedgerEntry["kind"]>(["decision", "number", "timeline", "knowledge"]);

const KIND_META: Record<EntityKind, { color: string; Icon: typeof User }> = {
  character: { color: "var(--t-sienna)", Icon: User },
  place: { color: "var(--t-teal)", Icon: MapPin },
  item: { color: "var(--t-olive)", Icon: Box },
  concept: { color: "var(--t-plum)", Icon: Lightbulb },
};

export function EntitySheet({ entityId, onClose, onSaved, onNavigate, onContextChange, confirm, onDeleted, currentSceneId, sceneLabel, onReveal, onOpenEntity, onDirtyChange, ai }: Props) {
  const { language, t } = useI18n();
  const [entity, setEntity] = useState<Entity | null>(null);
  const [draft, setDraft] = useState<UpdateEntityInput | null>(null);
  const [aliasText, setAliasText] = useState("");
  // A rename waiting for which of the ledger's facts go along.
  const [rename, setRename] = useState<{ facts: LedgerEntry[]; picked: ReadonlySet<string> } | null>(null);
  const [attrRows, setAttrRows] = useState<{ key: string; value: string }[]>([]);
  const [visualSheet, setVisualSheet] = useState<CharacterVisualSheet | null>(null);
  const [visualDirty, setVisualDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [rels, setRels] = useState<RelationshipChain[]>([]);
  // The relationship being changed from the open scene, and its new labels.
  const [changing, setChanging] = useState<{ id: string; label: string; inverse: string } | null>(null);
  const [relTargets, setRelTargets] = useState<Record<string, Entity>>({});
  const [pickerOpen, setPickerOpen] = useState(false);
  const [scenes, setScenes] = useState<SceneMention[]>([]);
  const [facts, setFacts] = useState<LedgerEntry[]>([]);
  // The fields being edited: "name", "role", "summary", or an attribute row's
  // index. Everything else is read as text until it is pressed.
  const [editing, setEditing] = useState<ReadonlySet<string | number>>(new Set());
  const [visualsOpen, setVisualsOpen] = useState(false);

  const { run: aiRun } = useWorldAi({ projectId: entity?.project_id ?? "", entityId: entity?.id });
  const [aiOpen, setAiOpen] = useState(false);
  // Coming back to a run still going, the writer sees it going.
  const aiRunning = aiRun != null && aiRun.phase !== "over";
  useEffect(() => { if (aiRunning) setAiOpen(true); }, [aiRunning]);

  const refreshRels = useCallback(async (eid: string) => {
    const list = await relationships.listByEntity(eid, true);
    setRels(relationshipChains(list));
    const ids = Array.from(new Set(list.map((r) => r.to_id)));
    setRelTargets((cur) => {
      // skip ids we already have
      const need = ids.filter((id) => !cur[id]);
      if (need.length === 0) return cur;
      // fire-and-forget fetch the missing ones; functional updater wraps the merge
      Promise.all(need.map((id) => entities.get(id))).then((fetched) => {
        setRelTargets((cur2) => {
          const next = { ...cur2 };
          for (const e of fetched) next[e.id] = e;
          return next;
        });
      }).catch(() => {
        // best-effort: unresolved targets keep rendering by id
      });
      return cur;
    });
  }, []);

  useEffect(() => {
    if (!entityId) return;
    setEntity(null);
    setError(null);
    setRels([]);
    setRename(null);
    setEditing(new Set());
    setVisualsOpen(false);
    let cancelled = false;
    entities.get(entityId).then((e) => {
      if (cancelled) return;
      setEntity(e);
      setDraft({
        id: e.id,
        kind: e.kind,
        name: e.name,
        role: e.role,
        summary: e.summary,
        attributes: e.attributes,
      });
      setAliasText(e.aliases.join(", "));
      setAttrRows(Object.entries(e.attributes).map(([key, value]) => ({ key, value })));
    }).catch((e) => { if (!cancelled) setError(rpcErrorMessage(e, t)); });
    refreshRels(entityId).catch((e) => { if (!cancelled) setError(rpcErrorMessage(e, t)); });
    return () => { cancelled = true; };
  }, [entityId, refreshRels, t]);

  useEffect(() => {
    if (!entityId) {
      setScenes([]);
      return;
    }
    let cancelled = false;
    entities.scenes(entityId)
      .then((s) => { if (!cancelled) setScenes(s); })
      .catch(() => { if (!cancelled) setScenes([]); });
    return () => { cancelled = true; };
  }, [entityId]);

  useEffect(() => {
    let cancelled = false;
    setFacts([]);
    // The ledger names people by what the prose calls them.
    if (entity) ledger.factsAt(entity.project_id, currentSceneId)
      .then((now) => { if (!cancelled) setFacts(now.filter((f) => f.subject === entity.name || entity.aliases.includes(f.subject))); })
      .catch(() => { /* the ledger's own screen says what went wrong */ });
    return () => { cancelled = true; };
  }, [entity, currentSceneId]);

  const aliasesChanged = entity != null && aliasText !== entity.aliases.join(", ")
    && JSON.stringify(parseAliases(aliasText)) !== JSON.stringify(entity.aliases);
  const dirty = useMemo(() => {
    if (!entity || !draft) return false;
    return visualDirty || aliasesChanged
      || draft.name !== entity.name || draft.kind !== entity.kind
      || draft.role !== entity.role || draft.summary !== entity.summary
      || sorted(attributesOf(attrRows)) !== sorted(entity.attributes)
      || attrRows.some((row) => row.key.trim() === "" && row.value.trim() !== "");
  }, [entity, draft, attrRows, visualDirty, aliasesChanged]);
  /** The fields typed in and not saved, which an AI change may not touch. */
  const unsavedFields = useMemo(() => {
    const out = new Set<string>();
    if (!entity || !draft) return out;
    if (draft.role !== entity.role) out.add("role");
    if (draft.summary !== entity.summary) out.add("summary");
    const now = attributesOf(attrRows);
    for (const key of new Set([...Object.keys(now), ...Object.keys(entity.attributes)])) {
      if (now[key] !== entity.attributes[key]) out.add(fieldSlot("attribute", key));
    }
    return out;
  }, [entity, draft, attrRows]);

  /** Reads the element again after an AI change, keeping what is being typed. */
  const reread = async () => {
    if (!entity) return;
    const next = await entities.get(entity.id);
    setEntity(next);
    if (!aliasesChanged) setAliasText(next.aliases.join(", "));
    setDraft((cur) => cur && {
      ...cur,
      role: cur.role === entity.role ? next.role : cur.role,
      summary: cur.summary === entity.summary ? next.summary : cur.summary,
    });
    setAttrRows((rows) => mergeAttributes(rows, entity.attributes, next.attributes));
    // Rows may have moved: an open one closes, keeping what it holds.
    setEditing((cur) => new Set([...cur].filter((f) => typeof f !== "number")));
  };

  useEffect(() => { onDirtyChange?.(dirty); }, [dirty, onDirtyChange]);
  useEffect(() => () => onDirtyChange?.(false), [onDirtyChange]);

  useEffect(() => {
    let cancelled = false;
    setVisualSheet(null);
    setVisualDirty(false);
    if (entityId && visualsOpen) visuals.getSheet(entityId).then((sheet) => {
      if (!cancelled) setVisualSheet(sheet);
    }).catch((e) => { if (!cancelled) setError(rpcErrorMessage(e, t)); });
    return () => { cancelled = true; };
  }, [entityId, visualsOpen, t]);

  if (!entityId) return null;

  /** Every way off the sheet that starts here asks before the manuscript or
   *  the panel moves. */
  const leave = async (go: () => void) => {
    if (dirty && confirm && !(await confirm(t("common.discardConfirm")))) return;
    onDirtyChange?.(false);
    go();
  };
  const edit = (field: string | number) => setEditing((cur) => new Set(cur).add(field));

  const onSave = async () => {
    if (!draft || !entity) return;
    setSaving(true);
    setError(null);
    try {
      const { name, ...rest } = draft;
      const renamed = name !== undefined && name.trim() !== entity.name;
      if (renamed && !rename) {
        const facts = (await ledger.list(entity.project_id)).entries.filter((f) => FACT_KINDS.has(f.kind) && f.subject === entity.name);
        if (facts.length > 0) {
          setRename({ facts, picked: new Set(facts.map((f) => f.id)) });
          return;
        }
      }
      // Only what was changed here: the rest may have moved on meanwhile.
      const saved = await entities.update({
        ...rest,
        ...(renamed ? { name: name.trim(), rename_facts: [...(rename?.picked ?? [])] } : {}),
        ...(aliasesChanged ? { aliases: parseAliases(aliasText) } : {}),
        attributes: attributesOf(attrRows),
      });
      if (draft.kind === "character" && visualDirty && visualSheet?.entity_id === draft.id) {
        await visuals.setSheet(visualSheet);
      }
      if (onSaved) onSaved(saved);
      onDirtyChange?.(false);
      onClose();
    } catch (e) {
      setError(rpcErrorMessage(e, t));
    } finally {
      setSaving(false);
    }
  };

  const onDelete = async () => {
    if (!entity || !confirm || !onDeleted) return;
    if (!(await confirm(t("entity.deleteConfirm", { name: entity.name })))) return;
    setSaving(true);
    setError(null);
    try {
      await entities.delete(entity.id);
      onDeleted(entity.id);
    } catch (e) {
      setError(rpcErrorMessage(e, t));
      setSaving(false);
    }
  };

  const kind = (draft?.kind ?? entity?.kind ?? "character") as EntityKind;
  const meta = KIND_META[kind];
  const HeadIcon = meta.Icon;
  const rolePresets = entityRolePresets(language, kind);
  const attrPresets = entityAttributePresets(language, kind);
  const rolePlaceholder = kind === "place"
    ? t("entity.rolePlacePlaceholder")
    : kind === "character"
      ? t("entity.roleCharacterPlaceholder")
      : kind === "item"
        ? t("entity.roleItemPlaceholder")
        : kind === "concept"
          ? t("entity.roleConceptPlaceholder")
          : t("entity.role");

  const addAttribute = (key: string) => {
    const at = attrRows.findIndex((row) => (key !== "" && row.key.trim() === key) || (row.key.trim() === "" && row.value.trim() === ""));
    if (at < 0) setAttrRows([...attrRows, { key, value: "" }]);
    else if (attrRows[at].key.trim() === "") setAttrRows(attrRows.map((row, i) => (i === at ? { key, value: "" } : row)));
    edit(at < 0 ? attrRows.length : at);
  };
  const removeAttribute = (at: number) => {
    setAttrRows(attrRows.filter((_, i) => i !== at));
    setEditing((cur) => new Set([...cur].filter((f) => f !== at).map((f) => (typeof f === "number" && f > at ? f - 1 : f))));
  };
  const editingAttributes = [...editing].some((f) => typeof f === "number");

  const deleteRelationship = async ({ current, steps }: RelationshipChain) => {
    const name = relTargets[current.to_id]?.name ?? "?";
    const question = steps.length > 1
      ? t("entity.relationshipDeleteHistoryConfirm", { name, count: steps.length })
      : t("entity.relationshipDeleteConfirm", { name });
    if (confirm && !(await confirm(question))) return;
    setError(null);
    try {
      await relationships.delete(current.id, true);
      await refreshRels(entityId);
    } catch (e) {
      setError(rpcErrorMessage(e, t));
    }
  };

  return (
    <aside className="panel" onMouseDown={(e) => e.stopPropagation()}>
      <div className="panel-head">
        <span className="ttl">
          <span className="ic"><HeadIcon size={16} /></span> {t("entity.title")}
        </span>
        {entity && ai && <WorldAiButton label={t("worldAi.button.sheet")} open={aiOpen} blocked={ai.blocked} onToggle={() => setAiOpen(!aiOpen)} />}
        {entity && (onContextChange || (confirm && onDeleted)) && (
          <MoreMenu>
            {(close) => <>
              {onContextChange && (
                <button type="button" onClick={() => { close(); void leave(() => onContextChange(entity.id)); }}>{t("entity.contextChange")}</button>
              )}
              <SheetPublishToggle entityId={entity.id} />
              {confirm && onDeleted && (
                <button type="button" className="is-danger" disabled={saving} onClick={() => { close(); void onDelete(); }}>{t("common.delete")}</button>
              )}
            </>}
          </MoreMenu>
        )}
        <button type="button" className="panel-close" onClick={() => void leave(onClose)} aria-label={t("common.close")}>
          <X size={16} />
        </button>
      </div>

      {error && <p className="es-error">{error}</p>}
      {!entity && !error && <p className="es-loading">{t("common.loading")}</p>}

      {entity && draft && (
        <>
          {ai && aiOpen && <WorldAiStrip projectId={entity.project_id} entityId={entity.id} blocked={ai.blocked} unsaved={dirty} />}
          <div className="panel-scroll">
            {ai && (
              <WorldAiResults
                projectId={entity.project_id}
                entityId={entity.id}
                editing={unsavedFields}
                onChanged={reread}
                onOpenEvidence={onReveal && ((ev) => void leave(() => onReveal(ev.node_id, ev.quote)))}
              />
            )}
            <div className="sec es-top">
              {editing.has("name") ? (
                <input
                  className="es-name"
                  autoFocus
                  onFocus={caretToEnd}
                  aria-label={t("entity.namePlaceholder")}
                  value={draft.name ?? ""}
                  onChange={(e) => { setDraft({ ...draft, name: e.target.value }); setRename(null); }}
                  placeholder={t("entity.namePlaceholder")}
                />
              ) : (
                <h2 className="es-name">
                  <button type="button" className="es-read" title={t("entity.edit")} onClick={() => edit("name")}>{draft.name || t("entity.namePlaceholder")}</button>
                </h2>
              )}
              <div className="es-kindrow">
                <label className="es-kind-chip">
                  <HeadIcon size={12} />
                  <select
                    aria-label={t("canon.kindsLabel")}
                    value={kind}
                    onChange={(e) => setDraft({ ...draft, kind: e.target.value as EntityKind })}
                  >
                    {(Object.keys(KIND_META) as EntityKind[]).map((k) => (
                      <option key={k} value={k}>{entityKindLabel(language, k)}</option>
                    ))}
                  </select>
                </label>
                {editing.has("role") ? (
                  <input
                    className="es-role"
                    autoFocus
                    onFocus={caretToEnd}
                    aria-label={t("entity.role")}
                    value={draft.role ?? ""}
                    onChange={(e) => setDraft({ ...draft, role: e.target.value })}
                    placeholder={rolePlaceholder}
                  />
                ) : (
                  <button type="button" className={"es-read es-role" + (draft.role ? "" : " is-empty")} title={t("entity.edit")} onClick={() => edit("role")}>
                    {draft.role || t("entity.addRole")}
                  </button>
                )}
              </div>
              {editing.has("role") && rolePresets.length > 0 && (
                <div className="es-role-presets" aria-label={t("entity.rolePresets")}>
                  {rolePresets.map((role) => (
                    <button
                      key={role}
                      type="button"
                      className={"es-role-chip" + ((draft.role ?? "") === role ? " active" : "")}
                      onClick={() => setDraft({ ...draft, role })}
                    >
                      {role}
                    </button>
                  ))}
                </div>
              )}
              {editing.has("aliases") ? (
                <input
                  className="es-aliases"
                  autoFocus
                  onFocus={caretToEnd}
                  aria-label={t("entity.aliases")}
                  value={aliasText}
                  onChange={(e) => setAliasText(e.target.value)}
                  placeholder={t("entity.aliasesPlaceholder")}
                />
              ) : (
                <button type="button" className={"es-read es-aliases" + (aliasText ? "" : " is-empty")} title={t("entity.edit")} onClick={() => edit("aliases")}>
                  {aliasText ? t("canon.aliases", { list: aliasText }) : t("entity.addAlias")}
                </button>
              )}
              <div className="es-field">
                {editing.has("summary") ? (
                  <textarea
                    autoFocus
                    onFocus={caretToEnd}
                    aria-label={t("entity.summary")}
                    value={draft.summary ?? ""}
                    onChange={(e) => setDraft({ ...draft, summary: e.target.value })}
                    rows={5}
                  />
                ) : (
                  <button type="button" className={"es-read es-summary" + (draft.summary ? "" : " is-empty")} title={t("entity.edit")} onClick={() => edit("summary")}>
                    {draft.summary || t("entity.addSummary")}
                  </button>
                )}
              </div>
            </div>

            <div className="sec es-field">
              <h4>{t("entity.attributes")}</h4>
              <div className="attr-grid">
                {attrRows.map((row, i) => editing.has(i) ? (
                  <div className="attr-row" key={i}>
                    <input
                      className="attr-k"
                      value={row.key}
                      autoFocus={row.key === ""}
                      placeholder={t("entity.keyPlaceholder")}
                      onChange={(e) => setAttrRows(attrRows.map((r, j) => (j === i ? { ...r, key: e.target.value } : r)))}
                    />
                    <input
                      value={row.value}
                      autoFocus={row.key !== ""}
                      onFocus={caretToEnd}
                      aria-label={row.key || undefined}
                      placeholder={t("entity.valuePlaceholder")}
                      onChange={(e) => setAttrRows(attrRows.map((r, j) => (j === i ? { ...r, value: e.target.value } : r)))}
                    />
                    <button type="button" className="attr-del" onClick={() => removeAttribute(i)} aria-label={t("workspace.delete")}>
                      <X size={13} />
                    </button>
                  </div>
                ) : (
                  <button type="button" className="es-read attr-read" key={i} title={t("entity.edit")} onClick={() => edit(i)}>
                    <span className="attr-k">{row.key}</span>
                    <span>{row.value || "—"}</span>
                  </button>
                ))}
                {editingAttributes && attrPresets.length > 0 && (
                  <div className="es-attr-presets" aria-label={t("entity.attributePresets")}>
                    {attrPresets.filter((key) => !attrRows.some((row) => row.key.trim() === key)).map((key) => (
                      <button key={key} type="button" className="es-attr-chip" onClick={() => addAttribute(key)}>{key}</button>
                    ))}
                  </div>
                )}
                <button type="button" className="attr-add" onClick={() => addAttribute("")}>
                  <Plus size={13} /> {t("entity.addAttribute")}
                </button>
              </div>
            </div>

            {facts.length > 0 && (
              <div className="sec" data-testid="entity-facts">
                <h4>{t(currentSceneId && sceneLabel?.(currentSceneId) ? "entity.nowAt" : "entity.now", { scene: (currentSceneId && sceneLabel?.(currentSceneId)) || "" })}</h4>
                <dl className="es-facts">
                  {facts.map((f) => (
                    <div key={f.id}>
                      <dt>{f.attribute}</dt>
                      <dd>
                        {f.body}
                        {f.planted_node_id && sceneLabel?.(f.planted_node_id) && (
                          <span className="es-fact-from">{t("entity.relationshipSince", { scene: sceneLabel(f.planted_node_id) ?? "" })}</span>
                        )}
                      </dd>
                    </div>
                  ))}
                </dl>
              </div>
            )}

            <div className="sec">
              <h4>{t("entity.relationships")}</h4>
              {rels.length === 0 && <p className="sec-empty">{t("entity.noRelationships")}</p>}
              {rels.length > 0 && (
                <ul className="rel-list">
                  {rels.map((chain) => {
                    const { current: r, steps } = chain;
                    const target = relTargets[r.to_id];
                    const placed = steps.some((step) => step.since_node_id);
                    return (
                      <li className="rel-item" key={r.id} data-testid={`rel-${r.id}`}>
                        <div className="rel-row">
                          <button type="button" className="rel-target" disabled={!onOpenEntity} onClick={() => void leave(() => onOpenEntity?.(r.to_id))}>
                            {target ? target.name : r.to_id.slice(0, 6)}
                          </button>
                          <span className="gap" />
                          <span className="rel-label">{r.label}</span>
                          {currentSceneId && (
                            <button
                              type="button"
                              className="rel-change"
                              title={t("entity.relationshipChange.hint")}
                              onClick={() => {
                                setError(null);
                                setChanging({ id: r.id, label: "", inverse: "" });
                              }}
                            >
                              {t("entity.relationshipChange")}
                            </button>
                          )}
                          <button
                            type="button"
                            className="attr-del"
                            aria-label={t("workspace.delete")}
                            onClick={() => void deleteRelationship(chain)}
                          >
                            <X size={13} />
                          </button>
                        </div>
                        {r.notes && <p className="rel-notes">{r.notes}</p>}
                        {placed && (
                          <div className="rel-history" data-testid="rel-history">
                            {steps.map((step, i) => (
                              <span key={step.id} className="rel-step">
                                {i > 0 && <span className="rel-arrow">→</span>}
                                <span>{step.label}</span>
                                {step.since_node_id && (
                                  <button
                                    type="button"
                                    className="rel-since"
                                    title={step.since_quote || undefined}
                                    disabled={!onReveal}
                                    onClick={() => void leave(() => onReveal?.(step.since_node_id!, step.since_quote || undefined))}
                                  >
                                    {t("entity.relationshipSince", { scene: sceneLabel?.(step.since_node_id) ?? "?" })}
                                  </button>
                                )}
                              </span>
                            ))}
                          </div>
                        )}
                        {changing?.id === r.id && currentSceneId && (
                          <form
                            className="rel-change-form"
                            onSubmit={async (e) => {
                              e.preventDefault();
                              if (!changing.label.trim()) return;
                              try {
                                await relationships.change({
                                  id: r.id,
                                  at_node_id: currentSceneId,
                                  label: changing.label.trim(),
                                  inverse_label: changing.inverse.trim() || undefined,
                                });
                                setChanging(null);
                                if (entity) await refreshRels(entity.id);
                              } catch (err) {
                                setError(rpcErrorMessage(err, t));
                              }
                            }}
                          >
                            <span className="rel-change-where">
                              {t("entity.relationshipChange.from", { scene: sceneLabel?.(currentSceneId) ?? "?" })}
                            </span>
                            <input
                              autoFocus
                              aria-label={t("entity.relationshipChange.label")}
                              placeholder={t("entity.relationshipChange.label")}
                              value={changing.label}
                              onChange={(e) => setChanging({ ...changing, label: e.target.value })}
                            />
                            {r.pair_id && (
                              <input
                                aria-label={t("entity.relationshipChange.inverse")}
                                placeholder={t("entity.relationshipChange.inverse")}
                                value={changing.inverse}
                                onChange={(e) => setChanging({ ...changing, inverse: e.target.value })}
                              />
                            )}
                            <button type="submit" className="btn accent" disabled={!changing.label.trim()}>
                              {t("entity.relationshipChange.save")}
                            </button>
                            <button type="button" className="btn ghost" onClick={() => setChanging(null)}>
                              {t("common.cancel")}
                            </button>
                          </form>
                        )}
                      </li>
                    );
                  })}
                </ul>
              )}
              <button
                type="button"
                className="rel-add"
                onClick={() => setPickerOpen(true)}
              >
                <Plus size={13} /> {t("entity.addRelationship")}
              </button>
              {pickerOpen && entity && (
                <RelationshipPicker
                  projectId={entity.project_id}
                  fromEntityId={entity.id}
                  onClose={() => setPickerOpen(false)}
                  onCreated={() => {
                    if (entity) refreshRels(entity.id);
                  }}
                />
              )}
            </div>

            <div className="sec">
              <h4>{t("entity.mentions")} <span style={{ color: "var(--muted-2)" }}>{scenes.length}</span></h4>
              {scenes.length === 0 ? (
                <p className="sec-empty">{t("entity.noMentions")}</p>
              ) : (
                <div className="scene-chips">
                  {scenes.map((s) => (
                    <button
                      key={s.node_id}
                      type="button"
                      className="scene-chip"
                      onClick={() => void leave(() => onNavigate?.(s.node_id))}
                    >
                      {displayNodeLabel(language, s.label)}
                    </button>
                  ))}
                </div>
              )}
            </div>

            {kind === "character" && (
              <button type="button" className="sec nav-row" aria-expanded={visualsOpen} onClick={() => setVisualsOpen(!visualsOpen)} disabled={visualsOpen && visualDirty}>
                <span>{t("visual.title")}</span>
                {visualsOpen ? <ChevronDown size={15} aria-hidden="true" /> : <ChevronRight size={15} aria-hidden="true" />}
              </button>
            )}
            {kind === "character" && visualsOpen && visualSheet?.entity_id === entity.id && (
              <CharacterVisualSection key={entity.id} projectId={entity.project_id} value={visualSheet} onRefresh={(sheet) => { setVisualSheet(sheet); setVisualDirty(false); }} onChange={(sheet) => { setVisualSheet(sheet); setVisualDirty(true); }} />
            )}
          </div>

          {dirty && rename && (
            <div className="es-rename" role="group" aria-labelledby="es-rename-title">
              <p id="es-rename-title">{t("entity.rename.title", { count: rename.facts.length, name: entity.name })}</p>
              <label>
                <input
                  type="checkbox"
                  autoFocus
                  checked={rename.picked.size === rename.facts.length}
                  onChange={(e) => setRename({ ...rename, picked: new Set(e.target.checked ? rename.facts.map((f) => f.id) : []) })}
                />
                <span>{t("entity.rename.all")}</span>
              </label>
              <ul>
                {rename.facts.map((f) => (
                  <li key={f.id}>
                    <label>
                      <input
                        type="checkbox"
                        checked={rename.picked.has(f.id)}
                        onChange={(e) => {
                          const picked = new Set(rename.picked);
                          if (e.target.checked) picked.add(f.id);
                          else picked.delete(f.id);
                          setRename({ ...rename, picked });
                        }}
                      />
                      <span>{[f.attribute, f.body].filter(Boolean).join(" · ")}</span>
                    </label>
                  </li>
                ))}
              </ul>
              <p className="es-rename-hint">{t("entity.rename.hint")}</p>
            </div>
          )}
          {dirty && <div className="panel-foot">
            <span className="spacer" />
            <button type="button" className="btn ghost sm" onClick={() => (rename ? setRename(null) : void leave(onClose))} disabled={saving}>{t("common.cancel")}</button>
            <button type="button" className="btn accent sm" onClick={onSave} disabled={saving || !draft.name?.trim()}>
              {saving ? t("common.saving") : t("common.save")}
            </button>
          </div>}
        </>
      )}
    </aside>
  );
}
