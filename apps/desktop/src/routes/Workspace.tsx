import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties, MouseEvent as ReactMouseEvent } from "react";
import { Link, useLocation, useNavigate, useParams } from "react-router-dom";
import { Search, Maximize2, BookOpen, BookOpenText, Bookmark, Pencil, Library, ListTree, Replace, Keyboard, Bot, Cloud, Columns2, Highlighter, StickyNote, Image as ImageIcon } from "lucide-react";
import { organizeEpisode } from "../lib/organizeEpisode";
import { WriterNotes } from "../components/WriterNotes";
import { idleBackup, parkSidePane, revertBlock, type FindImpact, type ImpactTarget } from "../lib/writerTools";
import { folderSyncNow, continuity, agent as agentApi, syncApi, nodes, projects, snapshots, entities as entitiesApi, mentions as mentionsApi, threads as threadsApi, beats as beatsApi, search as searchApi, settings as settingsApi, exportApi, gitSync, stats as statsApi, diagnostics as diagnosticsApi, publishApi, vaultApi, illustrations as illustrationsApi, illustrationRequests as illustrationRequestsApi } from "../lib/rpc";
import { reasonMessage, rpcErrorMessage, saveErrorMessage } from "../lib/rpcMessage";
import { McpToggle } from "../components/McpToggle";
import { sceneEditorExtensions } from "../components/editor/sceneExtensions";
import { NotePopover } from "../components/NotePopover";
import type { NodeRow, Project, Entity, SearchResult, Settings as SettingsRow, SettingsPatch, NodeStatus, PublishWorkStatus, IllustrationMeta, IllustrationsChangedPayload } from "../lib/types";
import { charCountBasisLabelKey, charCountBasisOf } from "../lib/charCount";
import { buildMentionExtension, type MentionPickerState } from "../components/editor/MentionExtension";
import { MentionPicker } from "../components/editor/MentionPicker";
import { EntitySheet } from "../components/EntitySheet";
import { ThreadSheet } from "../components/ThreadSheet";
import { HistoryView } from "../components/HistoryView";
import { ReferenceView } from "../components/ReferenceView";
import { NotesView } from "../components/NotesView";
import { SidePane, type SidePaneView } from "../components/SidePane";
import { readSideShare, saveSideShare } from "../lib/sideShare";
import { ExportDialog, type ExportScope } from "../components/ExportDialog";
import { TiptapEditor, type TiptapHandle, type TiptapSelectionMenuPayload } from "../components/editor/Tiptap";
import type { SelectionActions, SelectionPassage } from "../components/editor/SelectionNoteBar";
import { autoMentionDoc, countAutoMentionCandidates } from "../lib/editor/autoMention";
import { ZenMode } from "../components/ZenMode";
import { ContextPanel, SaveStatusPill, type SaveStatus } from "../components/ContextPanel";
import { ViewPopover } from "../components/ViewPopover";
import { BrandMark } from "../components/BrandMark";
import { isTrial } from "../lib/providers";
import type { ProviderID } from "../lib/types";
import { CanonPanel, type CanonMemory } from "../components/CanonPanel";
import { StylePanel } from "../components/StylePanel";
import { useHeldSlot } from "../hooks/useHeldSlot";
import { ProposalInbox } from "../components/ProposalInbox";
import { ForecastSheet } from "../components/ForecastSheet";
import { ForeshadowMap } from "../components/ForeshadowMap";
import { RelationshipGraph } from "../components/RelationshipGraph";
import { FactBookPanel } from "../components/FactBookPanel";
import { AgentPanel } from "../components/agent/AgentPanel";
import type { Passage } from "../components/agent/AgentPanel";
import { useAgentRunning } from "../hooks/useAgentRunning";
import type { McpChangedPayload } from "../hooks/useMcpChanges";
import { ContextualEditPanel } from "../components/contextual/ContextualEditPanel";
import { OutlinePanel } from "../components/OutlinePanel";
import { InlineEditableText } from "../components/InlineEditableText";
import { CommandPalette, type Command } from "../components/CommandPalette";
import { ShortcutsModal } from "../components/ShortcutsModal";
import { PublishDialog } from "../components/PublishDialog";
import { VaultDialog } from "../components/VaultDialog";
import { rememberSettingsCategory } from "./Settings";
import { IllustrationDialog } from "../components/illustration/IllustrationDialog";
import { IllustrationGallery, type RepresentativeTarget } from "../components/illustration/IllustrationGallery";
import { RepresentativeThumb } from "../components/illustration/RepresentativeThumb";
import { SearchModal } from "../components/SearchModal";
import { OnboardingTour, type OnboardingTourStep } from "../components/onboarding/OnboardingTour";
import {
  CURRENT_ONBOARDING_TOUR_VERSION,
  MANUAL_PHASE_STORAGE_KEY,
  WORKSPACE_PENDING_STORAGE_KEY,
  clearStoredPhase,
  readStoredPhase,
  shouldAutoStartOnboarding,
} from "../components/onboarding/onboardingState";
import { MOBILE_WORKSPACE_QUERY, useSizeClass } from "../hooks/useSizeClass";
import { useMediaQuery } from "../hooks/useMediaQuery";
import { usePaneWidths } from "../hooks/usePaneWidths";
import { PaneResizer } from "../components/PaneResizer";
import { reconcileInspector } from "../hooks/inspector";
import type { InspectorState } from "../hooks/inspector";
import { useKeyedDebouncedCallback } from "../hooks/useDebouncedCallback";
import { useIdleTimer } from "../hooks/useIdleTimer";
import { useAutoOrganize } from "../hooks/useAutoOrganize";
import { useThrottledCallback } from "../hooks/useThrottledCallback";
import { MAX_NOTE_QUOTE, type NoteAt } from "../lib/noteAnchor";
import { dispatchAppEvent, subscribeAppEvent, type LinettaEventMap } from "../lib/appEvents";
import { useToast } from "../components/ToastProvider";
import { displayNodeLabel, localeForLanguage, useI18n } from "../lib/i18n";
import { outlineNumberLabel, outlinePresetById, repairOutlineTree, type OutlinePresetId } from "../lib/outlineRepair";
import { findEpisodeNode } from "../lib/outlineEpisode";
import { planChapterCreation, type CreateNodeStep } from "../lib/outlineCreate";
import { normalizePlatformProfile, transformPlatformText } from "../lib/platformProfiles";
import { onBeforeRestart } from "../lib/beforeRestart";
import { matchedAlias } from "../lib/entityAlias";
import { SceneSaveQueue } from "../lib/sceneSaveQueue";
import { useWorkNotes } from "../hooks/useWorkNotes";
import { useMcpChanges } from "../hooks/useMcpChanges";
import { useEngineEvent } from "../hooks/useEngineEvent";
import type { PassageTarget, ProposalsChangedPayload, VaultWorkState } from "../lib/types";
import { vaultNeedsAttention } from "../lib/vault";
import { WorkSyncBanner } from "../components/WorkSyncBanner";
import { useSyncStatus } from "../hooks/useSyncStatus";
import {
  buildTree,
  countEpisodeStatus,
  findFirstLeaf,
  flatten,
  leafNeighbors,
  sumLeafChars,
  type TreeNode,
} from "../hooks/useFirstLeaf";

const SAVE_DEBOUNCE_MS = 800;
const MOD_KEY = typeof navigator !== "undefined" && /mac|iphone|ipad/i.test(navigator.platform) ? "⌘" : "Ctrl ";
// Longer than the save debounce: a name is only worth counting once the
// writer has stopped mid-sentence, and the scan walks the whole document.
const AUTO_MENTION_SCAN_MS = 1500;
const IDLE_CHECKPOINT_MS = 120_000;
const LAST_OPENED_THROTTLE_MS = 5000;
// Below this a mouse-only window has no room for the manuscript, the side pane
// and a right-hand panel at once. Same width as the side pane rule in App.css.
const THREE_COLUMN_QUERY = "(min-width: 1436px)";
// Whether the details of the open scene stay docked. A window this wide has
// room for them; a narrower one starts with the manuscript alone.
const CONTEXT_OPEN_KEY = "linetta.workspace.contextOpen.v1";
const CONTEXT_FITS_WIDTH = 1280;
function readContextOpen(): boolean {
  try {
    const stored = window.localStorage.getItem(CONTEXT_OPEN_KEY);
    if (stored !== null) return stored === "true";
  } catch {
    // Storage is unavailable: the window's width decides.
  }
  return window.innerWidth >= CONTEXT_FITS_WIDTH;
}
function seedRailCollapsed(): boolean {
  if (typeof window === "undefined" || !window.matchMedia) return false;
  // Collapsed on touch/mobile tiers so the first workspace view is the editor.
  const compactish = window.matchMedia(MOBILE_WORKSPACE_QUERY).matches;
  const ipadTouch = window.matchMedia(
    "(min-width: 701px) and (max-width: 1366px) and (min-height: 600px) and (any-pointer: coarse)",
  ).matches;
  return compactish || ipadTouch;
}



/** What decides which panel the right-hand slot shows. */
interface RightSlot {
  factBookOpen: boolean;
  contextualEditOpen: boolean;
  entitySheetId: string | null;
  threadSheetId: string | null;
  canonOpen: boolean;
  proposalInboxOpen: boolean;
  forecastSheetOpen: boolean;
  agentOpen: boolean;
  stylePanelOpen: boolean;
}

interface LoadState {
  project: Project;
  node: NodeRow;
  initialDoc: object;
  tree: TreeNode[];
}

type DialogState =
  | { kind: "prompt"; title: string; initial: string; resolve: (v: string | null) => void }
  | { kind: "confirm"; title: string; resolve: (v: boolean) => void };

type SelectionMenuState = TiptapSelectionMenuPayload & {
  x: number;
  y: number;
};

function snapshotOutlineTree(tree: TreeNode[]): NodeRow[] {
  return flatten(tree).map(({ children: _children, ...node }) => ({ ...node }));
}

