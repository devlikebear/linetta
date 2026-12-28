import { ScenePlanField } from "./ScenePlanField";
import { useEffect, useRef, useState, type CSSProperties, type KeyboardEvent } from "react";
import type { CharCountBasis, NodeRow, Project, Entity, EntityKind } from "../lib/types";
import { charCountBasisOf } from "../lib/charCount";
import { ManuscriptPages } from "./ManuscriptPages";
import { changesContinuity } from "../lib/agentTools";
import { projects as projectsApi, continuity as continuityApi, settings as settingsApi } from "../lib/rpc";
import { rpcErrorMessage } from "../lib/rpcMessage";
import { PlotPanel } from "./PlotPanel";
import { User, MapPin, Box, Lightbulb, Book, Search } from "../lib/icons";
import { X } from "lucide-react";
import { InlineEditableText } from "./InlineEditableText";
import { CharCountPresetPicker } from "./CharCountPresetPicker";
import { EpisodeRuleOffer } from "./EpisodeRuleOffer";
import { lengthRuleOf, validLengthRule } from "../lib/charCountPresets";
import { localeForLanguage, useI18n } from "../lib/i18n";
import type { EpisodeStatusCounts } from "../hooks/useFirstLeaf";
import { ArtStyleSection } from "./ArtStyleSection";
import { StyleRow } from "./StylePanel";
import { ProseField } from "./ProseField";
import { StatsSection } from "./StatsSection";
import { SubmissionCheck } from "./SubmissionCheck";
import { DirectionSection } from "./DirectionSection";
import { useEngineEvent } from "../hooks/useEngineEvent";
import type { McpChangedPayload } from "../hooks/useMcpChanges";
import type { ContinuityChangedPayload } from "../lib/types";
import "./ContextPanel.css";

export type SaveStatus =
  | { kind: "idle" }
  | { kind: "saving" }
  | { kind: "saved"; at: number }
  | { kind: "error"; message: string };

interface Props {
  project: Project;
  node: NodeRow;
  charCount: number;
  todayChars?: number | null;
  episodeStock?: EpisodeStatusCounts | null;
  statsRefreshKey?: number | null;
  typewriter: boolean;
  onToggleTypewriter: () => void;
  saveStatus: SaveStatus;
  mentionedEntities: Entity[];
  onMentionClick: (entityId: string) => void;
  onAutoMention?: () => void;
  autoMentionBusy?: boolean;
  /** Registered names found in the prose but not yet linked. */
  autoMentionFound?: number;
  onOpenThread: (threadId: string) => void;
  onProjectChanged?: (project: Project) => void;
  onProjectTitleChange?: (title: string) => void | Promise<void>;
  tourTarget?: string;
  /** Opens Story World's continuity section, scoped to this scene
   *  (story-assist Phase 2). Omitted entirely when the caller has not
   *  wired it, the same optional-prop convention onAutoMention follows. */
  onOpenContinuity?: () => void;
  /** Opens the work's style on its own screen. */
  onOpenStyle?: () => void;
  /** Opens a scene: a short episode in the submission check leads there. */
  onOpenScene?: (nodeId: string) => void;
  onClose?: () => void;
}

const KIND_META: Record<EntityKind, { color: string; Icon: typeof User }> = {
  character: { color: "var(--t-sienna)", Icon: User },
  place: { color: "var(--t-teal)", Icon: MapPin },
  item: { color: "var(--t-olive)", Icon: Box },
  concept: { color: "var(--t-plum)", Icon: Lightbulb },
};

// Word-count target by length_target. Mirrors the spirit of the mockup's
// progress bar (작품 전체 단어 / 목표).
const TARGET_WORDS: Record<Project["length_target"], number> = {
  flash: 1000,
  short: 7500,
  novella: 40000,
  novel: 90000,
  series: 200000,
};

// Story-assist Phase 1's collapse state. Read/write failures (storage
// disabled, quota, a non-browser test environment) are ignored — the
// section simply falls back to closed, where its heading still says what is set.
const DIRECTION_COLLAPSED_KEY = "linetta:direction:collapsed";

function readDirectionCollapsed(): boolean {
  try {
    return window.localStorage.getItem(DIRECTION_COLLAPSED_KEY) !== "0";
  } catch {
    return true;
  }
}

