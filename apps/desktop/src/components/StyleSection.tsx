import { Fragment, useEffect, useState } from "react";
import { useEngineEvent } from "../hooks/useEngineEvent";
import type { McpChangedPayload } from "../hooks/useMcpChanges";
import { nodes as nodesApi, projects as projectsApi, style as styleApi } from "../lib/rpc";
import type { NodeRow, StyleAnchorComparison, StyleCorrection, StyleApproveMode, StyleCheckResult, StyleRhythm, StyleDraftState, StyleViolation, WriterStyleRules } from "../lib/types";
import { useI18n } from "../lib/i18n";
import { rpcErrorMessage } from "../lib/rpcMessage";
import "./StyleSection.css";

/** A work's style, in the three forms Linetta keeps it.
 *
 *  Style notes are prose: how the writing should read. An agent gets them in
 *  every brief. The rules are the part a machine can hold a draft against —
 *  phrases to keep out, how long a sentence may run — and the check reports
 *  where a scene breaks them without editing anything (#162).
 *
 *  The third form is a draft: a profile an agent wrote from the writer's own
 *  scenes (#163). It is the agent's reading, not the writer's wish, so it
 *  waits here until the writer approves it, edits it, or throws it away.
 *  Nothing reads a draft when a brief is built.
 */

interface Props {
  projectId: string;
  /** The scene open in the editor, for the "this scene" scope. */
  nodeId?: string;
  /** Opens a scene from a violation row. */
  onOpenNode?: (nodeId: string) => void;
  /** Flushes the editor's pending autosave, so the check reads what is on screen. */
  onBeforeCheck?: () => Promise<void>;
  /** Opens Settings at the writer's default style. */
  onOpenWriterStyle?: () => void;
  /** Told whether something typed here is not saved yet. */
  onDirtyChange?: (dirty: boolean) => void;
}

type Scope = "scene" | "work";

/** One phrase per line in the box; the engine trims and de-duplicates. */
function toPhrases(text: string): string[] {
  return text.split("\n").map((line) => line.trim()).filter((line) => line !== "");
}