export function Workspace() {
  const { projectId } = useParams();
  const sizeClass = useSizeClass();
  const navigate = useNavigate();
  const location = useLocation();
  const [load, setLoad] = useState<LoadState | null>(null);
  const [error, setError] = useState<string | null>(null);
  const { showToast } = useToast();
  const { language, t } = useI18n();
  const locale = localeForLanguage(language);
  const [charCount, setCharCount] = useState(0);
  const [todayChars, setTodayChars] = useState<number | null>(null);
  const [typewriter, setTypewriter] = useState(false);
  const [focus, setFocus] = useState(false);
  // Reading mode: the open scene cannot be typed in. Kept across scenes, and
  // always off when a work is opened.
  const [reading, setReading] = useState(false);
  const [railCollapsed, setRailCollapsed] = useState(() => seedRailCollapsed());
  // Docked beside the manuscript the panel is remembered; as a sheet over it,
  // on touch and narrow windows, it is only ever opened by hand.
  const panelsFloat = useMediaQuery(MOBILE_WORKSPACE_QUERY) || sizeClass !== "desktop";
  const [contextDocked, setContextDocked] = useState(readContextOpen);
  const [contextSheet, setContextSheet] = useState(false);
  const contextOpen = panelsFloat ? contextSheet : contextDocked;
  const [saveStatus, setSaveStatus] = useState<SaveStatus>({ kind: "idle" });
  // Whether the buffer holds edits the engine has not seen. An external
  // agent must never replace those, so this gates the MCP scene refresh.
  const [editorDirty, setEditorDirty] = useState(false);
  const saveCompletedAt = saveStatus.kind === "saved" ? saveStatus.at : null;
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  // The read-only pane beside the manuscript: another scene, or what changed
  // in this one since a version.
  const [sidePane, setSidePane] = useState<SidePaneView | null>(null);
  const [referenceNodeId, setReferenceNodeId] = useState<string | null>(null);
  const [historyRequest, setHistoryRequest] = useState<{ nodeId: string; snapshotId: string; nonce: number } | null>(null);
  // Bumped when this screen leaves a version behind, so the list keeps up.
  const [versionsKept, setVersionsKept] = useState(0);
  const [sideShare, setSideShare] = useState(readSideShare);
  const changeSideShare = useCallback((share: number) => {
    setSideShare(share);
    saveSideShare(share);
  }, []);
  const [zenOpen, setZenOpen] = useState(false);
  const zenOpenRef = useRef(false);
  useEffect(() => {
    zenOpenRef.current = zenOpen;
  }, [zenOpen]);
  const [dialog, setDialog] = useState<DialogState | null>(null);
  const [mentionState, setMentionState] = useState<MentionPickerState | null>(null);
  const [entitySheetId, setEntitySheetId] = useState<string | null>(null);
  const [threadSheetId, setThreadSheetId] = useState<string | null>(null);
  const [factBookOpen, setFactBookOpen] = useState(false);
  const [contextualEditOpen, setContextualEditOpen] = useState(false);
  const [canonOpen, setCanonOpen] = useState(false);
  // Where the writer was in Story World, across the sheets that take its slot.
  const canonMemory = useRef<CanonMemory | null>(null);
  // The work's style, on a screen of its own over the work tab.
  const [stylePanelOpen, setStylePanelOpen] = useState(false);
  // Bumped by openContinuityForScene (ContextPanel's open-observations
  // badge) so CanonPanel/ContinuitySection pull the continuity section
  // open and scope it to the current scene instead of landing collapsed
  // and scoped to the whole work. Reset to null by every other toggle
  // below, the same way factBookHighlightId already is, so a later plain
  // open of Story World does not replay a stale request.
  const [continuityFocusRequest, setContinuityFocusRequest] = useState<number | null>(null);
  const [agentOpen, setAgentOpen] = useState(() => Boolean((location.state as { fillStoryWorldPrompt?: string } | null)?.fillStoryWorldPrompt));
  // The Library import dialog's "시작" button lands here with the
  // extraction prompt already typed into the agent panel's composer — the
  // writer still presses send (story-assist 3.D.3). Read once, lazily, so
  // navigating away and the state clearing afterward does not lose it.
  const [agentInitialDraft] = useState(() => (location.state as { fillStoryWorldPrompt?: string } | null)?.fillStoryWorldPrompt ?? "");
  const wide = useMediaQuery(THREE_COLUMN_QUERY) && sizeClass === "desktop";
  const paneWidths = usePaneWidths(
    (factBookOpen || contextualEditOpen || canonOpen || agentOpen || stylePanelOpen) ? "wide" : "context",
    railCollapsed,
    sidePane !== null && wide,
  );
  const [proposalInboxOpen, setProposalInboxOpen] = useState(false);
  // "Where the story could go" (story-assist Phase 4).
  const [forecastSheetOpen, setForecastSheetOpen] = useState(false);
  // The foreshadowing map (#386 A): a wide overlay, not an inspector panel,
  // since an episode axis needs the width the panel slot does not have.
  const [foreshadowOpen, setForeshadowOpen] = useState(false);
  // The relationship graph (#386 B2), the same kind of wide overlay.
  const [relationshipGraphOpen, setRelationshipGraphOpen] = useState(false);
  // The export dialog (#383), opened from the command palette.
  const [exportOpen, setExportOpen] = useState(false);
  // Fills the agent panel's composer from outside it — the forecast
  // sheet's [개요 반영 제안 요청] button. The nonce is the dependency
  // AgentPanel's own effect keys off, so the identical sentence sent twice
  // still lands the second time.
  const [agentDraftRequest, setAgentDraftRequest] = useState<{ text: string; nonce: number } | null>(null);
  const requestAgentDraft = useCallback((text: string) => {
    setAgentDraftRequest((prev) => ({ text, nonce: (prev?.nonce ?? 0) + 1 }));
    setForecastSheetOpen(false);
    setAgentOpen(true);
  }, []);
  // AgentPanel unmounts on close, so it cannot remember which nonce it
  // already applied. Without clearing this, reopening the panel later reruns
  // the same external-draft effect on mount and overwrites whatever the
  // writer had typed (or a fresh initialDraft) with the stale request.
  const clearAgentDraftRequest = useCallback(() => setAgentDraftRequest(null), []);
  // Bumped when an external agent changes the work, so the story world list
  // reflects the three characters it just said it created (#28). Also
  // bumped on proposals-changed (story-assist Phase 3): accepting a
  // proposal changes entities/facts/threads/beats the same way, and no
  // dedicated per-kind event exists to tell this panel to refetch.
  const [canonRefreshKey, setCanonRefreshKey] = useState(0);
  const prevInspectorRef = useRef<InspectorState>({
    factBook: false,
    contextual: false,
    canon: false,
    agent: false,
    proposalInbox: false,
    forecast: false,
  });
  useEffect(() => {
    const next: InspectorState = {
      factBook: factBookOpen,
      contextual: contextualEditOpen,
      canon: canonOpen,
      agent: agentOpen,
      proposalInbox: proposalInboxOpen,
      forecast: forecastSheetOpen,
    };
    const corrected = reconcileInspector(prevInspectorRef.current, next, sizeClass);
    if (corrected.factBook !== next.factBook) setFactBookOpen(corrected.factBook);
    if (corrected.contextual !== next.contextual) setContextualEditOpen(corrected.contextual);
    if (corrected.canon !== next.canon) setCanonOpen(corrected.canon);
    if (corrected.agent !== next.agent) setAgentOpen(corrected.agent);
    if (corrected.proposalInbox !== next.proposalInbox) setProposalInboxOpen(corrected.proposalInbox);
    if (corrected.forecast !== next.forecast) setForecastSheetOpen(corrected.forecast);
    prevInspectorRef.current = corrected;
  }, [sizeClass, factBookOpen, contextualEditOpen, canonOpen, agentOpen, proposalInboxOpen, forecastSheetOpen]);
  const [contextualSeed, setContextualSeed] = useState<{ entityId?: string; text?: string; autoCheck?: boolean } | null>(null);
  const [outlineUndoSnapshot, setOutlineUndoSnapshot] = useState<NodeRow[] | null>(null);
  const [outlineRenameRequest, setOutlineRenameRequest] = useState<{ id: string; nonce: number } | null>(null);
  const outlinePreset = useMemo(() => outlinePresetById(load?.project.outline_preset), [load?.project.outline_preset]);
  const outlinePresetId = outlinePreset.id;
  const [factBookSelectedClaimRequest, setFactBookSelectedClaimRequest] = useState<{ id: string; claim: string } | null>(null);
  // A continuity observation's fact ref (story-assist Phase 2): which
  // existing card to scroll to and highlight — distinct from
  // factBookSelectedClaimRequest above, which fills the new-card form for a
  // claim that has no card yet.
  const [factBookHighlightId, setFactBookHighlightId] = useState<string | null>(null);
  const [selectionMenu, setSelectionMenu] = useState<SelectionMenuState | null>(null);
  const [settingsRow, setSettingsRow] = useState<SettingsRow | null>(null);
  const [gitSyncAvailable, setGitSyncAvailable] = useState(true);
  // agent_available gates the panel, the slot, Cmd+J and the ShortcutsModal
  // entry: a mobile/iPad build can ship with no provider plumbed in at all,
  // and Settings.tsx hides the Providers screen on the same flag, so a
  // writer must never be told to go configure something Settings won't show
  // them (#95).
  const [agentAvailable, setAgentAvailable] = useState(false);
  // The agent door on the top bar. A mobile engine still answers mcp.status
  // (always off), so the toggle alone cannot tell it has no door to open.
  const [mcpAvailable, setMcpAvailable] = useState(false);
  // Illustrations: the drawing dialog (with what it was opened from) and the
  // work's gallery. Both are modals over the editor rather than right-hand
  // panels, so they never compete with the four panels for that slot.
  const [illustrationDialog, setIllustrationDialog] = useState<{ scene?: string; sourceNodeId?: string } | null>(null);
  const [galleryOpen, setGalleryOpen] = useState(false);
  const [galleryRefresh, setGalleryRefresh] = useState(0);
  // Illustration Phase 4: which picture stands for which node (outline and
  // scene header), and how many agent requests wait for the writer (the
  // gallery button's badge).
  const [representatives, setRepresentatives] = useState<ReadonlyMap<string, string>>(new Map());
  const [openIllustrationRequests, setOpenIllustrationRequests] = useState(0);
  // Linetta Works publishing (Phase 3). Off on builds that cannot publish.
  // The work's status is fetched when the work opens and after a publish
  // (the writer's or an agent's) —
  // never on a timer — and only that, so a writer who is not connected
  // costs the site nothing (the engine answers locally until they connect).
  const [publishAvailable, setPublishAvailable] = useState(false);
  const [publishStatus, setPublishStatus] = useState<PublishWorkStatus | null>(null);
  const [publishTarget, setPublishTarget] = useState<string | null>(null);
  const [vaultAvailable, setVaultAvailable] = useState(false);
  const [vaultState, setVaultState] = useState<VaultWorkState | null>(null);
  const [vaultOpen, setVaultOpen] = useState(false);
  const [syncStatus] = useSyncStatus(vaultAvailable);
  // A turn outlives the panel, so the toolbar says when one is running.
  const agentRunning = useAgentRunning(load?.project.id, agentAvailable);
  // Story World's AI button: gone without an agent, and where it cannot run
  // it stays to say why.
  const worldAi = agentAvailable && settingsRow ? {
    blocked: isTrial(settingsRow.provider as ProviderID) ? "trial" as const
      : settingsRow.review_tools_enabled === false ? "off" as const : null,
  } : undefined;
  const [tourOpen, setTourOpen] = useState(false);
  const [mentioned, setMentioned] = useState<Entity[]>([]);
  const [autoMentionBusy, setAutoMentionBusy] = useState(false);
  // Registered names sitting in the prose without a mention link. Counted, not
  // applied: linking rewrites the manuscript and can pick the wrong record for
  // a homonym, so the writer decides (#32).
  const [autoMentionFound, setAutoMentionFound] = useState(0);
  const [autoMentionScanKey, setAutoMentionScanKey] = useState(0);
  const factBookSelectionSeqRef = useRef(0);
  // A passage the selection menu sent to the agent panel. The id makes a
  // second send of the same text still a new request; the node id ties the
  // passage to the scene it was cut from (see AgentPanel's selectionRequest).
  const [agentSelection, setAgentSelection] = useState<{ id: number; text: string; nodeId: string } | null>(null);
  const agentSelectionSeqRef = useRef(0);
  const agentPassagesRef = useRef<Passage[]>([]);
  // Spent once the panel closes: reopening it later must not attach a
  // passage the writer already dealt with (or dismissed) again. The ones still
  // unsent wait in agentPassagesRef.
  useEffect(() => {
    if (!agentOpen) setAgentSelection(null);
  }, [agentOpen]);
  const loadRef = useRef<LoadState | null>(null);
  const editorScrollRef = useRef<HTMLElement>(null);
  // The keydown effect below registers once with an intentionally empty dep
  // array (toggleAgent is a stable useCallback), so it cannot see later
  // updates to `agentAvailable` through its own closure. Mirror it into a
  // ref, same pattern as loadRef just above, so the handler always reads the
  // current value instead of whatever agent_available was at mount.
  const agentAvailableRef = useRef(false);
  const sceneSaveQueueRef = useRef<SceneSaveQueue<NodeRow> | null>(null);
  if (!sceneSaveQueueRef.current) {
    sceneSaveQueueRef.current = new SceneSaveQueue((nodeId, doc, expectedVersion) =>
      nodes.updateContent(nodeId, doc, expectedVersion));
  }
  const sceneSaveQueue = sceneSaveQueueRef.current;
  useEffect(() => {
    loadRef.current = load;
  }, [load]);
  useEffect(() => {
    agentAvailableRef.current = agentAvailable;
  }, [agentAvailable]);
  useEffect(() => {
    if (load) sceneSaveQueue.seed(load.node.id, load.node.content_version ?? 0);
  }, [load, sceneSaveQueue]);
  useEffect(() => {
    if (typeof window === "undefined" || !window.matchMedia) return;
    const compact = window.matchMedia(MOBILE_WORKSPACE_QUERY);
    const ipadTouch = window.matchMedia(
      "(min-width: 701px) and (max-width: 1366px) and (min-height: 600px) and (any-pointer: coarse)",
    );
    const onChange = () => {
      if (compact.matches || ipadTouch.matches) setRailCollapsed(true);
    };
    compact.addEventListener("change", onChange);
    ipadTouch.addEventListener("change", onChange);
    onChange();
    return () => {
      compact.removeEventListener("change", onChange);
      ipadTouch.removeEventListener("change", onChange);
    };
  }, []);
  useEffect(() => {
    const vv = typeof window !== "undefined" ? window.visualViewport : null;
    if (!vv) return;
    const root = document.documentElement;
    const update = () => {
      // How much of the layout viewport the soft keyboard covers at the bottom.
      const inset = Math.max(0, window.innerHeight - vv.height - vv.offsetTop);
      root.style.setProperty("--kbd-inset", `${Math.round(inset)}px`);
    };
    vv.addEventListener("resize", update);
    vv.addEventListener("scroll", update);
    update();
    return () => {
      vv.removeEventListener("resize", update);
      vv.removeEventListener("scroll", update);
      root.style.removeProperty("--kbd-inset");
    };
  }, []);
  const refreshTodayChars = useCallback(async (targetProjectId?: string) => {
    const id = targetProjectId ?? loadRef.current?.project.id;
    if (!id) return;
    try {
      const today = await statsApi.today(id);
      setTodayChars(today.chars_added);
    } catch {
      /* benign; the sidebar can omit today's number */
    }
  }, []);
  useEffect(() => {
    if (!load?.project.id) {
      setTodayChars(null);
      return;
    }
    setTodayChars(null);
    void refreshTodayChars(load.project.id);
  }, [load?.project.id, refreshTodayChars]);
  // A scene save moves the work's total too. Only word_count is taken from
  // the engine, so a title or rule the writer is changing is not overwritten.
  const refreshWorkTotal = useCallback(async (targetProjectId: string) => {
    try {
      const fresh = await projects.get(targetProjectId);
      setLoad((prev) =>
        prev && prev.project.id === fresh.id && prev.project.word_count !== fresh.word_count
          ? { ...prev, project: { ...prev.project, word_count: fresh.word_count } }
          : prev,
      );
    } catch {
      /* benign; the total catches up when the work is opened again */
    }
  }, []);
  useEffect(() => {
    if (saveCompletedAt === null || !load?.project.id) return;
    void refreshTodayChars(load.project.id);
    void refreshWorkTotal(load.project.id);
  }, [saveCompletedAt, load?.project.id, refreshTodayChars, refreshWorkTotal]);
  useEffect(() => { setOutlineUndoSnapshot(null); }, [projectId]);
  // ForecastSheet's own projectId prop is load.project.id, which still
  // names the OLD project until the "Initial load" effect's async fetch
  // for the new one resolves (load is never reset to null in between) —
  // unlike this effect, which fires the instant the URL param changes.
  // Without this, a jump to another project (global search, LibraryAll.tsx)
  // while the sheet is open leaves it showing the old project's forecast
  // cards, each wired to the old project's forecast_id, for as long as that
  // fetch takes — long enough for a click on [이 갈래 고르기]/[삭제] to land
  // forecast.select/forecast.delete against a project the writer no longer
  // believes they are looking at (review finding f2, 2026-10-25).
  useEffect(() => { setForecastSheetOpen(false); }, [projectId]);
  useEffect(() => { setForeshadowOpen(false); }, [projectId]);
  const editorRef = useRef<TiptapHandle>(null);
  const savedSelectionRef = useRef<{ from: number; to: number } | null>(null);
  const zenEditorRef = useRef<TiptapHandle | null>(null);
  // Bumped on every onChange (normal and ZEN). A save captures the revision
  // it is saving before awaiting the RPC; if a newer edit landed while that
  // save was in flight, the revision no longer matches when it resolves, so
  // the buffer stays dirty instead of being marked clean under it (#106).
  const editRevisionRef = useRef(0);
  const {
    notes: workNotes, sceneNotes, create: createNote, update: updateNote,
    setResolved: setNoteResolved, remove: removeNote, move: moveNotes,
  } = useWorkNotes(load?.project.id, load?.node.id);
  /** The editor the writer is looking at. */
  const liveEditor = useCallback(() => (zenOpenRef.current ? zenEditorRef.current : editorRef.current), []);
  // A saved note by its id, or the passage a new one is being written for.
  const [notePopover, setNotePopover] = useState<
    | { noteId: string; rect: DOMRect; mode: "read" | "edit" }
    | { nodeId: string; at: NoteAt; mode: "edit" }
    | null
  >(null);
  const closeNotePopover = useCallback(() => setNotePopover(null), []);

  /** Says why a note was not saved, then lets the caller know it was not. */
  const noteFailed = useCallback((e: unknown): never => {
    showToast(t("notes.saveFailed", { error: rpcErrorMessage(e, t) }));
    throw e;
  }, [showToast, t]);
  const passageFits = useCallback((at: NoteAt) => {
    if (at.position.quote.length <= MAX_NOTE_QUOTE) return true;
    showToast(t("notes.tooLong", { max: String(MAX_NOTE_QUOTE) }));
    return false;
  }, [showToast, t]);
  const startNote = useCallback((at: NoteAt | null) => {
    const nodeId = loadRef.current?.node.id;
    if (!at) showToast(t("notes.noText"));
    else if (nodeId && passageFits(at)) setNotePopover({ nodeId, at, mode: "edit" });
  }, [passageFits, showToast, t]);
  const highlightPassage = useCallback((at: NoteAt | null) => {
    const nodeId = loadRef.current?.node.id;
    if (!at || !nodeId || !passageFits(at)) return;
    createNote({ node_id: nodeId, body: "", ...at.position }).catch(noteFailed).catch(() => {});
  }, [createNote, noteFailed, passageFits]);
  const deleteNote = useCallback(async (id: string) => {
    await removeNote(id);
    // One from before notes left the document has a marker there still.
    liveEditor()?.removeNoteMarker(id);
  }, [liveEditor, removeNote]);

  useEffect(() => {
    const onHover = (detail: LinettaEventMap["linetta:note-hover"]) => {
      setNotePopover((cur) => {
        if (cur?.mode === "edit") return cur;
        return { noteId: detail.noteId, rect: detail.target.getBoundingClientRect(), mode: "read" };
      });
    };
    const onHoverEnd = (detail: LinettaEventMap["linetta:note-hover-end"]) => {
      setNotePopover((cur) => {
        if (!cur) return null;
        if (cur.mode === "edit") return cur;
        if (cur.noteId !== detail.noteId) return cur;
        return null;
      });
    };
    const onClick = (detail: LinettaEventMap["linetta:note-click"]) => {
      setNotePopover({ noteId: detail.noteId, rect: detail.target.getBoundingClientRect(), mode: "edit" });
    };
    const unsubscribeHover = subscribeAppEvent("linetta:note-hover", onHover);
    const unsubscribeHoverEnd = subscribeAppEvent("linetta:note-hover-end", onHoverEnd);
    const unsubscribeClick = subscribeAppEvent("linetta:note-click", onClick);
    const unsubscribeNew = subscribeAppEvent("linetta:note-new", startNote);
    const unsubscribeHighlight = subscribeAppEvent("linetta:note-highlight", highlightPassage);
    return () => {
      unsubscribeHover();
      unsubscribeHoverEnd();
      unsubscribeClick();
      unsubscribeNew();
      unsubscribeHighlight();
    };
  }, [startNote, highlightPassage]);

  // For the keydown handler, which is bound once.
  const startNoteRef = useRef(() => {});
  startNoteRef.current = () => startNote(liveEditor()?.pickNotePassage() ?? null);

  const toggleReading = useCallback(() => setReading((v) => !v), []);
  // Hand the keyboard over once the editor has changed mode: to the text when
  // editing, to the page when reading, so Space and the arrows scroll it.
  const readingRef = useRef(reading);
  useEffect(() => {
    if (readingRef.current === reading) return;
    readingRef.current = reading;
    if (!reading) (zenOpenRef.current ? zenEditorRef : editorRef).current?.focusInView();
    else if (!zenOpenRef.current) editorScrollRef.current?.focus({ preventScroll: true });
  }, [reading]);

  const enterZen = useCallback(() => {
    savedSelectionRef.current = editorRef.current?.getSelection() ?? null;
    // Mirror exitZen: ZEN mounts its own Tiptap instance from
    // `load.initialDoc`, so if that still holds what the scene looked like
    // on load, entering ZEN after editing would hand the ZEN editor a stale
    // document (#103).
    const liveDoc = editorRef.current?.getDoc();
    // The other editor finds the notes by their words, which may have changed
    // since the last save.
    moveNotes(editorRef.current?.notePositions() ?? []);
    if (liveDoc) {
      setLoad((prev) => (prev ? { ...prev, initialDoc: liveDoc } : prev));
    }
    setZenOpen(true);
  }, [moveNotes]);

  const exitZen = useCallback(() => {
    savedSelectionRef.current =
      zenEditorRef.current?.getSelection() ?? savedSelectionRef.current;
    // ZEN의 Tiptap은 Edit의 Tiptap과 별도 인스턴스라 ZEN에서 친 글자는
    // Edit editor의 메모리에 반영되지 않는다. ZEN의 최신 doc을 가져와
    // load.initialDoc을 갱신하면 Edit editor가 새 길이로 remount되어 보존된다.
    const zenDoc = zenEditorRef.current?.getDoc();
    moveNotes(zenEditorRef.current?.notePositions() ?? []);
    if (zenDoc) {
      setLoad((prev) => (prev ? { ...prev, initialDoc: zenDoc } : prev));
    }
    setZenOpen(false);
  }, [moveNotes]);

  const handleOutlinePresetChange = useCallback(
    async (nextPresetId: OutlinePresetId) => {
      const current = loadRef.current;
      if (!current) return;
      try {
        const updated = await projects.update({ id: current.project.id, outline_preset: nextPresetId });
        setLoad((prev) => (prev && prev.project.id === updated.id ? { ...prev, project: updated } : prev));
        setOutlineUndoSnapshot(null);
      } catch (e) {
        showToast(t("workspace.toast.outlinePresetSaveFailed", { error: String(e) }));
      }
    },
    [showToast, t],
  );

  // Restore the saved selection in the Edit-mode editor once ZEN closes.
  useEffect(() => {
    if (!zenOpen && savedSelectionRef.current) {
      const id = window.requestAnimationFrame(() => {
        const sel = savedSelectionRef.current;
        if (sel) editorRef.current?.setSelection(sel);
      });
      return () => window.cancelAnimationFrame(id);
    }
    return undefined;
  }, [zenOpen]);

  const focusEditor = useCallback(() => {
    window.setTimeout(() => editorRef.current?.focus(), 0);
  }, []);

  useEffect(() => {
    if (!selectionMenu) return undefined;
    const close = () => setSelectionMenu(null);
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") close();
    };
    window.addEventListener("click", close);
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("click", close);
      window.removeEventListener("keydown", onKey);
    };
  }, [selectionMenu]);

  const openEditorSelectionMenu = useCallback((event: ReactMouseEvent, payload: TiptapSelectionMenuPayload) => {
    // A bare cursor had only one action, "continue writing here", and that was
    // the companion. Without it there is nothing to offer, so the menu now
    // opens on a selection only.
    if (payload.kind !== "selection") return;
    setSelectionMenu({
      ...payload,
      x: event.clientX,
      y: event.clientY,
    });
  }, []);

  // Apply typewriter + focus defaults from settings exactly once on mount.
  useEffect(() => {
    let cancelled = false;
    settingsApi.get()
      .then((s) => {
        if (cancelled) return;
        setSettingsRow(s);
        setTypewriter(s.typewriter_default);
        setFocus(s.focus_default);
      })
      .catch(() => { /* benign */ });
    diagnosticsApi.get()
      .then((d) => {
        if (cancelled) return;
        setGitSyncAvailable(d.git_sync_available ?? true);
        setAgentAvailable(d.agent_available ?? false);
        setMcpAvailable(d.mcp_available ?? false);
        setPublishAvailable(d.publish_available ?? false);
        setVaultAvailable(d.vault_available ?? false);
      })
      .catch(() => {});
    return () => { cancelled = true; };
  }, []);

  const publishProjectId = load?.project.id;
  useEffect(() => {
    setPublishStatus(null);
    if (!publishAvailable || !publishProjectId) return undefined;
    let cancelled = false;
    publishApi
      .workStatus(publishProjectId)
      .then((st) => { if (!cancelled) setPublishStatus(st); })
      // Offline is answered from the saved copy, not as an error; what does
      // reject (a revoked token, say) is the dialog's to explain.
      .catch(() => {});
    return () => { cancelled = true; };
  }, [publishAvailable, publishProjectId]);

  // Shows that a newer version waits on the server, and never takes it. A device
  // with no vault set up rejects before anything reaches the site, and the
  // button simply stays away.
  useEffect(() => {
    setVaultState(null);
    if (!vaultAvailable || !publishProjectId) return undefined;
    let cancelled = false;
    vaultApi
      .workStatus(publishProjectId)
      .then((st) => { if (!cancelled) setVaultState(st.state); })
      .catch(() => {});
    return () => { cancelled = true; };
  }, [vaultAvailable, publishProjectId]);

  // An agent registering the work, publishing an episode or switching one
  // private changes what the badges should say, so those tools refetch the
  // status the same way.
  useEngineEvent<McpChangedPayload>("mcp-changed", (payload) => {
    if (!publishAvailable || !publishProjectId || payload.project_id !== publishProjectId) return;
    if (
      payload.tool !== "linetta_register_work" &&
      payload.tool !== "linetta_publish_episode" &&
      payload.tool !== "linetta_set_episode_visibility" &&
      payload.tool !== "linetta_set_work_visibility"
    )
      return;
    publishApi
      .workStatus(publishProjectId)
      .then((st) => { if (loadRef.current?.project.id === st.project_id) setPublishStatus(st); })
      .catch(() => {});
  });

  // Badges only for a connected work the site knows; otherwise none at all.
  const publishStates = useMemo(() => {
    if (!publishStatus?.connected || !publishStatus.registered) return undefined;
    return new Map(publishStatus.episodes.map((ep) => [ep.node_id, ep.state] as const));
  }, [publishStatus]);

  // One list for the workspace editor and Zen: both must read every node a
  // scene can hold, or the one missing a node opens the scene empty.
  const sceneExtensions = useMemo(() => sceneEditorExtensions(buildMentionExtension({
    search: async (query) => {
      if (!projectId) return [];
      const results = await entitiesApi.search(projectId, query);
      return results.map((e) => ({ id: e.id, name: e.name, role: e.role, alias: matchedAlias(e, query) }));
    },
    onStateChange: setMentionState,
  })), [projectId]);

  const refreshMentioned = useCallback(async (nodeId: string) => {
    try { setMentioned(await mentionsApi.listForNode(nodeId)); }
    catch { /* benign */ }
  }, []);

  // --- Dialog helpers (replace window.prompt / window.confirm, which Tauri 2 blocks). ---
  const promptDialog = useCallback(
    (title: string, initial = ""): Promise<string | null> =>
      new Promise((resolve) => setDialog({ kind: "prompt", title, initial, resolve })),
    [],
  );
  const confirmDialog = useCallback(
    (title: string): Promise<boolean> =>
      new Promise((resolve) => setDialog({ kind: "confirm", title, resolve })),
    [],
  );

  const fetchTree = useCallback(
    async (pId: string, nId: string): Promise<LoadState> => {
      const p = await projects.get(pId);
      const flat = await nodes.listTree(pId);
      const tree = buildTree(flat);
      const node = flat.find((x) => x.id === nId);
      if (!node) {
        const firstLeaf = tree.length > 0 ? findFirstLeaf(tree[0]) : null;
        if (!firstLeaf) throw new Error("project has no leaf");
        const n = await nodes.get(firstLeaf.id);
        const initialDoc = JSON.parse(n.content_doc ?? `{"type":"doc","content":[{"type":"paragraph"}]}`);
        return { project: p, node: n, initialDoc, tree };
      }
      const initialDoc = JSON.parse(node.content_doc ?? `{"type":"doc","content":[{"type":"paragraph"}]}`);
      return { project: p, node, initialDoc, tree };
    },
    [],
  );

  // Refresh the entire tree AND jump to the given node id, all in one setLoad —
  // avoids the stale-closure race where a subsequent navigateToNode overwrites
  // the freshly fetched tree.
  const refreshTreeAndNavigateTo = useCallback(
    async (targetNodeId: string) => {
      if (!projectId) return;
      const fresh = await fetchTree(projectId, targetNodeId);
      setLoad(fresh);
      setCharCount(fresh.node.word_count);
      nodes.setLastOpened(projectId, targetNodeId).catch(() => { /* benign */ });
    },
    [projectId, fetchTree],
  );

  // Refresh the tree only (keep the active node where it is). Used by Move/Rename.
  // An agent's change to structure. The open scene's buffer is deliberately
  // left alone here — replacing it is onSceneChanged's job, and only when the
  // writer has nothing unsaved.
  const refreshOutlineFromEngine = useCallback(async () => {
    if (!projectId || !loadRef.current) return;
    const [p, flat] = await Promise.all([projects.get(projectId), nodes.listTree(projectId)]);
    setLoad((prev) => (prev ? { ...prev, project: p, tree: buildTree(flat) } : prev));
  }, [projectId]);

  // Pull an agent's prose into the editor. The Tiptap key includes
  // content_version, so a new version remounts the editor on the new doc, and
  // the save-queue seed effect re-seeds against it.
  const reloadSceneFromEngine = useCallback(async (nodeId: string) => {
    const n = await nodes.get(nodeId);
    const initialDoc = JSON.parse(n.content_doc ?? `{"type":"doc","content":[{"type":"paragraph"}]}`);
    setLoad((prev) => (prev && prev.node.id === n.id ? { ...prev, node: n, initialDoc } : prev));
    setCharCount(n.word_count);
  }, []);

  const { conflictNodeId, conflictSource, dismissConflict } = useMcpChanges({
    projectId: projectId ?? null,
    openNodeId: load?.node.id ?? null,
    editorDirty,
    onOutlineChanged: () => {
      void refreshOutlineFromEngine();
      // linetta_apply_story_ops carries create_entity and create_relationship,
      // so the same signal that refreshes the outline refreshes the cast.
      setCanonRefreshKey((k) => k + 1);
    },
    onSceneChanged: (nodeId) => { void reloadSceneFromEngine(nodeId); },
  });

  // story-assist Phase 3: accepting a proposal changes entities/facts/
  // threads/beats the same way linetta_apply_story_ops does, but through
  // the writer's own click rather than an MCP client — proposals.changed,
  // not mcp.changed. CanonPanel's "제안함 N" badge and entity list both
  // read off this same bump.
  useEngineEvent<ProposalsChangedPayload>("proposals-changed", (event) => {
    if (event.project_id && projectId && event.project_id !== projectId) return;
    setCanonRefreshKey((k) => k + 1);
    // story-assist Phase 4 (4.A.5): accepting a purpose=forecast batch can
    // create outline structure (create_outline_node/create_scene) — the
    // one way proposals.accept ever changes the tree itself, not just
    // Story World. Nothing else refetches it, so this panel would
    // otherwise keep showing the outline from before the writer's own
    // accept click.
    if (event.kinds?.includes("outline") && loadRef.current) {
      void refreshTreeKeepNode(loadRef.current.node.id);
    }
  });

  // A new basis counts every scene again, so the outline's counts are reread;
  // the open scene's count comes from the editor, which may be ahead of the save.
  const handleProjectChanged = useCallback(
    (p: Project) => {
      const basisChanged = loadRef.current !== null && charCountBasisOf(loadRef.current.project) !== charCountBasisOf(p);
      setLoad((prev) => (prev ? { ...prev, project: p } : prev));
      if (!basisChanged) return;
      void nodes
        .listTree(p.id)
        .then((flat) => setLoad((prev) => (prev && prev.project.id === p.id ? { ...prev, tree: buildTree(flat) } : prev)))
        .catch(() => {
          /* The outline keeps its old counts until the next refresh. */
        });
    },
    [],
  );

  const refreshTreeKeepNode = useCallback(
    async (currentNodeId: string) => {
      if (!projectId) return;
      const fresh = await fetchTree(projectId, currentNodeId);
      setLoad(fresh);
      setCharCount(fresh.node.word_count);
    },
    [projectId, fetchTree],
  );

  const handleRenameNode = useCallback(
    async (target: TreeNode, title: string) => {
      try {
        await nodes.rename(target.id, target.label, title.trim());
        await refreshTreeKeepNode(loadRef.current?.node.id ?? target.id);
        showToast(t("workspace.toast.renameSuccess"));
      } catch (e) {
        showToast(t("workspace.toast.renameFailed", { error: String(e) }));
      }
    },
    [refreshTreeKeepNode, showToast, t],
  );

  const requestInlineRenameNode = useCallback((target: TreeNode) => {
    setOutlineRenameRequest({ id: target.id, nonce: Date.now() });
  }, []);

  const handleCreateSceneFromOutline = useCallback(
    async (anchor: TreeNode) => {
      const current = loadRef.current;
      if (!current) return;
      try {
        const allNodes = flatten(current.tree);
        let created: NodeRow;
        if (anchor.kind === "container") {
          const childLeaves = anchor.children.filter((n) => n.kind === "leaf");
          created = await nodes.createChild(anchor.id, "leaf", outlineNumberLabel(outlinePreset, "scene", childLeaves.length + 1, t), "");
        } else {
          const siblings = allNodes.filter((n) => (n.parent_id ?? null) === (anchor.parent_id ?? null));
          const leafCount = siblings.filter((n) => n.kind === "leaf").length;
          created = await nodes.createSibling(anchor.id, "leaf", outlineNumberLabel(outlinePreset, "scene", leafCount + 1, t), "");
        }
        await refreshTreeAndNavigateTo(created.id);
      } catch (e) {
        showToast(t("workspace.toast.createSceneFailed", { error: String(e) }));
      }
    },
    [outlinePreset, refreshTreeAndNavigateTo, showToast, t],
  );

  const handleCreatePartFromOutline = useCallback(
    async (anchor: TreeNode) => {
      const current = loadRef.current;
      if (!current) return;
      try {
        const allNodes = flatten(current.tree);
        let reference = anchor;
        while (reference.parent_id) {
          const parent = allNodes.find((n) => n.id === reference.parent_id);
          if (!parent) break;
          reference = parent;
        }
        const partCount = current.tree.filter((n) => n.kind === "container").length;
        const part = await nodes.createSibling(reference.id, "container", outlineNumberLabel(outlinePreset, "part", partCount + 1, t), "");
        const chapter = await nodes.createChild(part.id, "container", outlineNumberLabel(outlinePreset, "chapter", 1, t), "");
        const scene = await nodes.createChild(chapter.id, "leaf", outlineNumberLabel(outlinePreset, "scene", 1, t), "");
        await refreshTreeAndNavigateTo(scene.id);
      } catch (e) {
        showToast(t("workspace.toast.createPartFailed", { error: String(e) }));
      }
    },
    [outlinePreset, refreshTreeAndNavigateTo, showToast, t],
  );

  const handleCreateChapterFromOutline = useCallback(
    async (anchor: TreeNode) => {
      const current = loadRef.current;
      if (!current) return;
      try {
        const plan = planChapterCreation(current.tree, anchor, outlinePreset, t);
        const createNode = async (step: CreateNodeStep) => {
          if (step.placement === "child") {
            return nodes.createChild(step.parentId, step.kind, step.label, step.title);
          }
          return nodes.createSibling(step.referenceId, step.kind, step.label, step.title);
        };
        const chapter = await createNode(plan.chapter);
        if (!plan.seedScene) {
          await refreshTreeAndNavigateTo(chapter.id);
          return;
        }
        const seeded = await nodes.createChild(chapter.id, "leaf", plan.seedSceneLabel, "");
        await refreshTreeAndNavigateTo(seeded.id);
      } catch (e) {
        showToast(t("workspace.toast.createChapterFailed", { error: String(e) }));
      }
    },
    [outlinePreset, refreshTreeAndNavigateTo, showToast, t],
  );

  const handleMoveSceneFromOutline = useCallback(
    async (target: TreeNode, direction: "up" | "down") => {
      const current = loadRef.current;
      if (!current) return;
      try {
        if (direction === "up") {
          await nodes.moveUp(target.id);
        } else {
          await nodes.moveDown(target.id);
        }
        await refreshTreeKeepNode(current.node.id);
      } catch (e) {
        showToast(t("workspace.toast.moveSceneFailed", { error: String(e) }));
      }
    },
    [refreshTreeKeepNode, showToast, t],
  );

  const handleMoveNodeTo = useCallback(
    async (target: TreeNode, parentId: string | null, ordinal: number) => {
      try {
        await nodes.moveTo(target.id, parentId, ordinal);
        await refreshTreeKeepNode(loadRef.current?.node.id ?? target.id);
      } catch (e) {
        showToast(t("workspace.toast.moveSceneFailed", { error: String(e) }));
      }
    },
    [refreshTreeKeepNode, showToast, t],
  );

  const handleSetNodeStatus = useCallback(
    async (target: TreeNode, status: NodeStatus) => {
      const current = loadRef.current;
      if (!current) return;
      try {
        await nodes.setStatus(target.id, status);
        await refreshTreeKeepNode(current.node.id);
      } catch (e) {
        showToast(t("workspace.toast.statusChangeFailed", { error: String(e) }));
      }
    },
    [refreshTreeKeepNode, showToast, t],
  );

  const handleSetFlashback = useCallback(
    async (target: TreeNode, flashback: boolean) => {
      const current = loadRef.current;
      if (!current) return;
      try {
        await nodes.setFlashback(target.id, flashback);
        await refreshTreeKeepNode(current.node.id);
      } catch (e) {
        showToast(t("workspace.toast.flashbackFailed", { error: String(e) }));
      }
    },
    [refreshTreeKeepNode, showToast, t],
  );

  const handleDeleteSceneFromOutline = useCallback(
    async (target: TreeNode) => {
      const current = loadRef.current;
      if (!current) return;
      const targetLabel = displayNodeLabel(language, target.label);
      const ok = await confirmDialog(
        target.kind === "leaf"
          ? t("workspace.confirm.deleteScene", { label: targetLabel })
          : t("workspace.confirm.deleteNode", { label: target.title ? `${targetLabel} · ${target.title}` : targetLabel }),
      );
      if (!ok) return;
      try {
        const deletedIDs = new Set(flatten([target]).map((n) => n.id));
        const leaves = flatten(current.tree).filter((n) => n.kind === "leaf");
        const deletedLeafIndexes = leaves
          .map((leaf, index) => (deletedIDs.has(leaf.id) ? index : -1))
          .filter((index) => index >= 0);
        const firstDeleted = deletedLeafIndexes.length > 0 ? Math.min(...deletedLeafIndexes) : -1;
        const lastDeleted = deletedLeafIndexes.length > 0 ? Math.max(...deletedLeafIndexes) : -1;
        const fallback = lastDeleted >= 0
          ? (leaves.slice(lastDeleted + 1).find((leaf) => !deletedIDs.has(leaf.id)) ??
            [...leaves.slice(0, firstDeleted)].reverse().find((leaf) => !deletedIDs.has(leaf.id)) ??
            null)
          : null;
        await nodes.delete(target.id);
        if (deletedIDs.has(current.node.id)) {
          if (fallback) {
            await refreshTreeAndNavigateTo(fallback.id);
          } else {
            navigate("/");
          }
        } else {
          await refreshTreeKeepNode(current.node.id);
        }
        showToast(t("workspace.toast.deleteSceneSuccess"));
      } catch (e) {
        showToast(t("workspace.toast.deleteSceneFailed", { error: String(e) }));
      }
    },
    [confirmDialog, language, navigate, refreshTreeAndNavigateTo, refreshTreeKeepNode, showToast, t],
  );

  const handleRepairOutline = useCallback(
    async () => {
      const current = loadRef.current;
      if (!current) return;
      const ok = await confirmDialog(t("workspace.confirm.repairOutline"));
      if (!ok) return;
      try {
        const snapshot = snapshotOutlineTree(current.tree);
        await repairOutlineTree(current.tree, nodes, t, outlinePreset);
        setOutlineUndoSnapshot(snapshot);
        await refreshTreeKeepNode(current.node.id);
        showToast(t("workspace.toast.repairOutlineSuccess"));
      } catch (e) {
        showToast(t("workspace.toast.repairOutlineFailed", { error: String(e) }));
      }
    },
    [confirmDialog, outlinePreset, refreshTreeKeepNode, showToast, t],
  );

  const handleUndoRepairOutline = useCallback(
    async () => {
      const current = loadRef.current;
      if (!current || !projectId || !outlineUndoSnapshot) return;
      const ok = await confirmDialog(t("workspace.confirm.undoRepairOutline"));
      if (!ok) return;
      try {
        await nodes.restoreOutline(projectId, outlineUndoSnapshot);
        setOutlineUndoSnapshot(null);
        await refreshTreeKeepNode(current.node.id);
        showToast(t("workspace.toast.undoRepairOutlineSuccess"));
      } catch (e) {
        showToast(t("workspace.toast.undoRepairOutlineFailed", { error: String(e) }));
      }
    },
    [confirmDialog, outlineUndoSnapshot, projectId, refreshTreeKeepNode, showToast, t],
  );

  // Navigate without re-fetching the tree (used by outline click + leaf neighbor cmds).
  const navigateToNode = useCallback(
    async (target: TreeNode | NodeRow) => {
      if (!projectId) return;
      const leaf = "children" in target ? findFirstLeaf(target as TreeNode) : (target as NodeRow);
      if (!leaf) {
        showToast(t("workspace.toast.noSceneToNavigate"));
        return;
      }
      const n = await nodes.get(leaf.id);
      const initialDoc = JSON.parse(n.content_doc ?? `{"type":"doc","content":[{"type":"paragraph"}]}`);
      // Functional setLoad so we don't clobber the latest tree.
      setLoad((prev) => (prev ? { ...prev, node: n, initialDoc } : prev));
      setCharCount(n.word_count);
      nodes.setLastOpened(projectId, n.id).catch(() => { /* benign */ });
    },
    [projectId, showToast, t],
  );

  // Initial load.
  useEffect(() => {
    if (!projectId) return;
    let cancelled = false;
    (async () => {
      try {
        // Before anything is read: the engine takes a newer version here, and
        // what it failed at is not a reason to keep the writer from their book.
        const opened = await syncApi.setActive(projectId, true).catch(() => null);
        if (opened?.problem && !cancelled) showToast(reasonMessage(opened.problem, t));
        const p = await projects.get(projectId);
        const state = location.state as { jumpToNodeId?: string; fillStoryWorldPrompt?: string } | null;
        const jumpTo = state?.jumpToNodeId;
        const target = jumpTo ?? p.last_opened_node_id;
        if (!target) throw new Error("project has no opened node");
        const next = await fetchTree(projectId, target);
        if (!cancelled) {
          setLoad(next);
          setCharCount(next.node.word_count);
          if (jumpTo || state?.fillStoryWorldPrompt) navigate(location.pathname, { replace: true, state: null });
        }
      } catch (e) {
        if (!cancelled) setError(String(e));
      }
    })();
    return () => { cancelled = true; };
  }, [fetchTree, location.pathname, location.state, navigate, projectId, showToast, t]);

  const activeMentionNodeId = load?.node.id;
  // Refresh mentioned entities when the active node changes.
  useEffect(() => {
    if (activeMentionNodeId) refreshMentioned(activeMentionNodeId);
  }, [activeMentionNodeId, refreshMentioned]);

  // Listen for "new entity" event dispatched by MentionExtension.
  useEffect(() => {
    if (!projectId) return;
    const handler = async (detail: LinettaEventMap["linetta:mention-pick-new"]) => {
      try {
        const created = await entitiesApi.create({ project_id: projectId, kind: "character", name: detail.query });
        detail.editor.chain().focus().deleteRange(detail.range).insertContent([
          { type: "mention", attrs: { id: created.id, label: created.name } },
          { type: "text", text: " " },
        ]).run();
        setContextualEditOpen(false);
        setEntitySheetId(created.id);
      } catch (err) {
        showToast(t("workspace.toast.entityCreateFailed", { error: String(err) }));
      }
    };
    return subscribeAppEvent("linetta:mention-pick-new", handler);
  }, [projectId, showToast, t]);

  // Global Cmd+R reload + Cmd+P palette toggle + Cmd+F search + Cmd+Shift+F
  // contextual edit + Cmd+J agent panel.
  //
  // Cmd+I (AI draft) is gone with the companion and is deliberately left
  // unbound rather than reassigned. The guard that used to swallow it while
  // the AI modal was open went with it too: that guard tested that modal
  // specifically, not modals in general. Cmd+J used to be unbound for the
  // same reason; it is not any more, now that it opens the agent panel (#95)
  // instead of staying reserved for a companion that is not coming back.
  useEffect(() => {
    const handler = (e: KeyboardEvent) => {
      const isMac = navigator.platform.toLowerCase().includes("mac");
      const mod = isMac ? e.metaKey : e.ctrlKey;
      if (!mod) return;
      if (e.key.toLowerCase() === "r") {
        e.preventDefault();
        // Flush and wait for any pending/in-flight autosave before tearing
        // the page down, so the last few keystrokes are not lost (#104).
        // Referencing `flushPendingSave` here (declared further below) is
        // safe: this handler only runs later, on a keydown event, by which
        // point the whole component body — including that const — has
        // already executed. See the toggleAgent note below for why it is
        // not listed as a dependency of this effect.
        void flushPendingSave().finally(() => window.location.reload());
      } else if (e.key.toLowerCase() === "p" || e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPaletteOpen((v) => !v);
      } else if (e.key.toLowerCase() === "f") {
        e.preventDefault();
        if (e.shiftKey) {
          setSearchOpen(false);
          setFactBookOpen(false);
          setEntitySheetId(null);
          setThreadSheetId(null);
          setContextualEditOpen((v) => !v);
          return;
        }
        setSearchOpen(true);
      } else if (e.shiftKey && e.code === "KeyE") {
        // By position, not letter: a Korean input source reports "ㄸ" here.
        e.preventDefault();
        toggleReading();
      } else if (e.shiftKey && e.code === "KeyM") {
        e.preventDefault();
        startNoteRef.current();
      } else if (e.key.toLowerCase() === "j" && agentAvailableRef.current) {
        e.preventDefault();
        toggleAgent();
      }
    };
    window.addEventListener("keydown", handler);
    return () => window.removeEventListener("keydown", handler);
    // Registered once on mount, same as the rest of this handler. toggleAgent
    // is declared further down with useCallback(..., []), so its identity is
    // stable and never changes — listing it would not change when this
    // effect re-runs, only invite a forward-reference ReferenceError, since
    // deps are evaluated eagerly at this line while toggleAgent's own const
    // has not been reached yet. agentAvailableRef is read through a ref for
    // the same reason `agentAvailable` itself can't be listed here: a plain
    // dependency would be captured once, at mount, and the diagnostics fetch
    // that sets it hasn't resolved yet at that point.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Scenes whose last save failed: their newest text is only on screen.
  const unsavedScenesRef = useRef(new Set<string>());

  const folderEnabled = useRef(false);
  folderEnabled.current = Boolean(settingsRow?.folder_sync_enabled && settingsRow.folder_sync_dir);
  const folderBackup = useMemo(() => idleBackup(async () => {
    if (!folderEnabled.current) return;
    try {
      const result = await folderSyncNow();
      if (result.error) showToast(result.error);
    } catch (e) {
      showToast(String(e));
    }
  }), [showToast]);

  useEngineEvent<McpChangedPayload>("mcp-changed", event => {
    if (event.project_id === projectId && event.node_ids?.length) folderBackup.touch();
  });
  const saveNow = useCallback(
    async (nodeId: string, doc: object) => {
      const isActive = () => loadRef.current?.node.id === nodeId;
      // Snapshot the revision this save is for *before* awaiting the RPC. If
      // onChange bumps it again while the request is in flight, a newer edit
      // exists that this response did not cover — the buffer must stay dirty
      // under it rather than being cleared out from under the writer (#106).
      const rev = editRevisionRef.current;
      // Read now: by the time the save lands the writer may be elsewhere.
      const notePositions = isActive() ? liveEditor()?.notePositions() ?? [] : [];
      if (isActive()) setSaveStatus({ kind: "saving" });
      try {
        await sceneSaveQueue.save(nodeId, JSON.stringify(doc));
        unsavedScenesRef.current.delete(nodeId);
        folderBackup.touch();
        moveNotes(notePositions);
        if (projectId) void syncApi.touch(projectId).catch(() => {});
        if (isActive()) {
          setSaveStatus({ kind: "saved", at: Date.now() });
          if (rev === editRevisionRef.current) setEditorDirty(false);
        }
        refreshMentioned(nodeId);
      } catch (e) {
        unsavedScenesRef.current.add(nodeId);
        // A save failure must never blank the editor out from under the
        // writer (#105) — surface it as a status, not a route-level error.
        if (isActive()) {
          setSaveStatus({ kind: "error", message: saveErrorMessage(e, t) });
        }
      }
    },
    [folderBackup, liveEditor, moveNotes, projectId, refreshMentioned, sceneSaveQueue, t],
  );
  const debouncedSave = useKeyedDebouncedCallback(saveNow, SAVE_DEBOUNCE_MS);
  // Flushes any pending debounced save and waits for every in-flight/queued
  // scene save to settle. Callers await this before anything that would tear
  // the editor down (navigating away, reloading) so the writer's last
  // keystrokes are never silently dropped (#104).
  const flushPendingSave = useCallback(async () => {
    debouncedSave.flush();
    await sceneSaveQueue.idle();
  }, [debouncedSave, sceneSaveQueue]);

  // A panel with unsaved writing in it stays until the writer has answered.
  const panelDirtyRef = useRef(false);
  const setPanelDirty = useCallback((dirty: boolean) => { panelDirtyRef.current = dirty; }, []);
  const askDiscard = useCallback(() => confirmDialog(t("common.discardConfirm")), [confirmDialog, t]);
  /** Leaves this screen for another route, asking first about unsaved writing
   *  in the panel; the manuscript itself is flushed, never asked about. */
  const leaveTo = useCallback(async (go: () => void) => {
    if (panelDirtyRef.current && !(await askDiscard())) return;
    panelDirtyRef.current = false;
    await flushPendingSave();
    go();
  }, [askDiscard, flushPendingSave]);

  // A restart into an update ends the process, so it goes ahead only once
  // every scene is saved.
  useEffect(
    () =>
      onBeforeRestart(async () => {
        await flushPendingSave();
        await folderBackup.flush();
        return unsavedScenesRef.current.size === 0;
      }),
    [flushPendingSave, folderBackup],
  );

  // Organizing on its own (#387): the engine runs it only when the writer
  // switched it on for that moment.
  const openEpisodeId = useMemo(
    () => (load ? findEpisodeNode(load.tree, load.node.id, outlinePreset)?.id ?? null : null),
    [load, outlinePreset],
  );
  const markOrganizeActivity = useAutoOrganize({
    projectId: load?.project.id ?? null,
    nodeId: load?.node.id ?? null,
    episodeId: openEpisodeId,
    organize: (projectId, nodeId, trigger) => agentApi.organize(projectId, nodeId, false, trigger),
    flush: flushPendingSave,
  });

  /** Asks for the open scene's episode to be read for what the record lacks
   *  (#387). It runs in the background; what it finds lands in the inbox. */
  const organizeOpenEpisode = useCallback(async () => {
    const current = loadRef.current;
    if (!current) return;
    await organizeEpisode(current.project.id, current.node.id, {
      organize: agentApi.organize,
      flush: flushPendingSave,
      confirm: confirmDialog,
      toast: showToast,
      t,
      errorMessage: (e) => rpcErrorMessage(e, t),
    });
  }, [flushPendingSave, confirmDialog, showToast, t]);
  // Leaving a work hands it to automatic sync, once what was typed has landed.
  // Going to the background sends it too; coming back looks for what arrived.
  const flushRef = useRef(flushPendingSave);
  flushRef.current = flushPendingSave;
  useEffect(() => {
    if (!projectId) return undefined;
    const hide = () => {
      void flushRef.current().finally(() => { void folderBackup.flush(); void syncApi.runNow(projectId).catch(() => {}); });
    };
    const show = () => {
      void syncApi.runNow().catch(() => {});
    };
    // iOS sends no blur when the app goes to the background, only this.
    const visibility = () => {
      if (document.visibilityState === "hidden") hide();
      else show();
    };
    window.addEventListener("blur", hide);
    window.addEventListener("focus", show);
    document.addEventListener("visibilitychange", visibility);
    return () => {
      window.removeEventListener("blur", hide);
      window.removeEventListener("focus", show);
      document.removeEventListener("visibilitychange", visibility);
      void flushRef.current().finally(() => { void folderBackup.flush(); void syncApi.setActive(projectId, false).catch(() => {}); });
    };
  }, [projectId, folderBackup]);
  // The dialog publishes what is saved, so the last keystrokes are saved
  // first — otherwise the site would get the text from a second ago.
  const openPublish = useCallback(async (nodeId: string) => {
    await flushPendingSave();
    setPublishTarget(nodeId);
  }, [flushPendingSave]);
  // What goes up is what is saved, and a pull must not race a save of the old
  // text, so the buffer lands before the dialog opens.
  const openVault = useCallback(async () => {
    await flushPendingSave();
    setVaultOpen(true);
  }, [flushPendingSave]);
  const closePublish = useCallback(() => {
    setPublishTarget(null);
    // The site now has new text; the engine marked the episode's nodes
    // published. Pull the tree so the status dots say so.
    const current = loadRef.current;
    if (current) void refreshTreeKeepNode(current.node.id).catch(() => {});
  }, [refreshTreeKeepNode]);
  const idleDirtyRef = useRef(false);
  const handleIdleCheckpoint = useCallback(async () => {
    if (!idleDirtyRef.current) return;
    const currentLoad = loadRef.current;
    const doc = zenOpenRef.current
      ? zenEditorRef.current?.getDoc()
      : editorRef.current?.getDoc();
    if (!currentLoad || !doc) return;
    idleDirtyRef.current = false;
    try {
      await snapshots.createAuto(currentLoad.node.id, JSON.stringify(doc));
      setVersionsKept((n) => n + 1);
    } catch {
      /* benign: idle checkpoints are best-effort */
    }
  }, []);
  // The text a scene opened with, kept as a version at the first edit. The
  // idle checkpoint alone misses most sessions: a writer who moves on to the
  // next scene within two minutes would leave nothing to go back to.
  const openingKeptRef = useRef("");
  const keepOpeningText = useCallback(() => {
    const current = loadRef.current;
    if (!current) return;
    const key = `${current.node.id}:${current.node.content_version ?? current.node.updated_at}`;
    if (openingKeptRef.current === key) return;
    openingKeptRef.current = key;
    if (current.node.word_count === 0) return;
    snapshots
      .createAuto(current.node.id, JSON.stringify(current.initialDoc))
      .then(() => setVersionsKept((n) => n + 1))
      .catch(() => { /* benign: the same best effort as the idle checkpoint */ });
  }, []);
  const { markActivity, cancel: cancelIdleCheckpoint } = useIdleTimer(
    IDLE_CHECKPOINT_MS,
    handleIdleCheckpoint,
  );
  useEffect(() => {
    idleDirtyRef.current = false;
    setEditorDirty(false);
    cancelIdleCheckpoint();
  }, [load?.node.id, cancelIdleCheckpoint]);
  const throttledLastOpened = useThrottledCallback(
    useCallback(() => {
      if (!load) return;
      nodes.setLastOpened(load.project.id, load.node.id).catch(() => { /* benign */ });
    }, [load]),
    LAST_OPENED_THROTTLE_MS,
  );

  useEffect(() => {
    if (!load) return;
    throttledLastOpened();
  }, [load, throttledLastOpened]);

  const handleSearchSelect = useCallback(
    async (result: SearchResult) => {
      if (load?.project.id === result.project_id) {
        await navigateToNode({ id: result.node_id } as NodeRow);
        return;
      }
      // Different project: this Workspace instance unmounts, so any pending
      // autosave must land first (#104).
      await leaveTo(() => navigate(`/workspace/${result.project_id}`, { state: { jumpToNodeId: result.node_id } }));
    },
    [leaveTo, load?.project.id, navigate, navigateToNode],
  );

  const handleManualSave = useCallback(
    async (doc: object) => {
      if (!load) return;
      debouncedSave.cancel(load.node.id);
      const rev = editRevisionRef.current;
      setSaveStatus({ kind: "saving" });
      try {
        const notePositions = liveEditor()?.notePositions() ?? [];
        await sceneSaveQueue.save(load.node.id, JSON.stringify(doc));
        folderBackup.touch();
        unsavedScenesRef.current.delete(load.node.id);
        moveNotes(notePositions);
        await snapshots.createManual(load.node.id, JSON.stringify(doc));
        setVersionsKept((n) => n + 1);
        setSaveStatus({ kind: "saved", at: Date.now() });
        if (rev === editRevisionRef.current) setEditorDirty(false);
        showToast(t("workspace.toast.snapshotSaved"));
      } catch (e) {
        unsavedScenesRef.current.add(load.node.id);
        // Same contract as saveNow: never blank the editor on a save failure
        // (#105).
        setSaveStatus({ kind: "error", message: saveErrorMessage(e, t) });
      }
    },
    [debouncedSave, folderBackup, liveEditor, load, moveNotes, sceneSaveQueue, showToast, t],
  );

  // Re-count after the writer stops typing, and after an agent or a scene
  // change replaces the buffer. Debounced because it walks the whole doc.
  useEffect(() => {
    if (!load) return undefined;
    let cancelled = false;
    const timer = window.setTimeout(() => {
      void (async () => {
        try {
          const doc = editorRef.current?.getDoc();
          if (!doc) return;
          const allEntities = await entitiesApi.list(load.project.id);
          if (!cancelled) setAutoMentionFound(countAutoMentionCandidates(doc, allEntities));
        } catch {
          /* benign: the count is a hint, not a feature the writer waits on */
        }
      })();
    }, AUTO_MENTION_SCAN_MS);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [load, autoMentionScanKey]);

  const handleAutoMentionScene = useCallback(async () => {
    if (!load) return;
    const editor = editorRef.current?.editor;
    const doc = editorRef.current?.getDoc();
    if (!editor || !doc) return;
    setAutoMentionBusy(true);
    try {
      const allEntities = await entitiesApi.list(load.project.id);
      const result = autoMentionDoc(doc, allEntities);
      if (result.applied === 0) {
        setAutoMentionFound(0);
        showToast(t("workspace.toast.autoMentionNone"));
        return;
      }
      setSaveStatus({ kind: "saving" });
      debouncedSave.cancel(load.node.id);
      editor.commands.setContent(result.doc);
      const updated = await sceneSaveQueue.save(load.node.id, JSON.stringify(result.doc));
      setLoad((prev) => (prev ? { ...prev, node: updated, initialDoc: result.doc } : prev));
      setCharCount(updated.word_count);
      await refreshMentioned(load.node.id);
      setSaveStatus({ kind: "saved", at: Date.now() });
      setAutoMentionFound(0);
      showToast(t("workspace.toast.autoMentionApplied", { count: result.applied }));
    } catch (e) {
      setSaveStatus({ kind: "error", message: String(e) });
      showToast(t("workspace.toast.scanSceneFailed", { error: String(e) }));
    } finally {
      setAutoMentionBusy(false);
    }
  }, [debouncedSave, load, refreshMentioned, sceneSaveQueue, showToast, t]);

  /** Links names in scenes written before they were registered. It writes into
   *  the manuscript, so the writer sees how much first, nothing is left unsaved
   *  under it, and the open scene cannot be typed in until it is reloaded. */
  const rebuildAppearanceIndex = useCallback(async () => {
    if (!projectId) return;
    const saved = async () => {
      await flushPendingSave();
      if (unsavedScenesRef.current.size > 0) throw new Error(t("workspace.relink.unsaved"));
    };
    await saved();
    const plan = await mentionsApi.relinkPreview(projectId);
    if (plan.scenes === 0) {
      showToast(t("workspace.relink.none"));
      return;
    }
    if (!(await confirmDialog(t("workspace.relink.confirm", { scenes: plan.scenes, links: plan.links })))) return;
    const editor = liveEditor()?.editor;
    const wasEditable = editor?.isEditable ?? false;
    editor?.setEditable(false, false);
    try {
      await saved();
      const done = await mentionsApi.relinkWork(projectId, plan.versions);
      const open = loadRef.current?.node.id;
      if (open && done.node_ids.includes(open)) {
        await reloadSceneFromEngine(open);
        await refreshMentioned(open);
        setAutoMentionFound(0);
      }
      if (done.scenes > 0) {
        folderBackup.touch();
        void syncApi.touch(projectId).catch(() => {});
      }
      setCanonRefreshKey((k) => k + 1);
      showToast([
        t("workspace.relink.done", { scenes: done.scenes, links: done.links }),
        done.skipped > 0 ? t("workspace.relink.skipped", { count: done.skipped }) : "",
      ].filter(Boolean).join(" "), { durationMs: 5000 });
    } finally {
      if (editor && !editor.isDestroyed) editor.setEditable(wasEditable, false);
    }
  }, [confirmDialog, flushPendingSave, folderBackup, liveEditor, projectId, refreshMentioned, reloadSceneFromEngine, showToast, t]);

  const handleSceneTitleCommit = useCallback(
    async (title: string) => {
      if (!load) return;
      const nextTitle = title === load.node.label ? "" : title;
      try {
        await nodes.rename(load.node.id, load.node.label, nextTitle);
        await refreshTreeKeepNode(load.node.id);
      } catch (e) {
        showToast(t("workspace.toast.sceneTitleSaveFailed", { error: String(e) }));
        throw e;
      }
    },
    [load, refreshTreeKeepNode, showToast, t],
  );

  const handleProjectTitleCommit = useCallback(
    async (title: string) => {
      if (!load) return;
      try {
        const updated = await projects.update({ id: load.project.id, title });
        setLoad((prev) => (prev ? { ...prev, project: updated } : prev));
      } catch (e) {
        showToast(t("workspace.toast.novelTitleSaveFailed", { error: String(e) }));
        throw e;
      }
    },
    [load, showToast, t],
  );


  const toggleFactBook = useCallback(() => {
    setFactBookSelectedClaimRequest(null);
    // A continuity fact ref's target (story-assist Phase 2 review): without
    // this, closing the panel and reopening it plainly from this same
    // button would still carry a stale highlight target from whatever
    // observation was last opened, scoping the list to the whole work
    // instead of this scene and highlighting a card the writer has nothing
    // to do with right now.
    setFactBookHighlightId(null);
    setContinuityFocusRequest(null);
    setFactBookOpen((v) => {
      const next = !v;
      if (next) {
            setContextualEditOpen(false);
        setCanonOpen(false);
        setAgentOpen(false);
        setEntitySheetId(null);
        setThreadSheetId(null);
          }
      return next;
    });
  }, []);

  const toggleContextualEdit = useCallback(() => {
    setContextualEditOpen((v) => {
      const next = !v;
      if (next) {
        setContextualSeed(null);
        setFactBookSelectedClaimRequest(null);
        setFactBookHighlightId(null);
        setContinuityFocusRequest(null);
        setFactBookOpen(false);
        setCanonOpen(false);
        setAgentOpen(false);
            setEntitySheetId(null);
        setThreadSheetId(null);
          }
      return next;
    });
  }, []);

  const toggleCanon = useCallback(() => {
    setCanonOpen((v) => {
      const next = !v;
      if (next) {
        setFactBookSelectedClaimRequest(null);
        setFactBookHighlightId(null);
        setContinuityFocusRequest(null);
        setFactBookOpen(false);
        setContextualEditOpen(false);
        setAgentOpen(false);
        setEntitySheetId(null);
        setThreadSheetId(null);
      }
      return next;
    });
  }, []);

  const toggleAgent = useCallback(() => {
    setAgentOpen((v) => {
      const next = !v;
      if (next) {
        setFactBookSelectedClaimRequest(null);
        setFactBookHighlightId(null);
        setContinuityFocusRequest(null);
        setFactBookOpen(false);
        setContextualEditOpen(false);
        setCanonOpen(false);
        setEntitySheetId(null);
        setThreadSheetId(null);
      }
      return next;
    });
  }, []);

  // story-assist followups: the open-observations badge (ContextPanel) must
  // not just open Story World — it must land on the open tab of the
  // current scene's continuity section, already expanded. Reuses the same
  // "close every other inspector-slot panel, clear stale highlight state"
  // shape every toggle above follows, then bumps continuityFocusRequest so
  // ContinuitySection (via CanonPanel) reacts even when canonOpen was
  // already true and a plain setCanonOpen(true) would be a no-op render.
  const [impactBusy, setImpactBusy] = useState(false);
  const [impactTarget, setImpactTarget] = useState<ImpactTarget>();
  const openContinuityForScene = useCallback((target?: ImpactTarget) => {
    setImpactTarget(target);
    setFactBookSelectedClaimRequest(null);
    setFactBookHighlightId(null);
    setFactBookOpen(false);
    setContextualEditOpen(false);
    setAgentOpen(false);
    setEntitySheetId(null);
    setThreadSheetId(null);
    setCanonOpen(true);
    setContinuityFocusRequest((n) => (n ?? 0) + 1);
  }, []);

  useEffect(() => { setImpactBusy(false); setImpactTarget(undefined); }, [projectId]);
  useEngineEvent<{ project_id: string; outcome: string }>("agent-impact", event => {
    if (event.project_id !== projectId) return;
    setImpactBusy(false);
    showToast(t(event.outcome === "done" ? "writer.done" : "writer.failed"));
  });
  const findImpact: FindImpact = async (kind, id) => {
    if (!projectId || impactBusy || !await confirmDialog(t("writer.confirm"))) return;
    setImpactBusy(true);
    try {
      await flushPendingSave();
      if (unsavedScenesRef.current.size) throw new Error(t("writer.failed"));
      const since = Date.now();
      await continuity.impactCheck(projectId, kind, id);
      if (loadRef.current?.project.id === projectId) openContinuityForScene({ key: `${kind}:${id}`, since });
    } catch (e) {
      setImpactBusy(false);
      showToast(rpcErrorMessage(e, t));
    }
  };

  const runSelectionNote = (run: (at: NoteAt | null) => void) => {
    setSelectionMenu(null);
    run(editorRef.current?.pickNotePassage() ?? null);
  };

  const runSelectionFactCheck = useCallback((passage: SelectionPassage) => {
    editorRef.current?.setSelection({ from: passage.from, to: passage.to });
    setSelectionMenu(null);
    setContextualEditOpen(false);
    setEntitySheetId(null);
    setThreadSheetId(null);
    setFactBookOpen(true);
    setFactBookSelectedClaimRequest({
      id: `selection-${++factBookSelectionSeqRef.current}`,
      claim: passage.text,
    });
  }, []);

  // story-assist Phase 2: a continuity observation's fact ref opens the Fact
  // Book scrolled to and highlighting the card it already points at —
  // factBookHighlightId, not factBookSelectedClaimRequest, which would
  // instead fill the new-card form with that card's own claim text and
  // read as "make a new one" (code review caught this: it risked a
  // duplicate card for something that already existed). factBookOpen's
  // branch outranks canonOpen's in the render chain below, so closing it
  // (onClose there) falls straight back to the ContinuitySection the
  // writer came from, the same way EntitySheet already does for entity
  // refs (see CanonPanel's own comment on that).
  const openFactFromContinuity = useCallback((factId: string) => {
    setFactBookOpen(true);
    setFactBookHighlightId(factId);
  }, []);

  // A passage asked for in a scene that is not open yet waits here until
  // that scene's editor is ready (handleEditorReady).
  const pendingRevealRef = useRef<PassageTarget | null>(null);

  const applyReveal = useCallback((target: PassageTarget) => {
    if (target.noteId && editorRef.current?.revealNote(target.noteId)) return;
    const result = editorRef.current?.revealParagraph(
      target.paragraphFrom,
      target.paragraphTo ?? target.paragraphFrom,
      target.quote,
    );
    if (result === "missing") {
      showToast(t("workspace.toast.passageMissing"));
    } else if (result === "paragraph" && target.quote?.trim()) {
      showToast(t("workspace.toast.passageQuoteMissing"));
    }
  }, [showToast, t]);

  /** Opens a scene at a cited paragraph and lights the quote (#385). */
  const revealPassage = useCallback(async (target: PassageTarget) => {
    if (loadRef.current?.node.id === target.nodeId && editorRef.current?.editor) {
      applyReveal(target);
      return;
    }
    pendingRevealRef.current = target;
    try {
      await navigateToNode({ id: target.nodeId } as NodeRow);
    } catch (e) {
      pendingRevealRef.current = null;
      showToast(t("workspace.toast.passageMissing"));
      console.warn("revealPassage", e);
    }
  }, [applyReveal, navigateToNode, showToast, t]);

  // Called with the scene the ready editor shows, taken from the render that
  // mounted it. A passage waiting for some other scene is dropped: the writer
  // went elsewhere before it opened, and it should not jump out at them later.
  const handleEditorReady = useCallback((nodeId: string) => {
    const target = pendingRevealRef.current;
    pendingRevealRef.current = null;
    if (target?.nodeId === nodeId) applyReveal(target);
  }, [applyReveal]);


  /** Opens the side pane on a view. Another scene defaults to the one read last,
   *  or the scene before this one: what a writer most often checks against. */
  const [sideFirst, setSideFirst] = useState(false);
  const openSidePane = useCallback((view: SidePaneView) => {
    const current = loadRef.current;
    if (view === "reference" && current) {
      setReferenceNodeId((prev) => {
        if (prev) return prev;
        const { prev: before, next: after } = leafNeighbors(current.tree, current.node.id);
        return (before ?? after)?.id ?? null;
      });
    }
    setSideFirst(true);
    setSidePane(view);
  }, []);

  const openBeside = useCallback((nodeId: string) => {
    setReferenceNodeId(nodeId);
    setSideFirst(true);
    setSidePane("reference");
  }, []);

  /** Shows what changed in a scene, since `snapshotId` when one is given. */
  const openHistory = useCallback(async (nodeId: string, snapshotId?: string) => {
    if (loadRef.current?.node.id !== nodeId) {
      try {
        await navigateToNode({ id: nodeId } as NodeRow);
      } catch {
        showToast(t("workspace.toast.noSceneToNavigate"));
        return;
      }
    }
    setHistoryRequest((prev) => (snapshotId ? { nodeId, snapshotId, nonce: (prev?.nonce ?? 0) + 1 } : null));
    setSideFirst(true);
    setSidePane("history");
  }, [navigateToNode, showToast, t]);

  useEffect(() => {
    setReferenceNodeId(null);
    setHistoryRequest(null);
    setSidePane(null);
  }, [projectId]);

  // Keep the mounted pane and its scroll position behind a narrow inspector.
  const rightPanelOf = (s: RightSlot) => s.factBookOpen ? "factBook"
    : s.contextualEditOpen ? "contextual"
    : s.entitySheetId ? "entity"
    : s.threadSheetId ? "thread"
    : s.canonOpen ? "canon"
    : s.proposalInboxOpen ? "proposals"
    : s.forecastSheetOpen ? "forecast"
    : s.agentOpen && agentAvailable ? "agent"
    : s.stylePanelOpen ? "style"
    : null;
  const slot = useHeldSlot<RightSlot>(
    { factBookOpen, contextualEditOpen, entitySheetId, threadSheetId, canonOpen, proposalInboxOpen, forecastSheetOpen, agentOpen, stylePanelOpen },
    (s) => `${rightPanelOf(s)}:${s.entitySheetId ?? ""}`,
    panelDirtyRef,
    askDiscard,
    (s) => {
      setFactBookOpen(s.factBookOpen);
      setContextualEditOpen(s.contextualEditOpen);
      setEntitySheetId(s.entitySheetId);
      setThreadSheetId(s.threadSheetId);
      setCanonOpen(s.canonOpen);
      setProposalInboxOpen(s.proposalInboxOpen);
      setForecastSheetOpen(s.forecastSheetOpen);
      setAgentOpen(s.agentOpen);
      setStylePanelOpen(s.stylePanelOpen);
    },
  );
  const rightPanel = rightPanelOf(slot);
  // Another panel over the style screen ends it: closing that one leads to the
  // editor or its own list, not back to a screen opened long before.
  useEffect(() => { if (rightPanel && rightPanel !== "style") setStylePanelOpen(false); }, [rightPanel]);
  // On desktop the existing side-split CSS can also bring the pane
  // forward again without unmounting the inspector behind it.
  useEffect(() => { setSideFirst(false); }, [rightPanel]);
  const parked = !sideFirst && parkSidePane(Boolean(rightPanel), wide);

  const showContext = useCallback((open: boolean) => {
    if (panelsFloat) {
      setContextSheet(open);
      return;
    }
    setContextDocked(open);
    try {
      window.localStorage.setItem(CONTEXT_OPEN_KEY, String(open));
    } catch {
      // Remembered only as a convenience.
    }
  }, [panelsFloat]);

  // The scene's own details lie under every other panel, so asking for them
  // puts those away.
  const contextShown = contextOpen && !rightPanel && !sidePane;
  const toggleContext = () => {
    if (contextShown) {
      showContext(false);
      focusEditor();
      return;
    }
    setFactBookOpen(false);
    setFactBookSelectedClaimRequest(null);
    setFactBookHighlightId(null);
    setContextualEditOpen(false);
    setContextualSeed(null);
    setEntitySheetId(null);
    setThreadSheetId(null);
    setCanonOpen(false);
    setProposalInboxOpen(false);
    setForecastSheetOpen(false);
    setAgentOpen(false);
    setStylePanelOpen(false);
    setSidePane(null);
    showContext(true);
  };
  const toggleSidePane = (view: SidePaneView) => {
    if (!parked && sidePane === view) setSidePane(null);
    else openSidePane(view);
  };

  const applyViewSettings = (patch: SettingsPatch) => {
    // Drawn at once; the engine's answer is what stays.
    if (settingsRow) dispatchAppEvent("linetta:settings-updated", { ...settingsRow, ...patch } as SettingsRow);
    settingsApi.set(patch)
      .then((next) => dispatchAppEvent("linetta:settings-updated", next))
      .catch((err) => {
        if (settingsRow) dispatchAppEvent("linetta:settings-updated", settingsRow);
        showToast(rpcErrorMessage(err, t));
      });
  };
  useEffect(() => subscribeAppEvent("linetta:settings-updated", setSettingsRow), []);

  const runSelectionAskAgent = useCallback((passage: SelectionPassage) => {
    if (!loadRef.current) return;
    setSelectionMenu(null);
    setFactBookSelectedClaimRequest(null);
    setFactBookHighlightId(null);
    setFactBookOpen(false);
    setContextualEditOpen(false);
    setCanonOpen(false);
    setProposalInboxOpen(false);
    setEntitySheetId(null);
    setThreadSheetId(null);
    setAgentOpen(true);
    setAgentSelection({ id: ++agentSelectionSeqRef.current, text: passage.text, nodeId: loadRef.current.node.id });
  }, []);

  const runSelectionIllustrate = useCallback((passage: SelectionPassage) => {
    setSelectionMenu(null);
    setIllustrationDialog({ scene: passage.text, sourceNodeId: loadRef.current?.node.id });
  }, []);

  const selectionActions = useMemo<SelectionActions>(() => ({
    factCheck: runSelectionFactCheck,
    askAgent: agentAvailable ? runSelectionAskAgent : undefined,
    illustrate: agentAvailable ? runSelectionIllustrate : undefined,
  }), [agentAvailable, runSelectionAskAgent, runSelectionFactCheck, runSelectionIllustrate]);

  // A picture goes in at the editor's selection, which the modal leaves
  // where the writer had it.
  const insertIllustration = useCallback((meta: IllustrationMeta) => {
    editorRef.current?.insertIllustration(meta.id, meta.caption);
    setGalleryOpen(false);
    setIllustrationDialog(null);
    showToast(t("illustration.inserted"));
  }, [showToast, t]);

  const openImageSettings = useCallback(() => {
    setIllustrationDialog(null);
    setGalleryOpen(false);
    void leaveTo(() => {
      rememberSettingsCategory("images");
      navigate("/settings");
    });
  }, [leaveTo, navigate]);

  // The work whose pictures the state below describes; an answer for a work
  // the writer has since left is dropped.
  const illustrationProjectRef = useRef(projectId);
  illustrationProjectRef.current = projectId;
  const refreshIllustrationState = useCallback(async (pId: string) => {
    try {
      const [reps, waiting] = await Promise.all([
        illustrationsApi.representatives(pId),
        illustrationRequestsApi.list(pId, ["pending", "failed"]),
      ]);
      if (illustrationProjectRef.current !== pId) return;
      setRepresentatives(new Map(Object.entries(reps)));
      setOpenIllustrationRequests(waiting.length);
    } catch {
      /* benign: the outline and the badge just show nothing new */
    }
  }, []);

  useEffect(() => {
    setRepresentatives(new Map());
    setOpenIllustrationRequests(0);
    if (projectId && agentAvailable) void refreshIllustrationState(projectId);
  }, [projectId, agentAvailable, refreshIllustrationState]);

  // A request left, drawn or decided — by the panel's card, the gallery, or
  // an external agent. A drawing put into the open scene reloads it, the
  // same way an agent's prose does, unless the writer has unsaved typing
  // (their next save then meets the version check instead).
  useEngineEvent<IllustrationsChangedPayload>("illustrations-changed", (payload) => {
    if (!projectId || payload.project_id !== projectId) return;
    void refreshIllustrationState(projectId);
    const open = loadRef.current?.node.id;
    if (open && payload.node_ids?.includes(open) && !editorDirty) void reloadSceneFromEngine(open);
  });

  // What the gallery can make a picture stand for: the open scene and the
  // episode (or chapter) it sits in.
  const nodeLabels = useMemo(() => {
    const out = new Map<string, string>();
    const walk = (list: TreeNode[]) => {
      for (const n of list) {
        out.set(n.id, [displayNodeLabel(language, n.label), n.title].filter(Boolean).join(" · "));
        walk(n.children);
      }
    };
    walk(load?.tree ?? []);
    return out;
  }, [load?.tree, language]);
  // A scene as a relationship's history names it (#386): its episode, then
  // itself, "3화 · 씬 2".
  const sceneLabels = useMemo(() => {
    const out = new Map<string, string>();
    const walk = (list: TreeNode[], parent: string) => {
      for (const n of list) {
        const own = displayNodeLabel(language, n.label) || n.title;
        out.set(n.id, [parent, own].filter(Boolean).join(" · "));
        walk(n.children, n.kind === "leaf" ? parent : own);
      }
    };
    walk(load?.tree ?? [], "");
    return out;
  }, [load?.tree, language]);
  const sceneChoices = useMemo(
    () => flatten(load?.tree ?? [])
      .filter((n) => n.kind === "leaf")
      .map((n) => ({ id: n.id, label: [sceneLabels.get(n.id), n.title].filter(Boolean).join(" · ") })),
    [load?.tree, sceneLabels],
  );
  // What the export dialog offers (#383): the whole work, each container
  // above the open scene from the top down, then the scene itself.
  const exportScopes = useMemo<ExportScope[]>(() => {
    const scopes: ExportScope[] = [{ label: t("exportDialog.scope.work") }];
    if (!load) return scopes;
    const byId = new Map(flatten(load.tree).map((n) => [n.id, n] as const));
    const above: ExportScope[] = [];
    for (let id = load.node.parent_id ?? undefined; id; id = byId.get(id)?.parent_id ?? undefined) {
      above.unshift({ nodeId: id, label: t("exportDialog.scope.container", { label: nodeLabels.get(id) ?? "" }) });
    }
    scopes.push(...above);
    if (load.node.kind === "leaf") scopes.push({ nodeId: load.node.id, label: t("exportDialog.scope.scene"), leaf: true });
    return scopes;
  }, [load, nodeLabels, t]);
  const representativeTargets = useMemo<RepresentativeTarget[]>(() => {
    if (!load) return [];
    const targets: RepresentativeTarget[] = [];
    if (load.node.kind === "leaf") targets.push({ id: load.node.id, label: nodeLabels.get(load.node.id) ?? load.node.label });
    const parent = load.node.parent_id;
    if (parent && nodeLabels.has(parent)) targets.push({ id: parent, label: nodeLabels.get(parent) ?? "" });
    return targets;
  }, [load, nodeLabels]);

  const copyNodeText = useCallback(async (node: Pick<TreeNode, "id">) => {
    try {
      const payload = await exportApi.nodeText(node.id);
      const copyProfile = normalizePlatformProfile(settingsRow?.copy_profile);
      const text = transformPlatformText(payload.text, copyProfile);
      if (!navigator.clipboard?.writeText) {
        throw new Error("clipboard unavailable");
      }
      await navigator.clipboard.writeText(text);
      showToast(t("workspace.toast.copyTextSuccessWithProfile", {
        count: Array.from(text).length.toLocaleString(locale),
        profile: t(`platformProfile.${copyProfile}`),
      }));
    } catch (e) {
      showToast(t("workspace.toast.copyTextFailed", { error: String(e) }));
    }
  }, [locale, settingsRow?.copy_profile, showToast, t]);

  // --- Commands ---

  // Cmd+P palette uses a fixed 7-section vocabulary. Every `cmds.push({ section })`
  // call below MUST use one of these exact strings — adding an 8th label fractures
  // the palette's mental model and reverts the Phase-15 cleanup. The labels are:
  //   이동 · 보기 · 노드 · 엔티티 · 프로젝트 · 내보내기 · 도움말
  // "AI" was the eighth; its only command was the companion toggle.
  // Hints should be either a keyboard shortcut (e.g. "Cmd+S", "ESC") or a brief
  // status note (e.g. "복원", "ESC로 종료"). Omit `hint` rather than putting noise.
  const commands: Command[] = useMemo(() => {
    if (!load) return [];
    const { prev, next } = leafNeighbors(load.tree, load.node.id);
    const allNodes = flatten(load.tree);
    const siblingsOfCurrent = allNodes.filter(
      (n) => (n.parent_id ?? null) === (load.node.parent_id ?? null),
    );
    const leafSiblings = siblingsOfCurrent.filter((n) => n.kind === "leaf");
    const nextSceneLabel = outlineNumberLabel(outlinePreset, "scene", leafSiblings.length + 1, t);
    const currentTreeNode = allNodes.find((n) => n.id === load.node.id) ?? ({ ...load.node, children: [] } as TreeNode);
    const parentContainer = currentTreeNode.parent_id
      ? allNodes.find((n) => n.id === currentTreeNode.parent_id && n.kind === "container")
      : undefined;
    const copyEpisodeTarget = parentContainer ?? currentTreeNode;
    const chapterReference = currentTreeNode.kind === "leaf" && parentContainer ? parentContainer : currentTreeNode;
    const chapterSiblings = allNodes.filter(
      (n) => (n.parent_id ?? null) === (chapterReference.parent_id ?? null) && n.kind === "container",
    );
    const nextChapterLabel = outlineNumberLabel(outlinePreset, "chapter", chapterSiblings.length + 1, t);
    const sectionNavigation = t("workspace.command.section.navigation");
    const sectionNode = t("workspace.command.section.node");
    const sectionView = t("workspace.command.section.view");
    const sectionProject = t("workspace.command.section.project");
    const sectionExport = t("workspace.command.section.export");
    const sectionHelp = t("workspace.command.section.help");
    const noTarget = t("workspace.command.none");

    const cmds: Command[] = [];
    cmds.push({
      id: "go-prev",
      section: sectionNavigation,
      label: t("workspace.command.prevScene"),
      hint: prev ? displayNodeLabel(language, prev.label) : noTarget,
      disabled: !prev,
      run: async () => { if (prev) await navigateToNode(prev); },
    });
    cmds.push({
      id: "go-next",
      section: sectionNavigation,
      label: t("workspace.command.nextScene"),
      hint: next ? displayNodeLabel(language, next.label) : noTarget,
      disabled: !next,
      run: async () => { if (next) await navigateToNode(next); },
    });
    cmds.push({
      id: "global-search",
      section: sectionNavigation,
      label: t("workspace.command.globalSearch"),
      hint: "Cmd+F",
      run: () => setSearchOpen(true),
    });
    for (const leaf of allNodes.filter((n) => n.kind === "leaf").slice(0, 20)) {
      const leafLabel = displayNodeLabel(language, leaf.label);
      cmds.push({
        id: `go-${leaf.id}`,
        section: sectionNavigation,
        label: t("workspace.command.goToScene", { label: leafLabel }),
        hint: leaf.title || undefined,
        disabled: leaf.id === load.node.id,
        run: async () => navigateToNode(leaf),
      });
    }

    cmds.push({
      id: "new-scene",
      section: sectionNode,
      label: t("workspace.command.newSceneBeside", { label: nextSceneLabel }),
      run: async () => { await handleCreateSceneFromOutline(currentTreeNode); },
    });
    cmds.push({
      id: "new-chapter",
      section: sectionNode,
      label: t("workspace.command.newChapterBeside", { label: nextChapterLabel }),
      run: async () => { await handleCreateChapterFromOutline(currentTreeNode); },
    });
    cmds.push({
      id: "mark-thread",
      section: sectionNode,
      label: t("workspace.markSceneAsThread"),
      run: async () => {
        const name = await promptDialog(t("workspace.prompt.storylineName"), load.node.title || load.node.label);
        if (name === null) return;
        const trimmed = name.trim();
        if (!trimmed) return;
        try {
          const t = await threadsApi.create({ project_id: load.project.id, name: trimmed, color: "#666" });
          // 곧바로 현재 씬에 바인딩된 첫 비트를 만들어두지 않으면, 사용자가
          // ThreadSheet 안에서 직접 "+ 새 비트 추가"로 만든 비트는 unbound라
          // 이 씬의 활성 Thread 패널에 표시되지 않는다. seed 책임을 시트에서
          // 명령으로 옮겨 이 함정을 제거한다.
          await beatsApi.create({ thread_id: t.id, node_id: load.node.id, label: "" });
          setThreadSheetId(t.id);
        } catch (e) {
          showToast(t("workspace.toast.storylineCreateFailed", { error: String(e) }));
        }
      },
    });
    cmds.push({
      id: "add-note",
      section: sectionNode,
      label: t("workspace.command.addMarginNote"),
      // Once the palette has given the keyboard back to the editor.
      run: () => { window.setTimeout(() => startNoteRef.current(), 50); },
    });
    cmds.push({
      id: "notes-list",
      section: sectionNode,
      label: t("workspace.command.notesList"),
      run: () => openSidePane("notes"),
    });
    cmds.push({
      id: "rename",
      section: sectionNode,
      label: t("workspace.command.renameNode"),
      run: () => { requestInlineRenameNode(currentTreeNode); },
    });
    cmds.push({
      id: "delete",
      section: sectionNode,
      label: t("workspace.delete"),
      run: async () => { await handleDeleteSceneFromOutline(currentTreeNode); },
    });
    cmds.push({
      id: "move-up",
      section: sectionNode,
      label: t("workspace.command.moveSceneUp"),
      run: async () => { await handleMoveSceneFromOutline(currentTreeNode, "up"); },
    });
    cmds.push({
      id: "move-down",
      section: sectionNode,
      label: t("workspace.command.moveSceneDown"),
      run: async () => { await handleMoveSceneFromOutline(currentTreeNode, "down"); },
    });
    cmds.push({
      id: "view-outline",
      section: sectionView,
      label: railCollapsed ? t("workspace.outlineExpand") : t("workspace.outlineCollapse"),
      run: () => setRailCollapsed((v) => !v),
    });
    cmds.push({
      id: "view-threads",
      section: sectionView,
      label: t("workspace.command.flowThreadView"),
      run: () => leaveTo(() => navigate(`/workspace/${load.project.id}/threads`)),
    });
    cmds.push({
      id: "version-restore",
      section: sectionProject,
      label: t("workspace.command.sceneVersions"),
      hint: t("workspace.command.sceneVersionsHint"),
      keywords: ["history", "rollback", "diff", "version", "restore", "히스토리", "버전", "복원", "비교"],
      run: () => openHistory(load.node.id),
    });
    cmds.push({
      id: "open-beside",
      section: sectionView,
      label: t("workspace.command.openBeside"),
      keywords: ["split", "reference", "compare", "side", "멀티", "분할", "나란히", "옆 창"],
      run: () => openSidePane("reference"),
    });
    cmds.push({
      id: "proposals-open",
      section: sectionProject,
      label: t("proposals.openInbox"),
      keywords: ["suggestions", "inbox", "propose", "제안함", "제안", "수락"],
      run: () => {
        setCanonOpen(false);
        setProposalInboxOpen(true);
      },
    });
    cmds.push({
      id: "forecast-open",
      section: sectionProject,
      label: t("workspace.command.openForecasts"),
      keywords: ["forecast", "branch", "갈래", "예측", "전개"],
      run: () => {
        setCanonOpen(false);
        setProposalInboxOpen(false);
        setForecastSheetOpen(true);
      },
    });
    cmds.push({
      id: "foreshadow-map",
      section: sectionProject,
      label: t("workspace.command.foreshadowMap"),
      keywords: ["foreshadow", "ledger", "promise", "복선", "떡밥", "원장", "회수"],
      run: () => setForeshadowOpen(true),
    });
    cmds.push({
      id: "relationship-graph",
      section: sectionProject,
      label: t("workspace.command.relationshipGraph"),
      keywords: ["relationship", "graph", "cast", "관계", "관계도", "인물", "상관도"],
      run: () => setRelationshipGraphOpen(true),
    });
    cmds.push({
      id: "organize-episode",
      section: sectionProject,
      label: t("workspace.command.organizeEpisode"),
      keywords: ["organize", "suggest", "extract", "정리", "제안", "추출", "인물", "복선"],
      run: () => { void organizeOpenEpisode(); },
    });
    cmds.push({
      id: "export-document",
      section: sectionExport,
      label: t("workspace.command.exportDocument"),
      keywords: ["export", "docx", "word", "txt", "markdown", "내보내기", "워드", "한글"],
      run: () => setExportOpen(true),
    });
    if (outlinePreset.id === "webnovel") {
      cmds.push({
        id: "copy-episode-text",
        section: sectionExport,
        label: t("workspace.command.copyEpisodeText"),
        run: async () => { await copyNodeText(copyEpisodeTarget); },
      });
    }
    cmds.push({
      id: "copy-scene-text",
      section: sectionExport,
      label: t("workspace.command.copySceneText"),
      run: async () => { await copyNodeText(currentTreeNode); },
    });
    if (publishAvailable) {
      // In the export section: publishing is one more way the text leaves
      // the app, and the palette's sections are fixed.
      cmds.push({
        id: "publish-episode",
        section: sectionExport,
        label: t("workspace.command.publishEpisode"),
        keywords: ["publish", "upload", "linetta works", "게시", "연재", "올리기", "公開"],
        run: () => { void openPublish(load.node.id); },
      });
    }
    if (vaultAvailable) {
      cmds.push({
        id: "vault-work",
        section: sectionExport,
        label: t("workspace.command.vault"),
        keywords: ["vault", "sync", "backup", "Linetta Works", "동기화", "올리기", "받기", "同期"],
        run: () => { void openVault(); },
      });
    }
    cmds.push({
      id: "go-settings",
      section: sectionProject,
      label: t("workspace.command.openSettings"),
      run: () => leaveTo(() => navigate("/settings")),
    });
    if (gitSyncAvailable) {
      cmds.push({
        id: "git-sync-now",
        section: sectionProject,
        label: t("workspace.command.syncNow"),
        run: async () => {
          try {
            const res = await gitSync.run();
            if (res.skipped) {
              showToast(t("workspace.toast.syncDisabled"));
              return;
            }
            if (res.error) {
              showToast(t("workspace.toast.syncError", { error: res.error }));
              return;
            }
            if (!res.committed) {
              showToast(t("workspace.toast.syncNoChanges", { count: res.files_written }));
              return;
            }
            if (res.pushed) {
              showToast(t("workspace.toast.syncPushed", { count: res.files_written }));
            } else {
              showToast(t("workspace.toast.syncCommittedPushFailed", { count: res.files_written }));
            }
          } catch (e) {
            showToast(t("workspace.toast.syncFailed", { error: String(e) }));
          }
        },
      });
    }
    cmds.push({
      id: "enter-zen",
      section: sectionView,
      label: t("workspace.command.openZen"),
      hint: t("workspace.command.exitEsc"),
      run: enterZen,
    });
    cmds.push({
      id: "toggle-reading",
      section: sectionView,
      label: t(reading ? "workspace.command.readingOff" : "workspace.command.readingOn"),
      hint: "Cmd+Shift+E",
      keywords: ["read", "edit", "view", "읽기", "편집", "보기", "閲覧", "編集"],
      run: toggleReading,
    });
    cmds.push({
      id: "toggle-focus",
      section: sectionView,
      label: focus ? t("workspace.command.toggleFocusOff") : t("workspace.command.toggleFocusOn"),
      run: () => setFocus((v) => !v),
    });
    cmds.push({
      id: "toggle-contextual-edit",
      section: sectionView,
      label: t("workspace.command.contextualEdit"),
      hint: "Cmd+Shift+F",
      run: toggleContextualEdit,
    });
    cmds.push({
      id: "toggle-canon",
      section: sectionProject,
      label: t("canon.title"),
      run: toggleCanon,
    });
    cmds.push({
      id: "toggle-fact-book",
      section: sectionProject,
      label: t("factBook.title"),
      run: toggleFactBook,
    });
    if (agentAvailable) {
      cmds.push({
        id: "toggle-agent",
        section: sectionView,
        label: t("workspace.command.agentPanel"),
        hint: "Cmd+J",
        run: toggleAgent,
      });
    }
    if (agentAvailable) {
      cmds.push({
        id: "illustration-new",
        section: sectionProject,
        label: t("workspace.command.illustrate"),
        keywords: ["illustration", "image", "draw", "삽화", "그림", "이미지", "挿絵"],
        run: () => setIllustrationDialog({ sourceNodeId: load.node.id }),
      });
      cmds.push({
        id: "illustration-gallery",
        section: sectionProject,
        label: t("workspace.command.illustrations"),
        keywords: ["illustration", "gallery", "삽화", "갤러리", "挿絵"],
        run: () => setGalleryOpen(true),
      });
    }
    cmds.push({
      id: "show-shortcuts",
      section: sectionHelp,
      label: t("workspace.command.shortcutHelp"),
      run: () => setShortcutsOpen(true),
    });
    return cmds;
  }, [load, navigateToNode, navigate, promptDialog, enterZen, reading, toggleReading, focus, railCollapsed, outlinePreset, handleCreateSceneFromOutline, handleCreateChapterFromOutline, requestInlineRenameNode, handleMoveSceneFromOutline, handleDeleteSceneFromOutline, copyNodeText, showToast, language, t, toggleFactBook, toggleContextualEdit, toggleCanon, gitSyncAvailable, toggleAgent, agentAvailable, publishAvailable, openPublish, vaultAvailable, openVault, organizeOpenEpisode, openHistory, openSidePane, leaveTo]);

  // Breadcrumb chain: ancestor container labels + the current scene label.
  const crumbChain = useMemo(() => {
    if (!load) return [] as string[];
    const byId = new Map(flatten(load.tree).map((n) => [n.id, n] as const));
    const chain: string[] = [];
    let cur: TreeNode | undefined = byId.get(load.node.id);
    while (cur) {
      chain.unshift(displayNodeLabel(language, cur.label));
      cur = cur.parent_id ? byId.get(cur.parent_id) : undefined;
    }
    return chain;
  }, [language, load]);

  // Scene-marker text shown above the editor title (uppercase mono path).
  const sceneMarker = useMemo(
    () => crumbChain.join(" · "),
    [crumbChain],
  );
  const isWebnovelProject = outlinePresetId === "webnovel";

  // What the palette finds beyond commands, which already lead to every scene,
  // once something is typed: records by name, then the sentences themselves.
  const findInWork = useCallback(async (query: string): Promise<Command[]> => {
    const current = loadRef.current;
    if (!current) return [];
    const needle = query.toLowerCase();
    const [records, hits] = await Promise.all([
      entitiesApi.search(current.project.id, query).catch(() => [] as Entity[]),
      searchApi.query(query, 30).catch(() => [] as SearchResult[]),
    ]);
    return [
      ...records.slice(0, 5).map((e): Command => ({
        id: `entity-${e.id}`,
        section: t("canon.title"),
        label: e.name,
        hint: e.role || undefined,
        icon: "record",
        run: () => setEntitySheetId(e.id),
      })),
      ...hits
        // A title that matched is a scene, and the commands above have it.
        .filter((hit) => hit.project_id === current.project.id && hit.preview.toLowerCase().includes(needle))
        .slice(0, 8).map((hit): Command => ({
        id: `text-${hit.node_id}`,
        section: t("workspace.find.manuscript"),
        label: hit.preview,
        hint: displayNodeLabel(language, hit.node_label),
        icon: "text",
        run: () => handleSearchSelect(hit),
      })),
    ];
  }, [handleSearchSelect, language, t]);
  const episodeCharTarget = load?.project.episode_char_target ?? 5000;
  const charCountBasis = charCountBasisOf(load?.project);
  const currentEpisodeCharCount = useMemo(() => {
    if (!load || !isWebnovelProject) return charCount;
    const current = flatten(load.tree).find((n) => n.id === load.node.id);
    const episode = findEpisodeNode(load.tree, load.node.id, outlinePreset);
    if (!current || !episode) return charCount;
    return Math.max(0, sumLeafChars(episode) - current.word_count + charCount);
  }, [charCount, isWebnovelProject, load, outlinePreset]);
  const episodeStock = useMemo(
    () => (load && isWebnovelProject ? countEpisodeStatus(load.tree) : null),
    [isWebnovelProject, load],
  );

  const tourSteps: OnboardingTourStep[] = [
    {
      target: "workspace-outline",
      title: t("onboarding.workspace.outline.title"),
      body: t("onboarding.workspace.outline.body"),
    },
    {
      target: "workspace-editor",
      title: t("onboarding.workspace.editor.title"),
      body: t("onboarding.workspace.editor.body"),
    },
    {
      target: "workspace-context-tool",
      title: t("onboarding.workspace.context.title"),
      body: t("onboarding.workspace.context.body"),
    },
    {
      target: "workspace-zen",
      title: t("onboarding.workspace.zen.title"),
      body: t("onboarding.workspace.zen.body"),
    },
    {
      target: "workspace-navigation",
      title: t("onboarding.workspace.navigation.title"),
      body: t("onboarding.workspace.navigation.body"),
    },
  ];

  const finishWorkspaceTour = useCallback(async () => {
    clearStoredPhase(WORKSPACE_PENDING_STORAGE_KEY);
    clearStoredPhase(MANUAL_PHASE_STORAGE_KEY);
    setSettingsRow((current) => current
      ? { ...current, onboarding_tour_seen_version: CURRENT_ONBOARDING_TOUR_VERSION }
      : current);
    setTourOpen(false);
    try {
      const next = await settingsApi.set({ onboarding_tour_seen_version: CURRENT_ONBOARDING_TOUR_VERSION });
      setSettingsRow(next);
    } catch (err) {
      showToast(t("workspace.toast.contextLoadFailed", { error: String(err) }));
    }
  }, [showToast, t]);

  useEffect(() => {
    const blocked = !load ||
      tourOpen ||
      contextualEditOpen ||
      entitySheetId !== null ||
      threadSheetId !== null ||
      sidePane !== null ||
      zenOpen ||
      paletteOpen ||
      searchOpen ||
      shortcutsOpen ||
      dialog !== null ||
      notePopover !== null;
    if (blocked || !settingsRow) return;
    const manual = readStoredPhase(MANUAL_PHASE_STORAGE_KEY);
    const pending = readStoredPhase(WORKSPACE_PENDING_STORAGE_KEY);
    if (manual === "workspace" || pending === "workspace" || shouldAutoStartOnboarding(settingsRow)) {
      setTourOpen(true);
    }
  }, [
    contextualEditOpen,
    dialog,
    entitySheetId,
    load,
    notePopover,
    paletteOpen,
    searchOpen,
    settingsRow,
    shortcutsOpen,
    threadSheetId,
    tourOpen,
    sidePane,
    zenOpen,
  ]);

  if (error) {
    return (
      <main className="shell">
        <p><Link to="/">← {t("settings.backToLibrary")}</Link></p>
        <p className="error">{error}</p>
      </main>
    );
  }
  const shownNote = notePopover && "noteId" in notePopover
    ? workNotes.find((n) => n.id === notePopover.noteId)
    : undefined;

  if (!load) {
    return (
      <main className="shell">
        <p className="hint">{t("common.loading")}</p>
      </main>
    );
  }

  const currentNodeLabel = displayNodeLabel(language, load.node.label);
  const currentSceneTitle = load.node.title || currentNodeLabel;
  const collapseRailOnTouch = () => {
    if (window.matchMedia(MOBILE_WORKSPACE_QUERY).matches || sizeClass === "ipad") setRailCollapsed(true);
  };
  const handleOutlineSelect = (n: TreeNode) => {
    navigateToNode(n);
    collapseRailOnTouch();
  };

  return (
    <WriterNotes key={load.project.id} projectId={load.project.id}>
    <main className="workspace">
      <header className="ws-top">
        <div className="ws-top-start">
          <Link
            to="/"
            className="ws-home"
            title={t("workspace.goHome")}
            aria-label={t("workspace.goHome")}
            onClick={(e) => {
              // This unmounts Workspace, so pending autosave must land first
              // (#104) — let flushPendingSave run before the route changes.
              e.preventDefault();
              void leaveTo(() => navigate("/"));
            }}
          >
            <BrandMark size={24} />
          </Link>
          <button
            type="button"
            className="ws-title"
            title={t("workspace.toggleOutline")}
            aria-expanded={!railCollapsed}
            onClick={() => setRailCollapsed((v) => !v)}
            data-testid="ws-outline-toggle"
          >
            <b>{load.project.title}</b>
            <ListTree size={17} aria-hidden="true" />
          </button>
        </div>
        <div className="ws-top-status">
          <b title={t(charCountBasisLabelKey(charCountBasis))}>
            {t("workspace.charCount", { count: currentEpisodeCharCount.toLocaleString(locale) })}
          </b>
          {isWebnovelProject && (
            <>
              <span className="ws-goal" aria-hidden="true">
                <span style={{ width: `${Math.min(100, (currentEpisodeCharCount / Math.max(1, episodeCharTarget)) * 100)}%` }} />
              </span>
              <span className="ws-goal-left">
                {currentEpisodeCharCount >= episodeCharTarget
                  ? t("workspace.goalReached")
                  : t("workspace.charsLeft", { count: (episodeCharTarget - currentEpisodeCharCount).toLocaleString(locale) })}
              </span>
            </>
          )}
          <SaveStatusPill status={saveStatus} />
        </div>
        <div className="ws-top-actions" data-tour="workspace-navigation">
          <button
            type="button"
            className="find-field"
            title={t("workspace.commandPaletteShortcut")}
            aria-label={t("workspace.findBar")}
            onClick={() => setPaletteOpen(true)}
          >
            <Search size={17} aria-hidden="true" /> <span>{t("workspace.findBar")}</span> <kbd>{MOD_KEY}K</kbd>
          </button>
          {mcpAvailable && <McpToggle projectId={load.project.id} projectTitle={load.project.title} />}
          {vaultState && (
            <button
              type="button"
              className="ws-tool icon-only ws-vault"
              title={t(vaultNeedsAttention(vaultState) ? "workspace.vaultNewVersion" : "workspace.vault")}
              aria-label={t(vaultNeedsAttention(vaultState) ? "workspace.vaultNewVersion" : "workspace.vault")}
              onClick={() => void openVault()}
              data-testid="workspace-vault"
            >
              <Cloud size={19} />
              {vaultNeedsAttention(vaultState) && <span className="ws-vault-dot" data-testid="workspace-vault-dot" />}
            </button>
          )}
          {/* Names what a press does, so the way back reads as plainly as the
              way in. */}
          <button
            type="button"
            className={`ws-tool icon-only${reading ? " is-active" : ""}`}
            title={t(reading ? "workspace.reading.editHint" : "workspace.reading.readHint")}
            aria-label={t(reading ? "workspace.reading.edit" : "workspace.reading.read")}
            onClick={toggleReading}
            data-testid="ws-tool-reading"
          >
            {reading ? <Pencil size={18} /> : <BookOpenText size={19} />}
          </button>
          <ViewPopover
            settings={settingsRow}
            onApply={applyViewSettings}
            typewriter={typewriter}
            onToggleTypewriter={() => setTypewriter((v) => !v)}
            focus={focus}
            onToggleFocus={() => setFocus((v) => !v)}
          />
          {sizeClass === "ipad" && (
            <button
              type="button"
              className="ws-tool icon-only ipad-shortcuts-toggle"
              aria-label={t("shortcuts.helpLabel")}
              onClick={() => setShortcutsOpen(true)}
            >
              <Keyboard size={19} />
            </button>
          )}
          <button
            type="button"
            className="ws-tool icon-only"
            onClick={enterZen}
            title={t("workspace.command.openZen")}
            aria-label={t("workspace.command.openZen")}
            data-tour="workspace-zen"
          >
            <Maximize2 size={18} />
          </button>
        </div>
      </header>

      <div className={`ws-body${railCollapsed ? " rail-collapsed" : ""}${
        (factBookOpen || contextualEditOpen || canonOpen || agentOpen || stylePanelOpen) ? " right-wide" : ""
      }${parked ? " side-parked" : ""}${sidePane && !parked && sizeClass === "desktop" ? ` side-split${rightPanel ? " with-right" : ""}` : ""}${
        !rightPanel && !contextShown && !sidePane ? " no-right" : ""}`}
        style={{ ...paneWidths.style, "--side-main": `${100 - sideShare * 100}fr`, "--side": `${sideShare * 100}fr` } as CSSProperties}
      >
        {!railCollapsed && (
          <button
            type="button"
            className="mobile-rail-backdrop"
            aria-label={t("workspace.outlineCollapse")}
            onClick={() => setRailCollapsed(true)}
          />
        )}
        <OutlinePanel
          tree={load.tree}
          currentId={load.node.id}
          collapsed={railCollapsed}
          onToggleCollapse={() => setRailCollapsed((v) => !v)}
          onSelect={handleOutlineSelect}
          onRename={handleRenameNode}
          renameRequest={outlineRenameRequest}
          onCreateScene={handleCreateSceneFromOutline}
          onCreatePart={handleCreatePartFromOutline}
          onCreateChapter={handleCreateChapterFromOutline}
          onCopyText={copyNodeText}
          onMoveNodeUp={(node) => handleMoveSceneFromOutline(node, "up")}
          onMoveNodeDown={(node) => handleMoveSceneFromOutline(node, "down")}
          onMoveNode={handleMoveNodeTo}
          onDeleteNode={handleDeleteSceneFromOutline}
          onSetStatus={handleSetNodeStatus}
          onSetFlashback={handleSetFlashback}
          onOpenBeside={(node) => { collapseRailOnTouch(); openBeside(node.id); }}
          onShowHistory={(node) => { collapseRailOnTouch(); void openHistory(node.id); }}
          onPublish={publishAvailable ? (node) => { void openPublish(node.id); } : undefined}
          publishStates={publishStates}
          representatives={representatives}
          onRepairOutline={handleRepairOutline}
          onUndoRepairOutline={handleUndoRepairOutline}
          canUndoRepair={Boolean(outlineUndoSnapshot)}
          outlinePresetId={outlinePresetId}
          episodeCharTarget={episodeCharTarget}
          episodeCharMin={load?.project.episode_char_min ?? 0}
          episodeCharMax={load?.project.episode_char_max ?? 0}
          onOutlinePresetChange={handleOutlinePresetChange}
          tourTarget="workspace-outline"
          onOpenForecasts={() => {
            setCanonOpen(false);
            setProposalInboxOpen(false);
            setForecastSheetOpen(true);
          }}
        />
        {/* Hidden by the stylesheet on the compact and iPad tiers. */}
        {!railCollapsed && (
          <PaneResizer
            side="rail"
            size={paneWidths.rail}
            label={t("workspace.resizeOutline")}
            title={t("workspace.resizeHint")}
          />
        )}
        {/* With only the side pane open there is no right column to size. */}
        {(rightPanel || contextShown) && (
          <PaneResizer
            // One handle per kind of panel, so a drag never carries over.
            key={paneWidths.right.pane}
            side="right"
            size={paneWidths.right}
            label={t("workspace.resizePanel")}
            title={t("workspace.resizeHint")}
          />
        )}
        <section
          ref={editorScrollRef}
          className={`ws-editor${focus && !reading ? " focus-mode" : ""}`}
          tabIndex={reading ? -1 : undefined}
          data-tour="workspace-editor"
        >
          <div className="editor-col">
            <button
              type="button"
              className="ribbon"
              title={t("workspace.lastPlace")}
              aria-label={t("workspace.lastPlace")}
              onClick={() => editorRef.current?.revealLastEdit()}
            />
            {conflictNodeId && (
              /* An agent rewrote the scene the writer is editing. Their
                 unsaved sentence outranks the agent's version, so nothing is
                 replaced until they say so. */
              <div className="mcp-conflict" role="status" data-testid="mcp-conflict">
                <span>
                  {conflictSource === "agent"
                    ? t("workspace.mcp.conflict.agentBody")
                    : t("workspace.mcp.conflict.body")}
                </span>
                <button
                  type="button"
                  className="btn ghost sm"
                  onClick={() => { void reloadSceneFromEngine(conflictNodeId); dismissConflict(); }}
                  data-testid="mcp-conflict-load"
                >
                  {t("workspace.mcp.conflict.load")}
                </button>
                <button type="button" className="btn ghost sm" onClick={dismissConflict}>
                  {t("workspace.mcp.conflict.keep")}
                </button>
              </div>
            )}
            {saveStatus.kind === "error" && (
              /* A save failed (autosave or manual) — kept as an inline status
                 next to the editor rather than a route-level error screen, so
                 the unsaved buffer and the editor stay right where the writer
                 can keep working or copy the text out (#105). */
              <div className="mcp-conflict" role="alert" data-testid="save-error-banner">
                <span className="sd">{saveStatus.message}</span>
              </div>
            )}
            <div className="scene-marker">
              <span>{sceneMarker}</span>
              {representatives.get(load.node.id) ? (
                <RepresentativeThumb illustrationId={representatives.get(load.node.id) ?? ""} className="is-scene" />
              ) : null}
              <span className="rule" />
            </div>
            <h1 className="scene-title">
              <InlineEditableText
                value={currentSceneTitle}
                ariaLabel={t("workspace.sceneName")}
                className="scene-title-input"
                wrap
                readOnly={reading}
                onCommit={handleSceneTitleCommit}
              />
            </h1>
            <TiptapEditor
              key={`${load.node.id}:${load.node.content_version ?? load.node.updated_at}`}
              ref={editorRef}
              positionKey={load.node.id}
              positionPaused={zenOpen}
              initialDoc={load.initialDoc}
              onChange={(doc) => {
                editRevisionRef.current += 1;
                keepOpeningText();
                debouncedSave(load.node.id, doc);
                idleDirtyRef.current = true;
                setEditorDirty(true);
                setAutoMentionScanKey((k) => k + 1);
                markActivity();
                markOrganizeActivity();
                throttledLastOpened();
              }}
              onCharCount={setCharCount}
              charCountBasis={charCountBasis}
              notes={sceneNotes}
              typewriter={typewriter && !reading}
              focus={focus && !reading}
              readOnly={reading}
              onManualSave={handleManualSave}
              extensions={sceneExtensions}
              contentErrorNotice={t("editor.contentUnreadable")}
              placeholder={t("editor.placeholder")}
              onReady={() => handleEditorReady(load.node.id)}
              onMentionDoubleClick={(id) => {
                setContextualEditOpen(false);
                setEntitySheetId(id);
              }}
              onSelectionContextMenu={openEditorSelectionMenu}
              selectionActions={selectionActions}
            />
            {selectionMenu && (
              <div
                role="menu"
                aria-label={t("workspace.selectionMenu.label")}
                className="editor-selection-menu"
                style={{ left: selectionMenu.x, top: selectionMenu.y }}
                onMouseDown={(e) => e.stopPropagation()}
                onClick={(e) => e.stopPropagation()}
              >
                <button type="button" role="menuitem" onClick={() => runSelectionNote(highlightPassage)}>
                  <Highlighter size={13} /> {t("notes.highlight")}
                </button>
                <button type="button" role="menuitem" onClick={() => runSelectionNote(startNote)}>
                  <StickyNote size={13} /> {t("notes.memo")}
                </button>
                <button type="button" role="menuitem" onClick={() => runSelectionFactCheck(selectionMenu)}>
                  <Search size={13} /> {t("workspace.selectionMenu.factCheck")}
                </button>
                {agentAvailable && selectionMenu.kind === "selection" ? (
                  <>
                    <button type="button" role="menuitem" onClick={() => runSelectionAskAgent(selectionMenu)}>
                      <Bot size={13} /> {t("workspace.selectionMenu.askAgent")}
                    </button>
                    <button type="button" role="menuitem" onClick={() => runSelectionIllustrate(selectionMenu)}>
                      <ImageIcon size={13} /> {t("workspace.selectionMenu.illustrate")}
                    </button>
                  </>
                ) : null}
              </div>
            )}
          </div>
          <div className="editor-foot">
            {isWebnovelProject ? (
              <>
                <span>
                  {t("workspace.episodeCharCount", {
                    count: currentEpisodeCharCount.toLocaleString(locale),
                    target: episodeCharTarget.toLocaleString(locale),
                  })}
                </span>
                <span>·</span>
                <span>{t(charCountBasisLabelKey(charCountBasis))}</span>
              </>
            ) : (
              <>
                <span>{t("workspace.charCount", { count: charCount.toLocaleString(locale) })}</span>
                <span>·</span>
                <span>{t(charCountBasisLabelKey(charCountBasis))}</span>
              </>
            )}
          </div>
        </section>
        {sidePane && (
          <SidePane
            view={sidePane}
            onViewChange={openSidePane}
            share={sideShare}
            onShareChange={changeSideShare}
            onClose={() => {
              setSidePane(null);
              focusEditor();
            }}
          >
            {sidePane === "reference" ? (
              <ReferenceView
                scenes={sceneChoices}
                nodeId={referenceNodeId}
                currentNodeId={load.node.id}
                savedAt={saveCompletedAt}
                flush={flushPendingSave}
                extensions={sceneExtensions}
                onSelect={setReferenceNodeId}
                onOpen={(id) => { void navigateToNode({ id } as NodeRow); }}
                onMentionDoubleClick={(id) => {
                  setContextualEditOpen(false);
                  setEntitySheetId(id);
                }}
              />
            ) : sidePane === "notes" ? (
              <NotesView
                notes={workNotes}
                scenes={sceneChoices}
                onOpen={(note) => {
                  // On a phone the pane lies over the manuscript.
                  if (sizeClass === "compact") setSidePane(null);
                  void revealPassage({ nodeId: note.node_id, paragraphFrom: note.paragraph, quote: note.quote, noteId: note.id });
                }}
                onResolve={(note, resolved) => {
                  setNoteResolved(note.id, resolved).catch(noteFailed).catch(() => {});
                }}
                onDelete={(note) => {
                  void (async () => {
                    // A highlight is one click to make again; words are not.
                    if (note.body && !(await confirmDialog(t("notes.confirmDelete")))) return;
                    await deleteNote(note.id).catch(noteFailed);
                  })().catch(() => {});
                }}
              />
            ) : (
              <HistoryView
                nodeId={load.node.id}
                versionsKey={`${load.node.content_version ?? 0}:${versionsKept}`}
                savedAt={saveCompletedAt}
                request={historyRequest}
                flush={flushPendingSave}
                confirm={confirmDialog}
                onReveal={(paragraph) => {
                  // On a phone the pane lies over the manuscript.
                  if (sizeClass === "compact") setSidePane(null);
                  applyReveal({ nodeId: load.node.id, paragraphFrom: paragraph });
                }}
                onRevert={async (comparison, change) => {
                  const editor = liveEditor()?.editor;
                  if (!editor || !editor.isEditable || !comparison.before_doc || loadRef.current?.node.id !== comparison.node_id) {
                    throw new Error(t("writer.stale"));
                  }
                  const current = editor.state.doc;
                  const original = editor.schema.nodeFromJSON(JSON.parse(comparison.before_doc));
                  const next = revertBlock(current, original, comparison.before, comparison.after, change);
                  if (!next) throw new Error(t("writer.stale"));
                  await snapshots.createManual(comparison.node_id, JSON.stringify(current.toJSON()));
                  if (editor !== liveEditor()?.editor || editor.state.doc !== current || loadRef.current?.node.id !== comparison.node_id) {
                    throw new Error(t("writer.stale"));
                  }
                  // Keep the transaction local so anchors outside the change
                  // map to the same content and the editor can undo it.
                  let from = 0;
                  let to = current.content.size;
                  let end = next.content.size;
                  for (let i = 0; i < current.childCount && current.maybeChild(i) === next.maybeChild(i); i++) {
                    from += current.child(i).nodeSize;
                  }
                  for (let i = 1; to > from && end > from; i++) {
                    const child = current.child(current.childCount - i);
                    if (child !== next.child(next.childCount - i)) break;
                    to -= child.nodeSize;
                    end -= child.nodeSize;
                  }
                  editor.view.dispatch(editor.state.tr.replaceWith(from, to, next.content.cut(from, end)));
                  await flushPendingSave();
                  setVersionsKept(n => n + 1);
                }}
                onRestored={(updatedNode) => {
                  folderBackup.touch();
                  debouncedSave.cancel(updatedNode.id);
                  sceneSaveQueue.seed(updatedNode.id, updatedNode.content_version ?? 0);
                  // The writer may have gone to another scene meanwhile; the
                  // restored one is read again when it is next opened.
                  if (loadRef.current?.node.id !== updatedNode.id) return;
                  const docStr = updatedNode.content_doc ?? `{"type":"doc","content":[{"type":"paragraph"}]}`;
                  setLoad((prev) => prev ? { ...prev, node: updatedNode, initialDoc: JSON.parse(docStr) } : prev);
                  setCharCount(updatedNode.word_count);
                  showToast(t("workspace.toast.versionRestored"));
                }}
              />
            )}
          </SidePane>
        )}
        {slot.factBookOpen && load ? (
          <FactBookPanel
            projectId={load.project.id}
            nodeId={load.node.id}
            selectedClaimRequest={factBookSelectedClaimRequest}
            highlightFactId={factBookHighlightId}
            onFindImpact={impactBusy ? undefined : findImpact}
            onImpactCheck={(text) => {
              setContextualSeed({ text, autoCheck: true });
              setFactBookOpen(false);
                        setEntitySheetId(null);
              setThreadSheetId(null);
                        setContextualEditOpen(true);
            }}
            onClose={() => {
              setFactBookOpen(false);
              setFactBookSelectedClaimRequest(null);
              setFactBookHighlightId(null);
              focusEditor();
            }}
            onChanged={() => {
              refreshTreeKeepNode(load.node.id);
            }}
          />
        ) : slot.contextualEditOpen && load ? (
          <ContextualEditPanel
            open={contextualEditOpen}
            projectId={load.project.id}
            currentNodeId={load.node.id}
            editorRef={editorRef}
            initialEntityId={contextualSeed?.entityId ?? null}
            initialText={contextualSeed?.text ?? null}
            autoCheckInitialText={Boolean(contextualSeed?.autoCheck)}
            onNavigateNode={(nodeId) => {
              void navigateToNode({ id: nodeId } as NodeRow);
            }}
            onBatchApplied={() => {
              void refreshTreeKeepNode(load.node.id);
              setSaveStatus({ kind: "saved", at: Date.now() });
            }}
            onClose={() => {
              setContextualEditOpen(false);
              setContextualSeed(null);
              focusEditor();
            }}
          />
        ) : slot.entitySheetId ? (
          <EntitySheet
            key={slot.entitySheetId}
            entityId={slot.entitySheetId}
            onDirtyChange={setPanelDirty}
            ai={worldAi}
            onOpenEntity={(entityId) => setEntitySheetId(entityId)}
            onClose={() => {
              setEntitySheetId(null);
              if (load) refreshMentioned(load.node.id);
              focusEditor();
            }}
            onSaved={() => {
              if (load) refreshMentioned(load.node.id);
            }}
            confirm={confirmDialog}
            onDeleted={() => {
              setEntitySheetId(null);
              setCanonRefreshKey((k) => k + 1);
              if (load) refreshMentioned(load.node.id);
            }}
            onContextChange={(entityId) => {
              setContextualSeed({ entityId });
              setEntitySheetId(null);
              setFactBookOpen(false);
                        setThreadSheetId(null);
                        setContextualEditOpen(true);
            }}
            onNavigate={(nodeId) => {
              setEntitySheetId(null);
              navigateToNode({ id: nodeId } as NodeRow);
            }}
            currentSceneId={load?.node.kind === "leaf" ? load.node.id : undefined}
            sceneLabel={(nodeId) => sceneLabels.get(nodeId)}
            onReveal={(nodeId, quote) => {
              setEntitySheetId(null);
              // No paragraph number is kept for a change: the quote is
              // looked for across the whole scene.
              if (quote) void revealPassage({ nodeId, paragraphFrom: 0, quote });
              else void navigateToNode({ id: nodeId } as NodeRow);
            }}
          />
        ) : slot.threadSheetId ? (
          <ThreadSheet
            threadId={slot.threadSheetId}
            onClose={() => {
              setThreadSheetId(null);
              focusEditor();
            }}
            onSaved={() => {
              /* PlotPanel self-reloads */
            }}
          />
        ) : slot.canonOpen && load ? (
          // Below the sheets on purpose: opening a record from the list hands
          // the slot to EntitySheet, and closing the sheet lands back here
          // instead of dumping the writer in the editor.
          <CanonPanel
            projectId={load.project.id}
            refreshKey={canonRefreshKey}
            nodeId={load.node.id}
            onOpenNode={(nodeId) => { void navigateToNode({ id: nodeId } as NodeRow); }}
            memory={canonMemory}
            ai={worldAi}
            onFindImpact={impactBusy ? undefined : findImpact}
            impactTarget={continuityFocusRequest == null ? undefined : impactTarget}
            impactBusy={impactBusy}
            autoReview={agentAvailable && settingsRow ? {
              settlement: Boolean(settingsRow.agent_settlement_enabled),
              review: Boolean(settingsRow.agent_episode_review_enabled),
              toolsOff: settingsRow.review_tools_enabled === false,
              onOpenSettings: () => void leaveTo(() => {
                rememberSettingsCategory("agent");
                navigate("/settings");
              }),
            } : undefined}
            onRebuildIndex={rebuildAppearanceIndex}
            onOpenEntity={(entityId) => setEntitySheetId(entityId)}
            onOpenFact={openFactFromContinuity}
            onRevealPassage={(target) => {
              if (panelsFloat) setCanonOpen(false);
              void revealPassage(target);
            }}
            onOpenForeshadowMap={() => setForeshadowOpen(true)}
            onOpenRelationshipGraph={() => setRelationshipGraphOpen(true)}
            continuityFocusRequest={continuityFocusRequest}
            onOpenProposals={() => {
              setCanonOpen(false);
              setProposalInboxOpen(true);
            }}
            onClose={() => {
              setCanonOpen(false);
              canonMemory.current = null;
              focusEditor();
            }}
          />
        ) : slot.proposalInboxOpen && load ? (
          <ProposalInbox
            projectId={load.project.id}
            onOpenNode={(nodeId) => { void navigateToNode({ id: nodeId } as NodeRow); }}
            onClose={() => {
              setProposalInboxOpen(false);
              focusEditor();
            }}
          />
        ) : slot.forecastSheetOpen && load ? (
          <ForecastSheet
            projectId={load.project.id}
            onOpenEntity={(entityId) => setEntitySheetId(entityId)}
            onOpenFact={openFactFromContinuity}
            onOpenNode={(nodeId) => { void navigateToNode({ id: nodeId } as NodeRow); }}
            onRequestOutlineReflection={requestAgentDraft}
            onClose={() => {
              setForecastSheetOpen(false);
              focusEditor();
            }}
          />
        ) : slot.agentOpen && agentAvailable && load ? (
          <AgentPanel
            projectId={load.project.id}
            nodeId={load.node.id}
            initialDraft={agentInitialDraft}
            selectionRequest={agentSelection}
            heldPassagesRef={agentPassagesRef}
            externalDraft={agentDraftRequest?.text}
            externalDraftNonce={agentDraftRequest?.nonce}
            onOpenProposals={() => setProposalInboxOpen(true)}
            onExternalDraftApplied={clearAgentDraftRequest}
            onOpenImageSettings={openImageSettings}
            onRevealPassage={(target) => { void revealPassage(target); }}
            sceneLabels={sceneLabels}
            onShowChanges={(nodeId, snapshotId) => { void openHistory(nodeId, snapshotId); }}
            onClose={() => {
              setAgentOpen(false);
              focusEditor();
            }}
          />
        ) : slot.stylePanelOpen && load ? (
          <StylePanel
            projectId={load.project.id}
            nodeId={load.node.id}
            onDirtyChange={setPanelDirty}
            onOpenNode={(nodeId) => { void navigateToNode({ id: nodeId } as NodeRow); }}
            onBeforeCheck={flushPendingSave}
            onOpenWriterStyle={() => void leaveTo(() => {
              rememberSettingsCategory("writing");
              navigate("/settings");
            })}
            onBack={() => setStylePanelOpen(false)}
            onClose={() => {
              setStylePanelOpen(false);
              showContext(false);
              focusEditor();
            }}
          />
        ) : contextShown ? (
          <ContextPanel
            project={load.project}
            node={load.node}
            charCount={charCount}
            todayChars={todayChars}
            episodeStock={episodeStock}
            statsRefreshKey={saveCompletedAt}
            typewriter={typewriter}
            onToggleTypewriter={() => setTypewriter((v) => !v)}
            saveStatus={saveStatus}
            mentionedEntities={mentioned}
            onMentionClick={(id) => setEntitySheetId(id)}
            onAutoMention={handleAutoMentionScene}
            autoMentionBusy={autoMentionBusy}
            autoMentionFound={autoMentionFound}
            onOpenThread={setThreadSheetId}
            onProjectTitleChange={handleProjectTitleCommit}
            onProjectChanged={handleProjectChanged}
            tourTarget="workspace-context"
            onOpenContinuity={() => openContinuityForScene()}
            onOpenStyle={() => setStylePanelOpen(true)}
            onOpenScene={(id) => void navigateToNode({ id } as NodeRow)}
            onClose={() => {
              showContext(false);
              focusEditor();
            }}
          />
        ) : null}
      </div>

      <nav className="ws-dock" aria-label={t("workspace.tools")}>
        <button
          type="button"
          className={`ws-tool${contextShown ? " is-active" : ""}`}
          onClick={toggleContext}
          title={t("onboarding.workspace.context.title")}
          aria-pressed={contextShown}
          data-testid="ws-tool-context"
          data-tour="workspace-context-tool"
        >
          <Bookmark size={20} /> <span className="ws-tool-label">{t("workspace.thisScene")}</span>
        </button>
        <button
          type="button"
          className={`ws-tool${canonOpen ? " is-active" : ""}`}
          onClick={toggleCanon}
          title={t("canon.title")}
          aria-pressed={canonOpen}
        >
          <Library size={20} /> <span className="ws-tool-label">{t("workspace.dock.canon")}</span>
        </button>
        <button
          type="button"
          className={`ws-tool${factBookOpen ? " is-active" : ""}`}
          onClick={toggleFactBook}
          title={t("factBook.title")}
          aria-pressed={factBookOpen}
        >
          <BookOpen size={20} /> <span className="ws-tool-label">{t("workspace.dock.facts")}</span>
        </button>
        {/* The agent panel shipped in 1.2.0 reachable only by Cmd/Ctrl+J and
            the command palette, and writers concluded the feature was gone. It
            sits with the other right-hand panels because it shares their slot,
            and is gated on agent_available like everything else about it. */}
        {agentAvailable && (
          <button
            type="button"
            className={`ws-tool${agentOpen ? " is-active" : ""}`}
            onClick={toggleAgent}
            title={t("workspace.command.agentPanel")}
            aria-pressed={agentOpen}
            data-testid="ws-tool-agent"
          >
            <Bot size={20} /> <span className="ws-tool-label">{t("agentPanel.title")}</span>
            {agentRunning ? (
              <span
                className="ws-tool-running"
                data-testid="ws-tool-agent-running"
                role="status"
                aria-label={t("agentPanel.runningBadge")}
                title={t("agentPanel.runningBadge")}
              />
            ) : null}
          </button>
        )}
        {agentAvailable && (
          <button
            type="button"
            className={`ws-tool${galleryOpen ? " is-active" : ""}`}
            onClick={() => setGalleryOpen(true)}
            title={t("workspace.command.illustrations")}
            data-testid="ws-tool-illustrations"
          >
            <ImageIcon size={20} /> <span className="ws-tool-label">{t("workspace.dock.illustrations")}</span>
            {openIllustrationRequests > 0 ? (
              <span
                className="ws-tool-badge"
                data-testid="ws-illustration-requests-badge"
                title={t("illustrationRequest.pendingBadge", { count: openIllustrationRequests })}
                aria-label={t("illustrationRequest.pendingBadge", { count: openIllustrationRequests })}
              >
                {openIllustrationRequests}
              </span>
            ) : null}
          </button>
        )}
        <button
          type="button"
          className={`ws-tool${sidePane === "notes" ? " is-active" : ""}`}
          onClick={() => toggleSidePane("notes")}
          title={t("sidePane.tab.notes")}
          aria-pressed={sidePane === "notes"}
          data-testid="ws-tool-notes"
        >
          <StickyNote size={20} /> <span className="ws-tool-label">{t("sidePane.tab.notes")}</span>
        </button>
        <button
          type="button"
          className={`ws-tool${sidePane && sidePane !== "notes" ? " is-active" : ""}`}
          onClick={() => (!parked && sidePane && sidePane !== "notes" ? setSidePane(null) : openSidePane("reference"))}
          title={t("sidePane.open")}
          aria-pressed={sidePane !== null && sidePane !== "notes"}
          data-testid="ws-tool-side-pane"
        >
          <Columns2 size={20} /> <span className="ws-tool-label">{t("workspace.dock.beside")}</span>
        </button>
        <button
          type="button"
          className={`ws-tool${contextualEditOpen ? " is-active" : ""}`}
          onClick={toggleContextualEdit}
          title={t("workspace.command.contextualEdit")}
          aria-pressed={contextualEditOpen}
        >
          <Replace size={20} /> <span className="ws-tool-label">{t("workspace.dock.contextual")}</span>
        </button>
      </nav>

      <CommandPalette
        open={paletteOpen}
        onClose={() => setPaletteOpen(false)}
        commands={commands}
        find={findInWork}
      />

      {foreshadowOpen && load ? (
        <ForeshadowMap
          projectId={load.project.id}
          nodeId={load.node.id}
          onClose={() => setForeshadowOpen(false)}
          onRevealPassage={(target) => { void revealPassage(target); }}
          onOpenNode={(id) => { void navigateToNode({ id } as NodeRow); }}
        />
      ) : null}

      {relationshipGraphOpen && load ? (
        <RelationshipGraph
          projectId={load.project.id}
          nodeId={load.node.id}
          onClose={() => setRelationshipGraphOpen(false)}
          onOpenEntity={(id) => setEntitySheetId(id)}
          onRevealPassage={(target) => { void revealPassage(target); }}
          onOpenNode={(id) => { void navigateToNode({ id } as NodeRow); }}
        />
      ) : null}

      {exportOpen && load ? (
        <ExportDialog
          projectId={load.project.id}
          scopes={exportScopes}
          onClose={() => setExportOpen(false)}
          onMessage={showToast}
        />
      ) : null}

      <SearchModal
        open={searchOpen}
        onClose={() => setSearchOpen(false)}
        onSelect={handleSearchSelect}
        projectId={load?.project.id}
        onReveal={(target) => { void revealPassage(target); }}
      />

      <MentionPicker state={mentionState} />

      {dialog && (
        <DialogModal
          dialog={dialog}
          onClose={() => {
            setDialog(null);
            focusEditor();
          }}
        />
      )}

      {zenOpen && (
        <ZenMode
          initialDoc={load.initialDoc}
          sceneId={load.node.id}
          initialSelection={savedSelectionRef.current}
          charCount={charCount}
          episodeCharCount={currentEpisodeCharCount}
          sceneLabel={currentNodeLabel}
          target={isWebnovelProject ? episodeCharTarget : 0}
          extensions={sceneExtensions}
          onChange={(doc) => {
            editRevisionRef.current += 1;
            keepOpeningText();
            debouncedSave(load.node.id, doc);
            idleDirtyRef.current = true;
            // ZEN previously never marked the buffer dirty, which let an MCP
            // change silently reload the scene out from under a writer typing
            // in ZEN (#106) — same contract as the normal-mode onChange.
            setEditorDirty(true);
            markActivity();
            markOrganizeActivity();
          }}
          onCharCount={setCharCount}
          charCountBasis={charCountBasis}
          onManualSave={handleManualSave}
          onMountEditor={(h) => { zenEditorRef.current = h; }}
          onExit={exitZen}
          reading={reading}
          notes={sceneNotes}
          onToggleReading={toggleReading}
        />
      )}

      {notePopover && "at" in notePopover && (
        <NotePopover
          key="new"
          isNew
          body=""
          rect={notePopover.at.rect}
          mode="edit"
          onClose={closeNotePopover}
          onSave={(body) => createNote({ node_id: notePopover.nodeId, body, ...notePopover.at.position }).catch(noteFailed)}
        />
      )}
      {shownNote && notePopover && "rect" in notePopover && (
        <NotePopover
          key={`${shownNote.id}:${notePopover.mode}`}
          body={shownNote.body}
          rect={notePopover.rect}
          mode={notePopover.mode}
          onClose={closeNotePopover}
          onSave={(body) => updateNote(shownNote.id, body).catch(noteFailed)}
          onDelete={() => deleteNote(shownNote.id).catch(noteFailed)}
          onResolve={() => setNoteResolved(shownNote.id, true).catch(noteFailed)}
        />
      )}

      <ShortcutsModal open={shortcutsOpen} onClose={() => setShortcutsOpen(false)} agentAvailable={agentAvailable} />
      {load && galleryOpen && (
        <IllustrationGallery
          projectId={load.project.id}
          refreshKey={galleryRefresh}
          onClose={() => setGalleryOpen(false)}
          onNew={() => setIllustrationDialog({ sourceNodeId: load.node.id })}
          onInsert={load.node.kind === "leaf" && !reading ? insertIllustration : undefined}
          targets={representativeTargets}
          nodeLabel={(id) => nodeLabels.get(id) ?? ""}
          onRepresentativesChanged={() => void refreshIllustrationState(load.project.id)}
          onOpenSettings={openImageSettings}
        />
      )}
      {load && illustrationDialog && (
        <IllustrationDialog
          projectId={load.project.id}
          sourceNodeId={illustrationDialog.sourceNodeId}
          initialScene={illustrationDialog.scene}
          onClose={() => setIllustrationDialog(null)}
          onSaved={() => setGalleryRefresh((n) => n + 1)}
          onInsert={load.node.kind === "leaf" && !reading ? insertIllustration : undefined}
          onOpenSettings={openImageSettings}
        />
      )}
      {load && publishTarget && (
        <PublishDialog
          open
          projectId={load.project.id}
          nodeId={publishTarget}
          charCountBasis={charCountBasis}
          episodeCharMin={load.project.episode_char_min ?? 0}
          episodeCharMax={load.project.episode_char_max ?? 0}
          onClose={closePublish}
          onOpenSettings={() => {
            setPublishTarget(null);
            void leaveTo(() => {
              rememberSettingsCategory("publish");
              navigate("/settings");
            });
          }}
          onChanged={setPublishStatus}
        />
      )}
      {load && (
        <WorkSyncBanner
          projectId={load.project.id}
          work={syncStatus?.works.find((work) => work.project_id === load.project.id)}
          flush={flushPendingSave}
          onReopen={() => window.location.replace(`/workspace/${load.project.id}`)}
          onOpenDialog={() => void openVault()}
        />
      )}
      {load && vaultOpen && (
        <VaultDialog
          projectId={load.project.id}
          onClose={() => setVaultOpen(false)}
          onOpenSettings={() => {
            setVaultOpen(false);
            void leaveTo(() => {
              rememberSettingsCategory("sync");
              navigate("/settings");
            });
          }}
          onStatus={setVaultState}
          // A full load, not a state update: every panel holds its own copy of
          // what the pull just replaced, and the open node may be gone. Nothing
          // is flushed, because anything still pending is the old text.
          onReopen={() => window.location.replace(`/workspace/${load.project.id}`)}
        />
      )}
      <OnboardingTour
        open={tourOpen}
        steps={tourSteps}
        onFinish={finishWorkspaceTour}
        onSkip={finishWorkspaceTour}
      />
    </main>
    </WriterNotes>
  );
}

function DialogModal({ dialog, onClose }: { dialog: DialogState; onClose: () => void }) {
  const { t } = useI18n();
  const [value, setValue] = useState(dialog.kind === "prompt" ? dialog.initial : "");
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (dialog.kind === "prompt") {
      setValue(dialog.initial);
      window.setTimeout(() => inputRef.current?.focus(), 0);
    }
  }, [dialog]);

  const handleConfirm = () => {
    if (dialog.kind === "prompt") dialog.resolve(value);
    else dialog.resolve(true);
    onClose();
  };

  const handleCancel = () => {
    if (dialog.kind === "prompt") dialog.resolve(null);
    else dialog.resolve(false);
    onClose();
  };

  return (
    <div className="dialog-backdrop" onClick={handleCancel}>
      <div className="dialog" onClick={(e) => e.stopPropagation()}>
        <p className="dialog-title">{dialog.title}</p>
        {dialog.kind === "prompt" && (
          <input
            ref={inputRef}
            className="dialog-input"
            value={value}
            onChange={(e) => setValue(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                handleConfirm();
              } else if (e.key === "Escape") {
                e.preventDefault();
                handleCancel();
              }
            }}
          />
        )}
        <div className="dialog-actions">
          <button type="button" onClick={handleCancel}>{t("common.cancel")}</button>
          <button type="button" className="primary" onClick={handleConfirm}>{t("common.confirm")}</button>
        </div>
      </div>
    </div>
  );
}