function storeDirectionCollapsed(collapsed: boolean) {
  try {
    window.localStorage.setItem(DIRECTION_COLLAPSED_KEY, collapsed ? "1" : "0");
  } catch {
    /* benign; the collapse state just does not persist this session */
  }
}

type ContextTab = "scene" | "work";
const TABS: ContextTab[] = ["scene", "work"];
const TAB_KEY = "linetta:context:tab";

function readTab(): ContextTab {
  try {
    return window.localStorage.getItem(TAB_KEY) === "work" ? "work" : "scene";
  } catch {
    return "scene";
  }
}

export function ContextPanel({ project, node, charCount, todayChars = null, episodeStock = null, statsRefreshKey = null, typewriter, onToggleTypewriter, saveStatus, mentionedEntities, onMentionClick, onAutoMention, autoMentionBusy, autoMentionFound = 0, onOpenThread, onProjectChanged, onProjectTitleChange, tourTarget, onOpenContinuity, onOpenStyle, onOpenScene, onClose }: Readonly<Props>) {
  const { language, t } = useI18n();
  const locale = localeForLanguage(language);
  const target = TARGET_WORDS[project.length_target] ?? 90000;
  const pct = target > 0 ? Math.min(100, Math.round((project.word_count / target) * 100)) : 0;
  const isWebnovelProject = project.outline_preset === "webnovel";
  const episodeCharTarget = project.episode_char_target > 0 ? project.episode_char_target : 5000;

  // story-assist Phase 2: how many open continuity observations this scene
  // carries, for a badge the writer can act on without opening Story World
  // first just to find out. Fetched work-wide (continuity.open_counts) and
  // looked up by node id, rather than once per scene, since the writer
  // moves between scenes far more often than an agent reports a new check.
  const [continuityCounts, setContinuityCounts] = useState<Record<string, number>>({});
  useEffect(() => {
    let cancelled = false;
    continuityApi
      .openCounts(project.id)
      .then((res) => {
        if (!cancelled) setContinuityCounts(res.counts);
      })
      .catch(() => {
        /* The badge just stays off; it is a convenience, not a status the
           writer depends on to know their work is safe. */
      });
    return () => {
      cancelled = true;
    };
  }, [project.id]);
  useEngineEvent<McpChangedPayload>("mcp-changed", (event) => {
    if (event.project_id && event.project_id !== project.id) return;
    if (!changesContinuity(event.tool)) return;
    continuityApi
      .openCounts(project.id)
      .then((res) => setContinuityCounts(res.counts))
      .catch(() => {});
  });
  // continuity.set_status (the writer resolving or dismissing an
  // observation from Story World, in this window or another) does not fire
  // mcp-changed — that event is for an agent's own tool calls — so the
  // badge would otherwise keep showing a count the writer already acted on
  // until something unrelated remounted this panel.
  useEngineEvent<ContinuityChangedPayload>("continuity-changed", (event) => {
    if (event.project_id && event.project_id !== project.id) return;
    continuityApi
      .openCounts(project.id)
      .then((res) => setContinuityCounts(res.counts))
      .catch(() => {});
  });
  const continuityOpenCount = continuityCounts[node.id] ?? 0;
  const [overview, setOverview] = useState(project.outline ?? "");
  const [synopsis, setSynopsis] = useState(project.synopsis ?? "");
  const [synopsisBusy, setSynopsisBusy] = useState<"rewrite" | "clear" | null>(null);
  // The rewrite button is there only while AI summaries are on (#135): it
  // sends the work's summaries to the writer's provider.
  const [synopsisRewriteOn, setSynopsisRewriteOn] = useState(false);
  const [confirmRewrite, setConfirmRewrite] = useState(false);
  const [synopsisError, setSynopsisError] = useState<string | null>(null);
  useEffect(() => {
    let cancelled = false;
    settingsApi
      .get()
      .then((s) => {
        if (!cancelled) setSynopsisRewriteOn(s.summarizer_provider_enabled === true);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, []);
  const overviewSaveTimer = useRef<number | null>(null);
  const synopsisSaveTimer = useRef<number | null>(null);
  const [directionCollapsed, setDirectionCollapsed] = useState<boolean>(() => readDirectionCollapsed());

  const [tab, setTab] = useState<ContextTab>(readTab);
  const tabButtons = useRef<Partial<Record<ContextTab, HTMLButtonElement | null>>>({});
  const openTab = (next: ContextTab) => {
    setTab(next);
    try {
      window.localStorage.setItem(TAB_KEY, next);
    } catch {
      /* benign; the tab just is not remembered */
    }
  };
  const onTabKeyDown = (e: KeyboardEvent) => {
    if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
    e.preventDefault();
    const next: ContextTab = tab === "scene" ? "work" : "scene";
    openTab(next);
    tabButtons.current[next]?.focus();
  };

  const toggleDirectionCollapsed = (collapsed: boolean) => {
    setDirectionCollapsed(collapsed);
    storeDirectionCollapsed(collapsed);
  };

  useEffect(() => {
    setOverview(project.outline ?? "");
    setSynopsis(project.synopsis ?? "");
  }, [project.id, project.outline, project.synopsis]);

  useEffect(() => () => {
    if (overviewSaveTimer.current) window.clearTimeout(overviewSaveTimer.current);
    if (synopsisSaveTimer.current) window.clearTimeout(synopsisSaveTimer.current);
  }, []);

  const saveOverview = (next: string) => {
    setOverview(next);
    if (overviewSaveTimer.current) window.clearTimeout(overviewSaveTimer.current);
    overviewSaveTimer.current = window.setTimeout(async () => {
      try {
        const updated = await projectsApi.update({ id: project.id, outline: next });
        onProjectChanged?.(updated);
      } catch {
        /* benign; keep local draft */
      }
    }, 600);
  };

  const saveSynopsis = (next: string) => {
    setSynopsis(next);
    if (synopsisSaveTimer.current) window.clearTimeout(synopsisSaveTimer.current);
    synopsisSaveTimer.current = window.setTimeout(async () => {
      try {
        const updated = await projectsApi.update({ id: project.id, synopsis: next });
        onProjectChanged?.(updated);
      } catch {
        /* benign; keep local draft */
      }
    }, 600);
  };

  const lengthRule = lengthRuleOf(project);
  const [lengthRangeError, setLengthRangeError] = useState(false);
  /** Saves one of the episode length fields; a value that would leave the
   *  minimum, target and maximum out of order is refused here and by the
   *  engine, and the field goes back to what the work has. */
  const saveEpisodeLength = async (
    field: "episode_char_target" | "episode_char_min" | "episode_char_max",
    next: string,
  ) => {
    const compact = next.replace(/,/g, "").trim();
    const bound = field !== "episode_char_target";
    const parsed = bound && compact === "" ? 0 : Number.parseInt(compact, 10);
    if (!/^\d*$/.test(compact) || Number.isNaN(parsed) || (!bound && parsed <= 0)) {
      throw new Error("invalid episode length");
    }
    if (!validLengthRule({ ...lengthRule, [field]: parsed })) {
      setLengthRangeError(true);
      throw new Error("episode length out of order");
    }
    setLengthRangeError(false);
    const updated = await projectsApi.update({ id: project.id, [field]: parsed });
    onProjectChanged?.(updated);
  };
  const saveEpisodeTarget = (next: string) => saveEpisodeLength("episode_char_target", next);

  const charCountBasis = charCountBasisOf(project);
  const basisLabel = charCountBasis === "with_spaces" ? t("workspace.charCountWithSpaces") : t("workspace.charCountWithoutSpaces");
  const [basisBusy, setBasisBusy] = useState(false);
  const saveCharCountBasis = async (next: CharCountBasis) => {
    if (next === charCountBasis) return;
    setBasisBusy(true);
    try {
      const updated = await projectsApi.update({ id: project.id, char_count_basis: next });
      onProjectChanged?.(updated);
    } catch {
      /* benign; the select stays on the basis the work still has */
    } finally {
      setBasisBusy(false);
    }
  };

  const rewriteSynopsis = async () => {
    if (synopsisSaveTimer.current) window.clearTimeout(synopsisSaveTimer.current);
    setConfirmRewrite(false);
    setSynopsisError(null);
    setSynopsisBusy("rewrite");
    try {
      const updated = await projectsApi.rewriteSynopsis(project.id);
      setSynopsis(updated.synopsis ?? "");
      onProjectChanged?.(updated);
    } catch (err) {
      setSynopsisError(rpcErrorMessage(err, t));
    } finally {
      setSynopsisBusy(null);
    }
  };
  // The writer's own synopsis is not kept, so replacing one asks first.
  const askRewriteSynopsis = () => {
    if (synopsis.trim() === "") void rewriteSynopsis();
    else setConfirmRewrite(true);
  };

  const clearSynopsis = async () => {
    if (synopsisSaveTimer.current) window.clearTimeout(synopsisSaveTimer.current);
    setSynopsisBusy("clear");
    try {
      const updated = await projectsApi.clearSynopsis(project.id);
      setSynopsis(updated.synopsis ?? "");
      onProjectChanged?.(updated);
    } catch {
      /* benign; leave current synopsis visible */
    } finally {
      setSynopsisBusy(null);
    }
  };

  return (
    <aside className="panel ctx-panel" data-tour={tourTarget}>
      <div className="panel-head">
        <span className="ttl">
          <span className="ic"><Book size={16} /></span>
          <InlineEditableText
            value={project.title}
            ariaLabel={t("workspace.novelTitle")}
            className="panel-title-input"
            onCommit={async (title) => { await onProjectTitleChange?.(title); }}
          />
        </span>
        <span className="sub">{t(`workspace.status.${node.status}`)}</span>
        {onClose && (
          <button type="button" className="panel-close" onClick={onClose} aria-label={t("common.close")} title={t("common.close")}>
            <X size={17} />
          </button>
        )}
      </div>

      <div className="ctx-tabs" role="tablist" onKeyDown={onTabKeyDown}>
        {TABS.map((id) => (
          <button
            key={id}
            ref={(el) => { tabButtons.current[id] = el; }}
            type="button"
            role="tab"
            id={`ctx-tab-${id}`}
            aria-controls={`ctx-panel-${id}`}
            aria-selected={tab === id}
            tabIndex={tab === id ? 0 : -1}
            onClick={() => openTab(id)}
          >
            {id === "scene" ? t("workspace.thisScene") : t("workspace.contextWork")}
          </button>
        ))}
      </div>

      {/* Both tabs stay mounted: an unsaved draft, a running save and the
          scroll position survive a look at the other one. */}
      <div className="panel-scroll" role="tabpanel" id="ctx-panel-scene" aria-labelledby="ctx-tab-scene" hidden={tab !== "scene"}>
        <div className="sec">
          <div className="stat-row">
            <span className="stat-big">{charCount.toLocaleString(locale)}</span>
            <span className="stat-unit">{t("workspace.charUnit")}</span>
            <span style={{ flex: 1 }} />
            <SaveStatusPill status={saveStatus} />
          </div>
          {todayChars !== null && (
            <div className="scene-today">
              {t("workspace.todayChars", { count: todayChars.toLocaleString(locale) })}
            </div>
          )}
          {continuityOpenCount > 0 && onOpenContinuity && (
            <button type="button" className="chip continuity-chip" data-testid="continuity-open-badge" onClick={onOpenContinuity}>
              {t("continuity.openBadge", { count: String(continuityOpenCount) })}
            </button>
          )}
        </div>

        {/* 작가 방향 — the writer's own current focus and this scene's intent
            (story-assist Phase 1). Ahead of the plan, as in the story brief. */}
        <DirectionSection
          projectId={project.id}
          nodeId={node.id}
          collapsed={directionCollapsed}
          onToggleCollapsed={toggleDirectionCollapsed}
        />
        <ScenePlanField nodeId={node.id} plan={node.plan ?? ""} />

        {/* 등장 — mentioned entities */}
        <div className="sec">
          <h4>
            <span>{t("workspace.mentions")} <span style={{ color: "var(--muted-2)" }}>{mentionedEntities.length}</span></span>
            {onAutoMention && (
              <span className="sec-actions">
                <button type="button" onClick={onAutoMention} disabled={!!autoMentionBusy}>
                  <Search size={11} /> {autoMentionBusy
                    ? t("workspace.scanning")
                    : autoMentionFound > 0
                      ? t("workspace.scanSceneFound", { count: autoMentionFound })
                      : t("workspace.scanScene")}
                </button>
              </span>
            )}
          </h4>
          {mentionedEntities.length === 0 && (
            <p className="sec-empty">{t("workspace.noMentionedEntities")}</p>
          )}
          <div className="ent-chips">
            {mentionedEntities.map((e) => {
              const { color, Icon } = KIND_META[e.kind];
              return (
                <button
                  key={e.id}
                  type="button"
                  className="ent-chip"
                  style={{ "--av": color } as CSSProperties}
                  onClick={() => onMentionClick(e.id)}
                >
                  <Icon size={13} />
                  <span className="nm">{e.name}</span>
                  {e.role && <span className="rl">{e.role}</span>}
                </button>
              );
            })}
          </div>
        </div>

        {/* 플롯 — storylines + beats */}
        <PlotPanel
          project={project}
          nodeId={node.id}
          onOpenThread={onOpenThread}
        />
      </div>

      <div className="panel-scroll" role="tabpanel" id="ctx-panel-work" aria-labelledby="ctx-tab-work" hidden={tab !== "work"}>
        <div className="sec">
          <div className="stat-row">
            <span className="stat-big">{project.word_count.toLocaleString(locale)}</span>
            <span className="stat-unit">{t("workspace.charUnit")}</span>
            <span style={{ flex: 1 }} />
            {!isWebnovelProject && <span className="stat-unit">{pct}% / {Math.round(target / 1000)}k</span>}
          </div>
          <div className="progress">
            <div className="progress-track">
              <div className="progress-fill" style={{ width: `${pct}%` }} />
            </div>
          </div>
          {isWebnovelProject && episodeStock && (
            <div className="scene-today">
              {t("workspace.episodeStock", {
                published: episodeStock.published.toLocaleString(locale),
                stock: episodeStock.stock.toLocaleString(locale),
              })}
            </div>
          )}
          {!isWebnovelProject && (
            <ManuscriptPages projectId={project.id} refreshKey={`${statsRefreshKey ?? ""}:${project.word_count}`} />
          )}
        </div>

        {/* 작품 개요 — writer-authored plan/intent. */}
        <ProseField
          key={`overview:${project.id}`}
          title={t("workspace.projectOverview")}
          value={overview}
          placeholder={t("workspace.projectOverviewPlaceholder")}
          onChange={saveOverview}
        />

        {/* 시놉시스 — the writer's own story summary; it also feeds the MCP brief.
            Edited by hand or written by an agent; with AI summaries on, the
            writer's provider can rewrite it from the parts' summaries. */}
        <ProseField
          key={`synopsis:${project.id}`}
          title={t("workspace.synopsis")}
          label={t("workspace.projectSynopsis")}
          value={synopsis}
          placeholder={t("workspace.synopsisPlaceholder")}
          onChange={saveSynopsis}
          actions={
            <>
              {synopsisRewriteOn && (
                <button type="button" data-testid="synopsis-rewrite" onClick={askRewriteSynopsis} disabled={synopsisBusy !== null}>
                  {t("workspace.rewrite")}
                </button>
              )}
              {synopsis.trim() !== "" && (
                <button type="button" onClick={clearSynopsis} disabled={synopsisBusy !== null}>
                  {t("workspace.clear")}
                </button>
              )}
            </>
          }
        >
          {confirmRewrite && (
            <div className="sec-confirm" role="alertdialog" data-testid="synopsis-rewrite-confirm">
              <p className="sd">{t("workspace.rewriteSynopsisConfirm")}</p>
              <button type="button" className="btn ghost sm" onClick={() => setConfirmRewrite(false)}>
                {t("common.cancel")}
              </button>
              <button type="button" className="btn accent sm" data-testid="synopsis-rewrite-go" onClick={() => void rewriteSynopsis()}>
                {t("workspace.rewrite")}
              </button>
            </div>
          )}
          {synopsisError && <p className="char-preset-error" role="alert">{synopsisError}</p>}
        </ProseField>

        {onOpenStyle && <StyleRow projectId={project.id} visible={tab === "work"} onOpen={onOpenStyle} />}
        <ArtStyleSection key={`art:${project.id}`} projectId={project.id} />

        <StatsSection
          project={project}
          refreshKey={statsRefreshKey}
          episodeCharTarget={episodeCharTarget}
        />

        {/* Set once and then left alone, so it stays closed; the heading says
            what the work has. */}
        <details className="sec length-settings" data-testid="length-settings">
          <summary>
            {t("workspace.lengthSettings")}
            <span className="sec-preview">
              {isWebnovelProject
                ? t("workspace.lengthSettingsPreview", {
                    target: `${t("workspace.episodeTarget")} ${episodeCharTarget.toLocaleString(locale)}${language === "en" ? " " : ""}${t("workspace.charUnit")}`,
                    basis: basisLabel,
                  })
                : basisLabel}
            </span>
          </summary>
          {isWebnovelProject && (
            <div className="progress-meta">
              <span className="episode-target-meta">
                <span>{t("workspace.episodeTarget")}</span>
                <InlineEditableText
                  value={String(episodeCharTarget)}
                  ariaLabel={t("workspace.episodeTarget")}
                  className="episode-target-input"
                  onCommit={saveEpisodeTarget}
                />
                <span>{t("workspace.charUnit")}</span>
              </span>
            </div>
          )}
          {isWebnovelProject && (
            <div className="progress-meta episode-bounds-meta" data-testid="episode-bounds">
              <span className="episode-target-meta">
                <span>{t("workspace.episodeMin")}</span>
                <InlineEditableText
                  value={lengthRule.episode_char_min > 0 ? String(lengthRule.episode_char_min) : ""}
                  ariaLabel={t("workspace.episodeMin")}
                  className="episode-target-input"
                  allowEmpty
                  placeholder={t("workspace.episodeBoundNone")}
                  onCommit={(v) => saveEpisodeLength("episode_char_min", v)}
                />
                <span>{t("workspace.charUnit")}</span>
              </span>
              <span className="episode-target-meta">
                <span>{t("workspace.episodeMax")}</span>
                <InlineEditableText
                  value={lengthRule.episode_char_max > 0 ? String(lengthRule.episode_char_max) : ""}
                  ariaLabel={t("workspace.episodeMax")}
                  className="episode-target-input"
                  allowEmpty
                  placeholder={t("workspace.episodeBoundNone")}
                  onCommit={(v) => saveEpisodeLength("episode_char_max", v)}
                />
                <span>{t("workspace.charUnit")}</span>
              </span>
            </div>
          )}
          {isWebnovelProject && lengthRangeError && (
            <p className="char-preset-error" role="alert">{t("workspace.episodeRangeError")}</p>
          )}
          {isWebnovelProject && <EpisodeRuleOffer project={project} onProjectChanged={onProjectChanged} />}
          {isWebnovelProject && <CharCountPresetPicker project={project} onProjectChanged={onProjectChanged} />}
          <label className="char-basis-row">
            <span>{t("workspace.charCountBasis")}</span>
            <select
              value={charCountBasis}
              disabled={basisBusy}
              onChange={(e) => void saveCharCountBasis(e.target.value as CharCountBasis)}
              data-testid="char-count-basis"
            >
              <option value="with_spaces">{t("workspace.charCountWithSpaces")}</option>
              <option value="without_spaces">{t("workspace.charCountWithoutSpaces")}</option>
            </select>
          </label>
          <SubmissionCheck
            project={project}
            refreshKey={statsRefreshKey}
            onProjectChanged={onProjectChanged}
            onOpenScene={onOpenScene}
          />
          <div className="toggles">
            <button type="button" className="toggle-row" onClick={onToggleTypewriter}>
              <span className="lbl">
                <span className="ic"><Book size={15} /></span> {t("workspace.typewriterMode")}
              </span>
              <span className={"switch" + (typewriter ? " on" : "")} />
            </button>
          </div>
        </details>
      </div>
    </aside>
  );
}

export function SaveStatusPill({ status }: { status: SaveStatus }) {
  const { t } = useI18n();
  // Re-render every second when in "saved" state so the relative label updates.
  const [, tick] = useState(0);
  useEffect(() => {
    if (status.kind !== "saved") return;
    const id = window.setInterval(() => tick((n) => n + 1), 1000);
    return () => window.clearInterval(id);
  }, [status]);

  switch (status.kind) {
    case "idle":
      return (
        <span className="save-pill">
          <span className="d" />{t("workspace.saved")}
        </span>
      );
    case "saving":
      return (
        <span className="save-pill saving">
          <span className="d" />{t("common.saving")}
        </span>
      );
    case "saved": {
      const seconds = Math.max(0, Math.floor((Date.now() - status.at) / 1000));
      const label = seconds < 1 ? t("workspace.justSaved") : t("workspace.savedSecondsAgo", { seconds });
      return (
        <span className="save-pill">
          <span className="d" />{label}
        </span>
      );
    }
    case "error":
      return (
        <span className="save-pill saving" title={status.message}>
          <span className="d" />{t("workspace.saveFailed")}
        </span>
      );
  }
}