export function StyleSection({ projectId, nodeId, onOpenNode, onBeforeCheck, onOpenWriterStyle, onDirtyChange }: Readonly<Props>) {
  const { t } = useI18n();
  const [notes, setNotes] = useState<string | null>(null);
  const [phrases, setPhrases] = useState<string | null>(null);
  const [maxSentence, setMaxSentence] = useState("");
  const [anchor, setAnchor] = useState("");
  // The anchor as saved, with the version it was set at; `anchor` above is the
  // select's pending choice.
  const [savedAnchor, setSavedAnchor] = useState("");
  const [anchorVersion, setAnchorVersion] = useState(0);
  const [comparison, setComparison] = useState<StyleAnchorComparison | null>(null);
  const [compareRevision, setCompareRevision] = useState(0);
  // The writer's default style (#181): rules this work inherits unless it
  // opts out, shown read-only here and changed only in Settings.
  const [writer, setWriter] = useState<WriterStyleRules | null>(null);
  const [writerNotes, setWriterNotes] = useState("");
  const [followWriter, setFollowWriter] = useState(true);
  const [ownLimit, setOwnLimit] = useState(false);
  const [scenes, setScenes] = useState<NodeRow[]>([]);
  const [draft, setDraft] = useState<StyleDraftState | null>(null);
  const [draftBody, setDraftBody] = useState("");
  const [draftRevision, setDraftRevision] = useState(0);
  // Bumped when an agent proposes a correction example.
  const [correctionRevision, setCorrectionRevision] = useState(0);
  const [busy, setBusy] = useState<"notes" | "rules" | "check" | "draft" | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [report, setReport] = useState<StyleCheckResult | null>(null);
  // What the engine last answered with, to tell what is typed but not saved.
  const [savedNotes, setSavedNotes] = useState("");
  const [savedRules, setSavedRules] = useState("");
  const rulesKey = JSON.stringify([toPhrases(phrases ?? ""), maxSentence.trim(), anchor, ownLimit]);
  const dirty = notes != null && phrases != null && (
    notes !== savedNotes || rulesKey !== savedRules || Boolean(draft?.pending && draftBody !== draft.draft.body)
  );
  useEffect(() => { onDirtyChange?.(dirty); }, [dirty, onDirtyChange]);
  useEffect(() => () => onDirtyChange?.(false), [onDirtyChange]);
  const keepRules = (rules: { avoid_phrases: string[]; max_sentence_chars: number; anchor_node_id?: string; own_sentence_limit?: boolean }) =>
    setSavedRules(JSON.stringify([
      toPhrases(rules.avoid_phrases.join("\n")),
      rules.max_sentence_chars > 0 ? String(rules.max_sentence_chars) : "",
      rules.anchor_node_id ?? "",
      rules.own_sentence_limit === true,
    ]));

  useEffect(() => {
    let cancelled = false;
    Promise.all([projectsApi.get(projectId), styleApi.getRules(projectId), nodesApi.listTree(projectId)]).then(([project, rules, tree]) => {
      if (cancelled) return;
      setScenes(tree.filter((n) => n.kind === "leaf" && n.word_count > 0));
      setNotes(project.style_notes ?? "");
      setSavedNotes(project.style_notes ?? "");
      keepRules(rules);
      setPhrases(rules.avoid_phrases.join("\n"));
      setMaxSentence(rules.max_sentence_chars > 0 ? String(rules.max_sentence_chars) : "");
      setAnchor(rules.anchor_node_id ?? "");
      setSavedAnchor(rules.anchor_node_id ?? "");
      setAnchorVersion(rules.anchor_version ?? 0);
      setWriter(rules.writer ?? null);
      setWriterNotes(rules.writer_notes ?? "");
      setFollowWriter(rules.ignore_writer_style !== true);
      setOwnLimit(rules.own_sentence_limit === true);
    }).catch((e) => { if (!cancelled) setError(e); });
    return () => { cancelled = true; };
  }, [projectId]);

  // This scene beside the anchor. Computed by the engine from the current
  // text each time, so an anchor edited since it was set never leaves an old
  // result on screen; it reloads when the scene or the saved anchor changes.
  useEffect(() => {
    if (!nodeId) { setComparison(null); return; }
    let cancelled = false;
    styleApi.compare(projectId, nodeId).then((result) => {
      if (!cancelled) setComparison(result);
    }).catch(() => { if (!cancelled) setComparison(null); });
    return () => { cancelled = true; };
  }, [projectId, nodeId, savedAnchor, anchorVersion, compareRevision]);

  // The draft arrives from outside this component — an agent's tool call — so
  // it reloads on the engine's change event rather than only on mount.
  useEngineEvent<McpChangedPayload>("mcp-changed", (event) => {
    if (event.project_id && event.project_id !== projectId) return;
    if (event.tool === "linetta_propose_style_profile") setDraftRevision((n) => n + 1);
    if (event.tool === "linetta_propose_correction") setCorrectionRevision((n) => n + 1);
  });
  useEffect(() => {
    let cancelled = false;
    styleApi.getDraft(projectId).then((state) => {
      if (cancelled) return;
      setDraft(state);
      setDraftBody(state.pending ? state.draft.body : "");
    }).catch((e) => { if (!cancelled) setError(e); });
    return () => { cancelled = true; };
  }, [projectId, draftRevision]);

  const run = async (kind: NonNullable<typeof busy>, work: () => Promise<void>) => {
    setBusy(kind);
    setError(null);
    try {
      await work();
    } catch (e) {
      setError(e);
    } finally {
      setBusy(null);
    }
  };

  const saveNotes = () => run("notes", async () => {
    const saved = await projectsApi.update({ id: projectId, style_notes: notes ?? "" });
    setNotes(saved.style_notes ?? "");
    setSavedNotes(saved.style_notes ?? "");
  });

  // Only a writer limit makes "this work's own" a choice. Without one, the
  // box works as it always did: a number is the work's limit, empty is none.
  const limitChoice = (writer?.max_sentence_chars ?? 0) > 0;
  const usesOwnLimit = !limitChoice || ownLimit;

  const saveRules = (overrides: { followWriter?: boolean } = {}) => run("rules", async () => {
    const limit = maxSentence.trim() === "" ? 0 : Number(maxSentence);
    const follow = overrides.followWriter ?? followWriter;
    // A work that does not follow the writer's style has only its own limit.
    const own = usesOwnLimit || !follow ? (Number.isFinite(limit) ? Math.trunc(limit) : 0) : 0;
    const saved = await styleApi.setRules({
      project_id: projectId,
      avoid_phrases: toPhrases(phrases ?? ""),
      max_sentence_chars: own,
      own_sentence_limit: limitChoice && follow ? ownLimit : own > 0,
      ignore_writer_style: !follow,
      anchor_node_id: anchor,
    });
    keepRules(saved);
    setPhrases(saved.avoid_phrases.join("\n"));
    setMaxSentence(saved.max_sentence_chars > 0 ? String(saved.max_sentence_chars) : "");
    setFollowWriter(saved.ignore_writer_style !== true);
    setOwnLimit(saved.own_sentence_limit === true);
    setAnchor(saved.anchor_node_id ?? "");
    setSavedAnchor(saved.anchor_node_id ?? "");
    setAnchorVersion(saved.anchor_version ?? 0);
    setCompareRevision((n) => n + 1);
    // A report from the old rules would now be describing rules that are gone.
    setReport(null);
  });

  const check = (scope: Scope) => run("check", async () => {
    await onBeforeCheck?.();
    setReport(await styleApi.check(projectId, scope === "scene" ? nodeId : undefined));
  });

  const approve = (mode: StyleApproveMode) => run("draft", async () => {
    const result = await styleApi.approveDraft(projectId, draftBody, mode);
    setNotes(result.style_notes);
    setSavedNotes(result.style_notes);
    setDraft((prev) => (prev ? { ...prev, pending: false } : prev));
  });

  const discard = () => run("draft", async () => {
    await styleApi.discardDraft(projectId);
    setDraft((prev) => (prev ? { ...prev, pending: false } : prev));
  });

  const working = busy != null;
  const limit = draft?.limit ?? 0;
  return (
    <section className="sec es-field style-section">
      {error != null && <p role="alert">{rpcErrorMessage(error, t)}</p>}

      {draft?.pending && (
        <div className="style-draft" role="group" aria-label={t("style.draftTitle")}>
          <p className="style-draft-title">{t("style.draftTitle")}</p>
          <p className="style-hint">{t("style.draftHint")}</p>
          <textarea
            rows={6}
            aria-label={t("style.draftBody")}
            value={draftBody}
            disabled={working}
            onChange={(e) => setDraftBody(e.target.value)}
          />
          <p className="style-hint">{t("style.draftCount", { count: [...draftBody].length, limit })}</p>
          <div className="style-actions">
            <button type="button" className="btn accent sm" disabled={working || draftBody.trim() === ""} onClick={() => void approve("append")}>
              {t("style.draftAppend")}
            </button>
            <button type="button" className="btn sm" disabled={working || draftBody.trim() === ""} onClick={() => void approve("replace")}>
              {t("style.draftReplace")}
            </button>
            <button type="button" className="btn sm" disabled={working} onClick={() => void discard()}>
              {t("style.draftDiscard")}
            </button>
          </div>
        </div>
      )}

      {notes != null && phrases != null && <>
        <label>{t("style.notes")}
          <textarea
            rows={4}
            value={notes}
            disabled={working}
            placeholder={t("style.notesPlaceholder")}
            onChange={(e) => setNotes(e.target.value)}
          />
        </label>
        <div className="style-actions">
          <button type="button" className="btn accent sm" disabled={working} onClick={() => void saveNotes()}>
            {busy === "notes" ? t("common.saving") : t("style.saveNotes")}
          </button>
        </div>

        <p className="style-hint style-rules-hint">{t("style.hint")}</p>
        {writer && (!writerEmpty(writer) || writerNotes.trim() !== "" || !followWriter) && (
          <div className="style-inherited" data-testid="style-writer-rules">
            <label className="style-toggle">
              <input
                type="checkbox"
                checked={followWriter}
                disabled={working}
                data-testid="style-follow-writer"
                onChange={(e) => {
                  setFollowWriter(e.target.checked);
                  void saveRules({ followWriter: e.target.checked });
                }}
              />
              {t("style.followWriter")}
            </label>
            <p className="style-hint">{t("style.followWriterHint")}</p>
            {followWriter && (
              <>
                <p className="style-draft-title">{t("style.writerRules")}</p>
                {writerEmpty(writer) && writerNotes.trim() === "" && <p className="style-hint">{t("style.writerEmpty")}</p>}
                {writerNotes.trim() !== "" && (
                  <p className="style-hint style-writer-notes">{t("style.writerNotes", { notes: writerNotes.trim() })}</p>
                )}
                {writer.avoid_phrases.length > 0 && (
                  <p className="style-hint">{t("style.writerPhrases", { phrases: writer.avoid_phrases.join(", ") })}</p>
                )}
                {writer.max_sentence_chars > 0 && !ownLimit && (
                  <p className="style-hint">{t("style.writerLimit", { limit: writer.max_sentence_chars })}</p>
                )}
              </>
            )}
            {onOpenWriterStyle && (
              <button type="button" className="btn ghost sm" onClick={onOpenWriterStyle}>
                {t("style.openWriterStyle")}
              </button>
            )}
          </div>
        )}
        <label>{t("style.avoidPhrases")}
          <textarea
            rows={4}
            value={phrases}
            disabled={working}
            placeholder={t("style.avoidPhrasesPlaceholder")}
            onChange={(e) => setPhrases(e.target.value)}
          />
        </label>
        {limitChoice && followWriter && (
          <>
            <label className="style-toggle">
              <input
                type="checkbox"
                checked={ownLimit}
                disabled={working}
                data-testid="style-own-limit"
                onChange={(e) => setOwnLimit(e.target.checked)}
              />
              {t("style.ownLimit")}
            </label>
            <p className="style-hint">{t("style.ownLimitHint")}</p>
          </>
        )}
        {(usesOwnLimit || !followWriter) && (
          <label>{t("style.maxSentence")}
            <input
              type="number"
              min={0}
              max={2000}
              inputMode="numeric"
              value={maxSentence}
              disabled={working}
              placeholder={t("style.maxSentencePlaceholder")}
              onChange={(e) => setMaxSentence(e.target.value)}
            />
          </label>
        )}
        <label>{t("style.anchor")}
          <select value={anchor} disabled={working} onChange={(e) => setAnchor(e.target.value)}>
            <option value="">{t("style.anchorNone")}</option>
            {scenes.map((scene) => <option key={scene.id} value={scene.id}>{scene.label}</option>)}
          </select>
        </label>
        <AnchorNote
          anchorId={savedAnchor}
          scenes={scenes}
          setVersion={anchorVersion}
          info={comparison?.anchor ?? null}
        />
        {nodeId && comparison && <AnchorComparisonBlock result={comparison} />}
        <div className="style-actions">
          <button type="button" className="btn accent sm" disabled={working} onClick={() => void saveRules()}>
            {busy === "rules" ? t("common.saving") : t("style.save")}
          </button>
          {nodeId && (
            <button type="button" className="btn sm" disabled={working} onClick={() => void check("scene")}>
              {t("style.checkScene")}
            </button>
          )}
          <button type="button" className="btn sm" disabled={working} onClick={() => void check("work")}>
            {t("style.checkWork")}
          </button>
        </div>
      </>}
      <CorrectionExamples projectId={projectId} scenes={scenes} proposedRevision={correctionRevision} />
      {busy === "check" && <p className="style-hint">{t("style.checking")}</p>}
      {report && busy !== "check" && <StyleReport report={report} onOpenNode={onOpenNode} />}
    </section>
  );
}

