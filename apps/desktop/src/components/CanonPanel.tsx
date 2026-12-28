import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type MutableRefObject } from "react";
import { ChevronLeft, ChevronRight, Plus, Search, X } from "lucide-react";
import { useEngineEvent } from "../hooks/useEngineEvent";
import type { McpChangedPayload } from "../hooks/useMcpChanges";
import { changesContinuity } from "../lib/agentTools";
import { continuity as continuityApi, entities as entitiesApi, proposals as proposalsApi } from "../lib/rpc";
import type { ContinuityChangedPayload, Entity, EntityKind, PassageTarget } from "../lib/types";
import type { FindImpact, ImpactTarget } from "../lib/writerTools";
import { countContradictions } from "../lib/worldReview";
import { useI18n } from "../lib/i18n";
import { rpcErrorMessage } from "../lib/rpcMessage";
import { CanonAddForm, ENTITY_KINDS } from "./CanonAddForm";
import { ContinuitySection } from "./ContinuitySection";
import { LedgerSection, type AutoReview } from "./LedgerSection";
import { SettlementPending } from "./SettlementPending";
import { WorldAiButton, WorldAiStrip, type WorldAiBlock } from "./WorldAi";
import { clearWorldRun, useWorldAi } from "../lib/worldAi";
import "./CanonPanel.css";

/** The work's own record: who is in it, where it happens, what its rules are.
 *
 *  The list is what the panel is for, so it is what the panel opens on, with
 *  nothing above it but the search and the kinds. What waits for the writer
 *  and what the story has recorded are a step away, each on its own screen.
 *
 *  It deliberately sits beside the Fact Book rather than inside it. The Fact
 *  Book is about the real world — a claim and the source that backs it. This
 *  is about the invented one.
 */

type Screen = "list" | "review" | "records" | "ledger" | "continuity";

/** Where the writer was, kept by the caller: opening a sheet takes the slot
 *  and unmounts this panel, and coming back must not start over. */
export interface CanonMemory {
  projectId: string;
  screen: Screen;
  kind: EntityKind | "all";
  query: string;
  scroll: number;
  focusRequest: number | null;
}

interface Props {
  impactTarget?: ImpactTarget;
  impactBusy?: boolean;
  onFindImpact?: FindImpact;
  /** Whether the automatic checks run, shown on the ledger's screen. */
  autoReview?: AutoReview;
  onRebuildIndex?: () => Promise<void>;
  projectId: string;
  onOpenEntity: (entityId: string) => void;
  onClose: () => void;
  /** Bumped by the caller when an agent or another panel changed the work. */
  refreshKey?: number;
  /** The scene open in the editor. */
  nodeId?: string;
  /** Opens a scene named by a ledger entry or a continuity observation. */
  onOpenNode?: (nodeId: string) => void;
  /** Opens the Fact Book at a continuity observation's fact ref. */
  onOpenFact?: (factId: string) => void;
  /** Opens the foreshadowing map (#386 A). */
  onOpenForeshadowMap?: () => void;
  /** Opens the relationship graph (#386 B2). */
  onOpenRelationshipGraph?: () => void;
  /** Opens a scene at a continuity observation's cited paragraph. */
  onRevealPassage?: (target: PassageTarget) => void;
  /** Opens the suggestions inbox (story-assist Phase 3). Without it the
   *  pending suggestions are neither counted nor shown. */
  onOpenProposals?: () => void;
  /** Bumped by the caller (ContextPanel's open-observations badge, an impact
   *  check) to go straight to the continuity screen. Forwarded verbatim —
   *  see ContinuitySection's own doc comment on focusRequest. */
  continuityFocusRequest?: number | null;
  memory?: MutableRefObject<CanonMemory | null>;
  /** The AI button; without it, there is no agent here to run it. */
  ai?: { blocked: WorldAiBlock };
}