/** Which scene is the anchor and at which version, or how to choose one. A
 *  work with none is never given one: the writer picks. */
function AnchorNote({ anchorId, scenes, setVersion, info }: Readonly<{
  anchorId: string;
  scenes: NodeRow[];
  setVersion: number;
  info: StyleAnchorComparison["anchor"];
}>) {
  const { t } = useI18n();
  if (anchorId === "") return <p className="style-hint">{t("style.anchorHint")}</p>;
  const scene = scenes.find((s) => s.id === anchorId);
  const label = info?.label ?? scene?.label;
  if (!label) return null;
  const now = info?.content_version ?? scene?.content_version;
  const changed = info ? info.changed : now !== undefined && setVersion > 0 && now !== setVersion;
  return (
    <>
      <p className="style-hint" data-testid="style-anchor-current">{t("style.anchorCurrent", { label, version: setVersion })}</p>
      {changed && now !== undefined && (
        <p className="style-hint style-anchor-changed" role="status">{t("style.anchorChanged", { set: setVersion, now })}</p>
      )}
    </>
  );
}

const COMPARE_MIN_DIALOGUE = 20;
const COMPARE_REASON_KEYS = {
  anchor_deleted: "style.compareReasonAnchorDeleted",
  anchor_other_work: "style.compareReasonAnchorOtherWork",
  same_scene: "style.compareReasonSameScene",
  small_sample: "style.compareReasonSmallSample",
} as const;

function medianText(rhythm: StyleRhythm): string {
  return rhythm.dialogue_median == null ? "–" : String(rhythm.dialogue_median);
}

/** The anchor's dialogue pacing beside this scene's. A suggestion to look,
 *  never a verdict; with too little dialogue it says so instead of a number. */
function AnchorComparisonBlock({ result }: Readonly<{ result: StyleAnchorComparison }>) {
  const { t } = useI18n();
  const { comparison } = result;
  if (comparison.reason === "no_anchor") return null;
  const showNumbers = comparison.status !== "unavailable" || comparison.reason === "small_sample";
  const rows: Array<[string, string, string]> = [
    [t("style.compareDialogue"), String(comparison.anchor.dialogue_paragraphs), String(comparison.target.dialogue_paragraphs)],
    [t("style.compareMedian"), medianText(comparison.anchor), medianText(comparison.target)],
    [t("style.comparePer1000"), String(comparison.anchor.dialogue_per_1000), String(comparison.target.dialogue_per_1000)],
    [t("style.compareRuns", { min: 4 }), String(comparison.anchor.long_runs), String(comparison.target.long_runs)],
  ];
  let verdict: string;
  if (comparison.status === "review") {
    verdict = t("style.compareReview", {
      median: Math.round((comparison.median_ratio ?? 0) * 100),
      density: (comparison.density_ratio ?? 0).toFixed(1),
    });
  } else if (comparison.status === "ok") {
    verdict = t("style.compareOk");
  } else {
    const key = comparison.reason ? COMPARE_REASON_KEYS[comparison.reason] : "style.compareReasonOther";
    verdict = t(key, { min: COMPARE_MIN_DIALOGUE });
  }
  return (
    <div className="style-compare" data-testid="style-compare">
      <p className="style-compare-title">{t("style.compareTitle")}</p>
      {showNumbers && (
        <dl className="style-compare-grid">
          <dt />
          <dd>{t("style.compareAnchorCol")}</dd>
          <dd>{t("style.compareThisCol")}</dd>
          {rows.map(([name, a, b]) => (
            <Fragment key={name}>
              <dt>{name}</dt>
              <dd>{a}</dd>
              <dd>{b}</dd>
            </Fragment>
          ))}
        </dl>
      )}
      <p className={`style-hint style-compare-${comparison.status}`} role="status">{verdict}</p>
    </div>
  );
}