export function CanonPanel({
  projectId, onOpenEntity, onClose, refreshKey = 0, nodeId, onOpenNode, onOpenFact, autoReview, onRebuildIndex,
  impactTarget, impactBusy, onFindImpact, onOpenProposals, continuityFocusRequest = null, onRevealPassage,
  onOpenForeshadowMap, onOpenRelationshipGraph, memory, ai,
}: Readonly<Props>) {
  const { t } = useI18n();
  const kept = memory?.current?.projectId === projectId ? memory.current : null;
  const asked = continuityFocusRequest != null && continuityFocusRequest !== kept?.focusRequest;
  const [screen, setScreen] = useState<Screen>(asked ? "continuity" : kept?.screen ?? "list");
  const [kind, setKind] = useState<EntityKind | "all">(kept?.kind ?? "all");
  const [query, setQuery] = useState(kept?.query ?? "");
  const scroll = useRef(kept?.scroll ?? 0);
  const [adding, setAdding] = useState(false);
  const [all, setAll] = useState<Entity[] | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [pendingProposals, setPendingProposals] = useState(0);
  const [contradictions, setContradictions] = useState(0);
  const [reviewRevision, setReviewRevision] = useState(0);

  const remember = useCallback(() => {
    if (memory) memory.current = { projectId, screen, kind, query, scroll: scroll.current, focusRequest: continuityFocusRequest };
  }, [memory, projectId, screen, kind, query, continuityFocusRequest]);
  useEffect(remember, [remember]);

  // A badge click while the panel is already open.
  const lastRequest = useRef(continuityFocusRequest);
  useEffect(() => {
    if (continuityFocusRequest === lastRequest.current) return;
    lastRequest.current = continuityFocusRequest;
    if (continuityFocusRequest != null) setScreen("continuity");
  }, [continuityFocusRequest]);

  const load = useCallback(async () => {
    setError(null);
    try {
      setAll(await entitiesApi.list(projectId));
    } catch (e) {
      setError(e);
    }
  }, [projectId]);
  useEffect(() => { void load(); }, [load, refreshKey]);

  useEngineEvent<McpChangedPayload>("mcp-changed", (event) => {
    if (event.project_id && event.project_id !== projectId) return;
    if (changesContinuity(event.tool)) setReviewRevision((n) => n + 1);
  });
  // The writer settling an observation fires this one, not mcp-changed.
  useEngineEvent<ContinuityChangedPayload>("continuity-changed", (event) => {
    if (event.project_id && event.project_id !== projectId) return;
    setReviewRevision((n) => n + 1);
  });
  useEffect(() => {
    let cancelled = false;
    // Counts only: a failed one stays as it was rather than taking the list down.
    proposalsApi.pendingCount(projectId).then((res) => { if (!cancelled) setPendingProposals(res.count); }).catch(() => {});
    continuityApi.list(projectId).then((res) => { if (!cancelled) setContradictions(countContradictions(res.checks)); }).catch(() => {});
    return () => { cancelled = true; };
  }, [projectId, refreshKey, reviewRevision]);
  const proposalCount = onOpenProposals ? pendingProposals : 0;
  const { run: aiRun } = useWorldAi({ projectId });
  const aiRunning = aiRun != null && aiRun.phase !== "over";
  const [aiOpen, setAiOpen] = useState(aiRunning);
  // A pair is only worth showing while both of it are still there.
  const similar = (aiRun?.similar ?? []).filter((p) => [p.a, p.b].every((id) => all?.some((e) => e.id === id)));
  const waiting = proposalCount + contradictions + similar.length;

  const shown = useMemo(() => {
    const needle = query.trim().toLowerCase();
    return (all ?? [])
      .filter((e) => kind === "all" || e.kind === kind)
      .filter((e) => {
        if (!needle) return true;
        // Aliases matter here: the writer looks for the name they used in the
        // prose, which is often not the canonical one.
        const hay = [e.name, e.role, e.summary, ...(e.aliases ?? [])].join(" ").toLowerCase();
        return hay.includes(needle);
      })
      .sort((a, b) => a.name.localeCompare(b.name));
  }, [all, kind, query]);

  const list = useRef<HTMLDivElement>(null);
  const loaded = all != null;
  useLayoutEffect(() => {
    if (screen === "list" && loaded && list.current) list.current.scrollTop = scroll.current;
  }, [screen, loaded]);

  // Moving to another screen takes the focus along. Not on mount: opening the
  // panel leaves the writer's caret where it was, unless they asked for a result.
  const heading = useRef<HTMLHeadingElement>(null);
  const lastScreen = useRef<Screen | null>(asked ? null : screen);
  useEffect(() => {
    if (lastScreen.current === screen) return;
    lastScreen.current = screen;
    heading.current?.focus();
  }, [screen]);

  const titles: Record<Screen, string> = {
    list: t("canon.title"),
    review: t("canon.review"),
    records: t("canon.records"),
    ledger: t("ledger.title"),
    continuity: t("continuity.title"),
  };

  return (
    <aside
      className="panel canon-panel"
      onMouseDown={(e) => e.stopPropagation()}
      onKeyDown={(e) => {
        if (e.key === "Escape" && screen !== "list" && !e.nativeEvent.isComposing) {
          e.stopPropagation();
          setScreen("list");
        }
      }}
    >
      <div className="panel-head">
        {screen !== "list" && (
          <button type="button" className="panel-back" onClick={() => setScreen("list")}>
            <ChevronLeft size={16} /> {t("canon.title")}
          </button>
        )}
        <h2 className="ttl" tabIndex={-1} ref={heading}>{titles[screen]}</h2>
        {screen === "list" && ai && (
          <WorldAiButton label={t("worldAi.button.list")} open={aiOpen} blocked={ai.blocked} onToggle={() => setAiOpen(!aiOpen)} />
        )}
        {screen === "list" && (
          <button type="button" className="panel-close" onClick={() => setAdding(!adding)} aria-expanded={adding} aria-label={t("canon.add")} title={t("canon.add")}>
            <Plus size={17} />
          </button>
        )}
        <button type="button" className="panel-close" onClick={onClose} aria-label={t("common.close")}>
          <X size={16} />
        </button>
      </div>

      {screen === "list" && <>
        {ai && aiOpen && <WorldAiStrip projectId={projectId} blocked={ai.blocked} onShowResults={() => setScreen("review")} />}
        <div className="canon-controls">
          {adding && (
            <CanonAddForm
              projectId={projectId}
              initialKind={kind === "all" ? "character" : kind}
              onOpen={onOpenEntity}
              onCancel={() => setAdding(false)}
            />
          )}
          <label className="canon-search">
            <Search size={13} aria-hidden="true" />
            <input
              type="search"
              value={query}
              aria-label={t("canon.searchLabel")}
              placeholder={t("canon.searchPlaceholder")}
              onChange={(e) => setQuery(e.target.value)}
            />
          </label>
          <div className="canon-kinds" role="tablist" aria-label={t("canon.kindsLabel")}>
            {(["all", ...ENTITY_KINDS] as const).map((k) => (
              <button
                key={k}
                type="button"
                role="tab"
                aria-selected={kind === k}
                className={kind === k ? "is-active" : ""}
                onClick={() => setKind(k)}
              >
                {k === "all" ? t("canon.kind.all") : t(`entity.kind.${k}`)}
              </button>
            ))}
          </div>
        </div>

        <div
          className="canon-list panel-scroll"
          ref={list}
          onScroll={(e) => { scroll.current = e.currentTarget.scrollTop; remember(); }}
        >
          {error != null && <p className="canon-empty" role="alert">{rpcErrorMessage(error, t)}</p>}
          {!loaded && error == null && <p className="canon-empty">{t("common.loading")}</p>}
          {loaded && error == null && shown.length === 0 && (
            <p className="canon-empty">
              {query.trim() ? t("canon.noMatches")
                : kind !== "all" && all.length > 0 ? t(`canon.empty.${kind}`)
                : t("canon.empty")}
            </p>
          )}
          {shown.map((e) => (
            <button key={e.id} type="button" className="canon-row" onClick={() => onOpenEntity(e.id)}>
              <span className="canon-name">{e.name}</span>
              <span className="canon-role">{e.role || t(`entity.kind.${e.kind}`)}</span>
            </button>
          ))}
        </div>

        <div className="canon-foot">
          <button type="button" className="nav-row" onClick={() => setScreen("review")}>
            <span>{t("canon.review")}</span>
            {waiting > 0 && <span className="canon-count">{waiting}</span>}
            <ChevronRight size={15} aria-hidden="true" />
          </button>
          <button type="button" className="nav-row" onClick={() => setScreen("records")}>
            <span>{t("canon.records")}</span>
            <span className="nav-row-hint">{t("canon.records.hint")}</span>
            <ChevronRight size={15} aria-hidden="true" />
          </button>
        </div>
      </>}

      {screen === "review" && (
        <div className="panel-scroll">
          {proposalCount > 0 && (
            <button type="button" className="nav-row" onClick={onOpenProposals}>
              <span>{t("canon.review.proposals")}</span>
              <span className="canon-count">{proposalCount}</span>
              <ChevronRight size={15} aria-hidden="true" />
            </button>
          )}
          {waiting === 0 && <p className="canon-empty">{t("canon.review.empty")}</p>}
          {similar.length > 0 && (
            <section aria-label={t("worldAi.similar.title")}>
              <div className="wai-pair-head">
                <h3>{t("worldAi.similar.title")}</h3>
                <span className="wai-note">{t("worldAi.similar.hint")}</span>
                <button type="button" className="link-btn" onClick={() => clearWorldRun({ projectId })}>{t("worldAi.similar.dismiss")}</button>
              </div>
              {similar.map((p) => (
                <div className="wai-pair" key={p.a + p.b}>
                  <span>
                    <button type="button" className="link-btn" onClick={() => onOpenEntity(p.a)}>{p.a_name}</button>
                    {" · "}
                    <button type="button" className="link-btn" onClick={() => onOpenEntity(p.b)}>{p.b_name}</button>
                  </span>
                  <p>{p.reason}</p>
                </div>
              ))}
            </section>
          )}
          {contradictions > 0 && (
            <ContinuitySection
              contradictionsOnly
              projectId={projectId}
              onOpenNode={onOpenNode}
              onOpenEntity={onOpenEntity}
              onOpenFact={onOpenFact}
              onRevealPassage={onRevealPassage}
            />
          )}
        </div>
      )}

      {screen === "records" && (
        <div className="panel-scroll">
          <button type="button" className="nav-row" onClick={() => setScreen("ledger")}>
            <span>{t("ledger.title")}</span>
            <span className="nav-row-hint">{t("canon.records.ledgerHint")}</span>
            <ChevronRight size={15} aria-hidden="true" />
          </button>
          <button type="button" className="nav-row" onClick={() => setScreen("continuity")}>
            <span>{t("continuity.title")}</span>
            <ChevronRight size={15} aria-hidden="true" />
          </button>
          {onOpenRelationshipGraph && (
            <button type="button" className="nav-row" data-testid="canon-open-graph" onClick={onOpenRelationshipGraph}>
              <span>{t("relGraph.title")}</span>
              <ChevronRight size={15} aria-hidden="true" />
            </button>
          )}
          {onOpenForeshadowMap && (
            <button type="button" className="nav-row" data-testid="canon-open-foreshadow" onClick={onOpenForeshadowMap}>
              <span>{t("foreshadow.title")}</span>
              <ChevronRight size={15} aria-hidden="true" />
            </button>
          )}
        </div>
      )}

      {screen === "ledger" && (
        <div className="panel-scroll">
          <SettlementPending projectId={projectId} refreshKey={refreshKey} onOpenNode={onOpenNode} />
          <LedgerSection onFindImpact={onFindImpact} projectId={projectId} nodeId={nodeId} onOpenNode={onOpenNode} autoReview={autoReview} onRebuildIndex={onRebuildIndex} />
        </div>
      )}

      {screen === "continuity" && (
        <div className="panel-scroll">
          <ContinuitySection
            projectId={projectId}
            nodeId={nodeId}
            onOpenNode={onOpenNode}
            onOpenEntity={onOpenEntity}
            onOpenFact={onOpenFact}
            onRevealPassage={onRevealPassage}
            impactTarget={impactTarget}
            impactBusy={impactBusy}
            focusRequest={continuityFocusRequest}
          />
        </div>
      )}
    </aside>
  );
}