function StyleReport({ report, onOpenNode }: Readonly<{ report: StyleCheckResult; onOpenNode?: (nodeId: string) => void }>) {
  const { t } = useI18n();
  const noRules = report.rules.avoid_phrases.length === 0 && report.rules.max_sentence_chars === 0;
  if (noRules) {
    // Not "no violations": nothing was checked, and saying otherwise would be
    // a clean bill of health nobody earned.
    return <p className="style-result" role="status">{t("style.noRules")}</p>;
  }
  if (report.total === 0) {
    return <p className="style-result" role="status">{t("style.clean", { scenes: report.scenes_checked })}</p>;
  }
  // Whose rule a row broke matters only once there are two lists (#181);
  // with the writer's default style empty the report reads as it always did.
  const layered = (report.rules.writer_phrases?.length ?? 0) > 0 || report.rules.sentence_limit_source === "writer";
  return (
    <div className="style-result" role="status">
      <p>{t("style.found", { total: report.total, scenes: report.scenes_checked })}</p>
      {report.truncated && <p className="style-hint">{t("style.truncated", { shown: report.violations.length })}</p>}
      <ul className="style-violations">
        {report.violations.map((v, i) => (
          // A report is immutable and its rows have no ids, so position is the key.
          <li key={`${v.node_id}-${v.paragraph}-${i}`}>
            <ViolationRow v={v} onOpenNode={onOpenNode} showSource={layered} />
          </li>
        ))}
      </ul>
    </div>
  );
}

function writerEmpty(w: WriterStyleRules): boolean {
  return w.avoid_phrases.length === 0 && w.max_sentence_chars === 0;
}

function violationText(v: StyleViolation, t: ReturnType<typeof useI18n>["t"]): string {
  switch (v.rule) {
    case "sentence_too_long":
      return t("style.ruleSentence", { length: v.length ?? 0, limit: v.limit ?? 0 });
    case "parallel_contrast":
      return t("style.ruleParallel");
    case "narrator_explains":
      return t("style.ruleExplainer");
    case "repeated_line":
      return t("style.ruleRepeated", { label: v.phrase ?? "" });
    case "ending_formula":
      return t("style.ruleEnding", { label: v.phrase ?? "" });
    default:
      return t("style.rulePhrase", { phrase: v.phrase ?? "" });
  }
}

function ViolationRow({ v, onOpenNode, showSource }: Readonly<{ v: StyleViolation; onOpenNode?: (nodeId: string) => void; showSource?: boolean }>) {
  const { t } = useI18n();
  const where = t("style.where", { label: v.label, paragraph: v.paragraph });
  const what = violationText(v, t);
  return (
    <>
      {showSource && v.source && (
        <span className={`style-source style-source-${v.source}`} data-testid="style-violation-source">
          {t(v.source === "writer" ? "style.sourceWriter" : "style.sourceWork")}
        </span>
      )}
      {onOpenNode
        ? <button type="button" className="style-where" onClick={() => onOpenNode(v.node_id)}>{where}</button>
        : <span className="style-where">{where}</span>}
      <span className="style-rule">{what}</span>
      <span className="style-excerpt">{v.excerpt}</span>
    </>
  );
}

/** The work's before/after correction examples (#style-consistency 4).
 *
 *  An example is one fix in the writer's own prose, with the reason. Nothing
 *  here is used until the writer approves that one example: an agent only
 *  proposes. Approving an example is separate from approving a style profile,
 *  and there is no bulk action. Only approved examples reach the brief. */
function CorrectionExamples({ projectId, scenes, proposedRevision }: Readonly<{ projectId: string; scenes: NodeRow[]; proposedRevision: number }>) {
  const { t } = useI18n();
  const [items, setItems] = useState<StyleCorrection[] | null>(null);
  const [revision, setRevision] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [before, setBefore] = useState("");
  const [after, setAfter] = useState("");
  const [reason, setReason] = useState("");
  const [sceneType, setSceneType] = useState("");

  const reload = () => setRevision((n) => n + 1);
  // An agent's proposal arrives as proposedRevision (the section hears the
  // tool call); the engine's own change event covers the rest.
  useEngineEvent<{ project_id?: string }>("style-corrections-changed", (event) => {
    if (event?.project_id && event.project_id !== projectId) return;
    reload();
  });
  useEffect(() => {
    let cancelled = false;
    styleApi.listCorrections(projectId).then((list) => {
      if (!cancelled) setItems(list);
    }).catch((e) => { if (!cancelled) setError(e); });
    return () => { cancelled = true; };
  }, [projectId, revision, proposedRevision]);

  const act = async (work: () => Promise<unknown>) => {
    setBusy(true);
    setError(null);
    try {
      await work();
      reload();
    } catch (e) {
      setError(e);
    } finally {
      setBusy(false);
    }
  };
  const decide = (id: string, decision: "approve" | "reject" | "withdraw") =>
    act(() => styleApi.decideCorrection(projectId, id, decision));

  const complete = before.trim() !== "" && after.trim() !== "" && reason.trim() !== "";
  const add = () => act(async () => {
    await styleApi.addCorrection({
      project_id: projectId, before: before.trim(), after: after.trim(), reason: reason.trim(), scene_type: sceneType.trim(),
    });
    setBefore(""); setAfter(""); setReason(""); setSceneType("");
  });

  return (
    <div className="style-corrections" data-testid="style-corrections">
      <p className="style-draft-title">{t("style.corrections.title")}</p>
      <p className="style-hint">{t("style.corrections.hint")}</p>
      {error != null && <p role="alert">{rpcErrorMessage(error, t)}</p>}
      {items != null && items.length === 0 && <p className="style-hint">{t("style.corrections.empty")}</p>}
      {items != null && items.length > 0 && (
        <ul className="style-correction-list">
          {items.map((c) => {
            const label = scenes.find((s) => s.id === c.node_id)?.label;
            const source = label
              ? t("style.corrections.source", { label, version: c.source_version })
              : t("style.corrections.sourceGone", { version: c.source_version });
            return (
              <li key={c.id} data-testid={`correction-${c.id}`} className={`style-correction style-correction-${c.status}`}>
                <p className="style-correction-reason">{c.reason}</p>
                <p className="style-correction-change">{c.before} → {c.after}</p>
                <p className="style-hint">
                  {t(`style.corrections.${c.status}`)} · {c.author === "agent" ? t("style.corrections.byAgent") : t("style.corrections.byWriter")}
                  {c.scene_type !== "" && ` · ${c.scene_type}`} · {source}
                </p>
                <div className="style-actions">
                  {c.status === "proposed" && (
                    <>
                      <button type="button" className="btn accent sm" disabled={busy} onClick={() => void decide(c.id, "approve")}>{t("style.corrections.approve")}</button>
                      <button type="button" className="btn sm" disabled={busy} onClick={() => void decide(c.id, "reject")}>{t("style.corrections.reject")}</button>
                    </>
                  )}
                  {c.status === "approved" && (
                    <button type="button" className="btn sm" disabled={busy} onClick={() => void decide(c.id, "withdraw")}>{t("style.corrections.withdraw")}</button>
                  )}
                  {c.status === "withdrawn" && (
                    <button type="button" className="btn sm" disabled={busy} onClick={() => void decide(c.id, "approve")}>{t("style.corrections.approveAgain")}</button>
                  )}
                  <button type="button" className="btn ghost sm" disabled={busy} onClick={() => void act(() => styleApi.deleteCorrection(projectId, c.id))}>{t("style.corrections.delete")}</button>
                </div>
              </li>
            );
          })}
        </ul>
      )}
      <p className="style-hint">{t("style.corrections.addTitle")}</p>
      <label>{t("style.corrections.before")}
        <textarea rows={2} maxLength={600} value={before} disabled={busy} onChange={(e) => setBefore(e.target.value)} />
      </label>
      <label>{t("style.corrections.after")}
        <textarea rows={2} maxLength={600} value={after} disabled={busy} onChange={(e) => setAfter(e.target.value)} />
      </label>
      <label>{t("style.corrections.reason")}
        <input type="text" maxLength={300} value={reason} disabled={busy} onChange={(e) => setReason(e.target.value)} />
      </label>
      <label>{t("style.corrections.sceneType")}
        <input type="text" maxLength={20} value={sceneType} disabled={busy} onChange={(e) => setSceneType(e.target.value)} />
      </label>
      <div className="style-actions">
        <button type="button" className="btn accent sm" disabled={busy || !complete} onClick={() => void add()}>{t("style.corrections.add")}</button>
      </div>
    </div>
  );
}
