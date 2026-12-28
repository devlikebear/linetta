import { useEffect, useState, type MouseEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import {
  nodes as nodesApi,
  projects as projectsApi,
  imports as importsApi,
  settings as settingsApi,
  diagnostics as diagnosticsApi,
  backupApi,
  folderSyncNow,
  openPath,
  proposals as proposalsApi,
  providers as providersApi,
  agent as agentApi,
} from "../lib/rpc";
import type {
  DiagnosticsSnapshot,
  ExtractionEstimate,
  ImportPreviewResult,
  NewProjectInput,
  Project,
  ProviderStatus,
  SearchResult,
  Settings as SettingsRow,
} from "../lib/types";
import { isProviderReady, nameKeyFor } from "../lib/providers";
import { NewProjectModal } from "../components/NewProjectModal";
import { ImportPreviewModal } from "../components/ImportPreviewModal";
import { ImportFillDialog } from "../components/ImportFillDialog";
import { ExportDialog } from "../components/ExportDialog";
import { SearchModal } from "../components/SearchModal";
import { SyncStatusNotice } from "../components/SyncStatusNotice";
import { VaultNotice } from "../components/VaultNotice";
import { pickAndReadMarkdown } from "../lib/importLoad";
import { Archive, Download, FolderOpen, MoreHorizontal, Settings, Plus, Search, Trash2, Upload } from "../lib/icons";
import { BookCover, openFromCover } from "../components/BookCover";
import { BrandMark } from "../components/BrandMark";
import { lastSentence } from "../lib/lastSentence";
import { useToast } from "../components/ToastProvider";
import { displayNodeLabel, formatWordCount, lengthLabel, localeForLanguage, useI18n } from "../lib/i18n";
import { OnboardingTour, type OnboardingTourStep } from "../components/onboarding/OnboardingTour";
import {
  CURRENT_ONBOARDING_TOUR_VERSION,
  MANUAL_PHASE_STORAGE_KEY,
  WORKSPACE_PENDING_STORAGE_KEY,
  clearStoredPhase,
  readStoredPhase,
  shouldAutoStartOnboarding,
  storePhase,
} from "../components/onboarding/onboardingState";

const RECENT_LIMIT = 8;

/** Where the writer stopped in the work they opened last. */
interface LastPlace {
  projectId: string;
  sentence: string;
  label: string;
  at: number;
}

interface PendingImport {
  fileName: string;
  content: string;
  preview: ImportPreviewResult;
}

export function Library() {
  const { language, t } = useI18n();
  const [recent, setRecent] = useState<Project[]>([]);
  const [modalOpen, setModalOpen] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [importing, setImporting] = useState(false);
  const [pending, setPending] = useState<PendingImport | null>(null);
  const [menuOpen, setMenuOpen] = useState(false);
  const [settingsRow, setSettingsRow] = useState<SettingsRow | null>(null);
  const [diagnostics, setDiagnostics] = useState<DiagnosticsSnapshot | null>(null);
  // iOS keeps the library in the app's private container: nothing can open
  // those folders, so the menu leaves them out. Until diagnostics answers, a
  // desktop keeps its usual menu.
  const foldersAvailable = diagnostics?.folders_available ?? true;
  const [safetyOpen, setSafetyOpen] = useState(false);
  const [diagnosticsOpen, setDiagnosticsOpen] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const [tourOpen, setTourOpen] = useState(false);
  const [projectMenuOpenId, setProjectMenuOpenId] = useState<string | null>(null);
  // The work whose export dialog is open (#383). From the library only the
  // whole work can be picked; a part of it is exported from the workspace.
  const [exportingProject, setExportingProject] = useState<Project | null>(null);
  const [providerRows, setProviderRows] = useState<ProviderStatus[]>([]);
  // The project a Markdown import just created, while the "Story World
  // 채우기" dialog decides whether to send the writer straight to
  // Workspace or to the agent panel with the extraction prompt queued
  // (story-assist 3.D.3). Null means the dialog is closed.
  const [importFillProjectId, setImportFillProjectId] = useState<string | null>(null);
  const [importFillEstimate, setImportFillEstimate] = useState<ExtractionEstimate | null>(null);
  const navigate = useNavigate();
  const { showToast } = useToast();

  const refresh = async () => {
    setLoading(true);
    setError(null);
    try {
      const all = await projectsApi.list({ limit: RECENT_LIMIT });
      setRecent(all);
      if (all.length === 0) setModalOpen(true);
    } catch (err) {
      setError(String(err));
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    refresh();
  }, []);

  useEffect(() => {
    let cancelled = false;
    Promise.all([settingsApi.get(), diagnosticsApi.get()])
      .then(([s, d]) => {
        if (cancelled) return;
        setSettingsRow(s);
        setDiagnostics(d);
        setSafetyOpen(!s.safety_checklist_dismissed);
      })
      .catch((err) => {
        if (!cancelled) showToast(t("library.toast.appStateFailed", { error: String(err) }));
      });
    return () => { cancelled = true; };
  }, [showToast, t]);

  // Whether to offer "Story World 채우기" after an import depends on a
  // provider actually being connected — an agent with nowhere to run
  // cannot read the manuscript, so the dialog would just be a dead end
  // (story-assist 3.D.3).
  useEffect(() => {
    let cancelled = false;
    providersApi
      .list()
      .then((rows) => {
        if (!cancelled) setProviderRows(rows);
      })
      .catch(() => {
        /* no providers configured yet is a normal state, not a failure */
      });
    return () => { cancelled = true; };
  }, []);

  useEffect(() => {
    if (!importFillProjectId) {
      setImportFillEstimate(null);
      return;
    }
    let cancelled = false;
    proposalsApi
      .extractionEstimate(importFillProjectId)
      .then((est) => {
        if (!cancelled) setImportFillEstimate(est);
      })
      .catch(() => {
        /* the dialog shows a loading state and nothing worse */
      });
    return () => { cancelled = true; };
  }, [importFillProjectId]);

  // The last work's last sentence, which opens the shelf. Without it the hero
  // falls back to the work's title.
  const current = recent[0];
  const currentNodeId = current?.last_opened_node_id;
  const [lastPlace, setLastPlace] = useState<LastPlace | null>(null);
  useEffect(() => {
    if (!current || !currentNodeId) {
      setLastPlace(null);
      return;
    }
    let cancelled = false;
    const read = async () => {
      const node = await nodesApi.get(currentNodeId);
      if (cancelled) return;
      setLastPlace({
        projectId: current.id,
        sentence: lastSentence(node.content_doc),
        label: [displayNodeLabel(language, node.label), node.title].filter(Boolean).join(" "),
        at: node.updated_at,
      });
    };
    read().catch(() => {
      if (!cancelled) setLastPlace(null);
    });
    return () => { cancelled = true; };
  }, [current, currentNodeId, language]);

  const openProject = (event: MouseEvent, id: string) => {
    const from = event.currentTarget.querySelector(".cover") ?? document.querySelector(".lib-hero .cover");
    openFromCover(from, id);
    navigate(`/workspace/${id}`);
  };

  const handleCreate = async (input: NewProjectInput) => {
    const created = await projectsApi.create(input);
    setModalOpen(false);
    navigate(`/workspace/${created.id}`);
  };

  const handleImport = async () => {
    setImporting(true);
    try {
      const picked = await pickAndReadMarkdown();
      if (!picked) return;
      const preview = await importsApi.preview(picked.fileName, picked.content);
      setPending({ fileName: picked.fileName, content: picked.content, preview });
    } catch (err) {
      showToast(t("library.toast.importFailed", { error: String(err) }));
    } finally {
      setImporting(false);
    }
  };

  const handleMenuImport = async () => {
    setMenuOpen(false);
    await handleImport();
  };

  const confirmImport = async () => {
    if (!pending) return;
    setImporting(true);
    try {
      const res = await importsApi.markdown(pending.fileName, pending.content);
      const total = res.container_count + res.leaf_count;
      let msg = t("library.toast.importComplete", {
        containers: res.container_count,
        scenes: res.leaf_count,
      });
      if (total === 0) msg = t("library.toast.importEmpty");
      if (res.warnings.length > 0) {
        msg += ` · ${t("library.toast.importWarnings", { count: res.warnings.length })}`;
      }
      showToast(msg);
      setPending(null);
      const activeProvider = providerRows.find((row) => row.active);
      if (total > 0 && isProviderReady(activeProvider)) {
        setImportFillProjectId(res.project_id);
      } else {
        navigate(`/workspace/${res.project_id}`);
      }
    } catch (err) {
      showToast(t("library.toast.importFailed", { error: String(err) }));
    } finally {
      setImporting(false);
    }
  };

  const activeProvider = providerRows.find((row) => row.active);

  const closeImportFill = () => {
    if (!importFillProjectId) return;
    navigate(`/workspace/${importFillProjectId}`);
    setImportFillProjectId(null);
  };

  const startImportFill = async () => {
    if (!importFillProjectId) return;
    const projectId = importFillProjectId;
    setImportFillProjectId(null);
    // The same sentence as the panel's chip and the fill_story_world slash
    // command (#133). Without it (the Review tools switched off) the writer
    // still lands on the work, with nothing queued.
    const prompt = await agentApi
      .prompts()
      .then((res) => res.prompts?.find((p) => p.name === "fill_story_world")?.text)
      .catch(() => undefined);
    if (prompt) {
      navigate(`/workspace/${projectId}`, { state: { fillStoryWorldPrompt: prompt } });
    } else {
      navigate(`/workspace/${projectId}`);
    }
  };

  const [backingUp, setBackingUp] = useState(false);
  const backupToFolder = async () => {
    setBackingUp(true);
    try {
      const result = await folderSyncNow();
      showToast(result.error || (result.skipped ? t("writer.setup") : t("writer.saved", { count: result.files_copied })));
    } catch (e) {
      showToast(String(e));
    } finally {
      setBackingUp(false);
    }
  };

  const openBackupFolder = async () => {
    setMenuOpen(false);
    setProjectMenuOpenId(null);
    try {
      const current = settingsRow ?? await settingsApi.get();
      await openPath(current.backup_dir);
    } catch (err) {
      showToast(t("library.toast.openBackupFailed", { error: String(err) }));
    }
  };

  const createRecoveryBackup = async () => {
    setMenuOpen(false);
    try {
      await backupApi.createRecovery();
      showToast(t("library.toast.recoveryBackupComplete"));
    } catch (err) {
      showToast(t("library.toast.recoveryBackupFailed", { error: String(err) }));
    }
  };

  const openDataFolder = async () => {
    setMenuOpen(false);
    setProjectMenuOpenId(null);
    try {
      const current = diagnostics ?? await diagnosticsApi.get();
      setDiagnostics(current);
      await openPath(current.home);
    } catch (err) {
      showToast(t("library.toast.openDataFailed", { error: String(err) }));
    }
  };

  const openDiagnostics = async () => {
    setMenuOpen(false);
    setProjectMenuOpenId(null);
    try {
      const current = diagnostics ?? await diagnosticsApi.get();
      setDiagnostics(current);
      setDiagnosticsOpen(true);
    } catch (err) {
      showToast(t("library.toast.diagnosticsFailed", { error: String(err) }));
    }
  };

  const dismissSafety = async () => {
    try {
      const next = await settingsApi.set({ safety_checklist_dismissed: true });
      setSettingsRow(next);
      setSafetyOpen(false);
    } catch (err) {
      showToast(t("library.toast.safetySaveFailed", { error: String(err) }));
    }
  };

  const handleSearchSelect = (result: SearchResult) => {
    navigate(`/workspace/${result.project_id}`, { state: { jumpToNodeId: result.node_id } });
  };

  const toggleProjectMenu = (event: MouseEvent, projectId: string) => {
    event.preventDefault();
    event.stopPropagation();
    setMenuOpen(false);
    setProjectMenuOpenId((current) => current === projectId ? null : projectId);
  };

  const openProjectContextMenu = (event: MouseEvent, projectId: string) => {
    event.preventDefault();
    event.stopPropagation();
    setMenuOpen(false);
    setProjectMenuOpenId(projectId);
  };

  const handleProjectExport = (p: Project) => {
    setProjectMenuOpenId(null);
    setExportingProject(p);
  };

  const handleProjectArchive = async (p: Project) => {
    setProjectMenuOpenId(null);
    try {
      await projectsApi.archive(p.id);
      showToast(t("library.toast.projectArchiveSuccess"));
      await refresh();
    } catch (err) {
      showToast(t("library.toast.projectArchiveFailed", { error: String(err) }));
    }
  };

  const handleProjectDelete = async (p: Project) => {
    setProjectMenuOpenId(null);
    const ok = window.confirm(t("library.confirm.deleteProject", { title: p.title }));
    if (!ok) return;
    try {
      await projectsApi.delete(p.id);
      showToast(t("library.toast.projectDeleteSuccess"));
      await refresh();
    } catch (err) {
      showToast(t("library.toast.projectDeleteFailed", { error: String(err) }));
    }
  };

  const tourSteps: OnboardingTourStep[] = [
    {
      target: "library-brand",
      title: t("onboarding.library.brand.title"),
      body: t("onboarding.library.brand.body"),
    },
    {
      target: "library-new",
      title: t("onboarding.library.new.title"),
      body: t("onboarding.library.new.body"),
    },
    {
      target: "library-import",
      title: t("onboarding.library.import.title"),
      body: t("onboarding.library.import.body"),
    },
    {
      target: "library-search",
      title: t("onboarding.library.search.title"),
      body: t("onboarding.library.search.body"),
    },
    {
      target: "library-settings",
      title: t("onboarding.library.settings.title"),
      // Name only what this build's Settings has: iOS has the AI connection
      // but no GitHub sync.
      body: t(
        !(diagnostics?.agent_available ?? true)
          ? "onboarding.library.settings.bodyLocal"
          : (diagnostics?.git_sync_available ?? true)
            ? "onboarding.library.settings.body"
            : "onboarding.library.settings.bodyNoSync",
      ),
    },
  ];

  const finishLibraryTour = () => {
    storePhase(WORKSPACE_PENDING_STORAGE_KEY, "workspace");
    clearStoredPhase(MANUAL_PHASE_STORAGE_KEY);
    setTourOpen(false);
  };

  const skipLibraryTour = async () => {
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
      showToast(t("library.toast.appStateFailed", { error: String(err) }));
    }
  };

  useEffect(() => {
    const blocked = loading || modalOpen || safetyOpen || pending !== null || diagnosticsOpen || searchOpen || tourOpen;
    if (blocked || !settingsRow) return;
    if (readStoredPhase(WORKSPACE_PENDING_STORAGE_KEY) === "workspace") return;
    if (readStoredPhase(MANUAL_PHASE_STORAGE_KEY) === "library") {
      setTourOpen(true);
      return;
    }
    if (shouldAutoStartOnboarding(settingsRow)) {
      setTourOpen(true);
    }
  }, [diagnosticsOpen, loading, modalOpen, pending, safetyOpen, searchOpen, settingsRow, tourOpen]);

  return (
    <main className="library library-home fade-in">
      <header className="lib-top">
        <nav className="lib-nav">
          <BrandMark size={32} />
          <span className="lib-nav-item is-on" aria-current="page">{t("library.home")}</span>
          <Link to="/library/all?tab=archived" className="lib-nav-item">{t("library.archiveBox")}</Link>
          <Link to="/works" className="lib-nav-item" aria-label={t("library.works")} title={t("library.works")} data-testid="library-works">Linetta Works</Link>
        </nav>
        <div className="lib-top-actions">
          {foldersAvailable && <button type="button" className="btn ghost sm folder-backup" aria-label={t("writer.backup")} title={t("writer.backup")} disabled={backingUp}
            onClick={() => void backupToFolder()}><FolderOpen size={16} /> <span>{t("writer.backup")}</span></button>}
          <button className="find-field" aria-label={t("library.menu.search")} onClick={() => setSearchOpen(true)} data-tour="library-search">
            <Search size={17} /> <span>{t("library.find")}</span> <kbd className="lib-search-kbd">⌘F</kbd>
          </button>
          <Link to="/settings" className="lib-icon-btn" aria-label={t("library.menu.settings")} title={t("library.menu.settings")} data-tour="library-settings">
            <Settings size={18} />
          </Link>
          <div className="lib-menu-anchor">
          <button
            className="lib-icon-btn"
            aria-label={t("library.menu.label")}
            aria-expanded={menuOpen}
            onClick={() => setMenuOpen((open) => !open)}
          >
            <MoreHorizontal size={18} />
          </button>
          {menuOpen && (
            <div className="lib-menu" role="menu" onMouseLeave={() => setMenuOpen(false)}>
              {foldersAvailable && (
                <>
                  <button type="button" role="menuitem" onClick={openDataFolder}>
                    {t("library.menu.dataFolder")}
                  </button>
                  <button type="button" role="menuitem" onClick={openBackupFolder}>
                    {t("library.menu.backupFolder")}
                  </button>
                </>
              )}
              <button type="button" role="menuitem" onClick={createRecoveryBackup}>
                {t("library.menu.createRecoveryBackup")}
              </button>
              <button type="button" role="menuitem" onClick={handleMenuImport}>
                {t("library.menu.importMarkdown")}
              </button>
              <button type="button" role="menuitem" onClick={() => { setMenuOpen(false); setSearchOpen(true); }}>
                {t("library.menu.search")}
              </button>
              <button type="button" role="menuitem" onClick={() => { setMenuOpen(false); navigate("/settings"); }}>
                {t("library.menu.settings")}
              </button>
              <button type="button" role="menuitem" onClick={openDiagnostics}>
                {t("library.menu.diagnostics")}
              </button>
            </div>
          )}
          </div>
        </div>
      </header>

      <section className="lib-hero" data-tour="library-brand">
        {current ? (
          <>
            <div className="lib-hero-text">
              <button type="button" className="lib-last" onClick={(event) => openProject(event, current.id)}>
                {lastPlace?.projectId === current.id && lastPlace.sentence ? lastPlace.sentence : current.title}
                <span className="lib-caret" aria-hidden="true" />
              </button>
              <div className="lib-hero-actions">
                <button type="button" className="btn primary lib-continue" onClick={(event) => openProject(event, current.id)}>
                  {t("library.continue")}
                </button>
                <span className="lib-hero-place">
                  {lastPlace?.projectId === current.id ? (
                    <>
                      <span>{current.title}</span> <span>{lastPlace.label}</span>{" "}
                      <span>
                        {new Date(lastPlace.at).toLocaleString(localeForLanguage(language), {
                          month: "long", day: "numeric", hour: "numeric", minute: "2-digit",
                        })}
                      </span>
                    </>
                  ) : null}
                </span>
              </div>
            </div>
            <button type="button" className="lib-hero-cover" tabIndex={-1} aria-hidden="true" onClick={(event) => openProject(event, current.id)}>
              <BookCover id={current.id} title={current.title} />
            </button>
          </>
        ) : (
          <div className="lib-hero-text">
            <h1 className="lib-last">Linetta<span className="lib-caret" aria-hidden="true" /></h1>
            <p className="lib-tagline">{t("library.tagline")}</p>
          </div>
        )}
      </section>

      <section className="lib-shelf" aria-label={t("library.recentProjects")}>
        <VaultNotice available={diagnostics?.vault_available ?? false} />
        {diagnostics?.vault_available && <SyncStatusNotice available />}
        <div className="lib-shelf-head">
          <div className="lib-shelf-links">
            <button className="btn ghost sm" onClick={() => setModalOpen(true)} data-tour="library-new">
              <Plus size={16} /> {t("library.newProject")}
            </button>
            <button
              className="btn ghost sm"
              onClick={handleImport}
              disabled={importing || pending !== null}
              data-tour="library-import"
            >
              <Upload size={15} /> {importing ? t("library.importing") : t("library.menu.importMarkdown")}
            </button>
          </div>
          <Link to="/library/all" className="lib-shelf-all">{t("library.allProjects")}</Link>
        </div>
        {loading ? (
          <p className="hint">{t("common.loading")}</p>
        ) : error ? (
          <p className="error">{error}</p>
        ) : (
          <div className="lib-books">
            {recent.map((p) => (
              <div
                key={p.id}
                className="book-wrap"
                onContextMenu={(event) => openProjectContextMenu(event, p.id)}
              >
                <button className="book" onClick={(event) => openProject(event, p.id)}>
                  <BookCover id={p.id} title={p.title} />{" "}
                  <span className="book-caption">
                    <span>{lengthLabel(language, p.length_target)}</span>{" "}
                    <span>{formatWordCount(language, p.word_count)}</span>
                  </span>
                </button>
                <button
                  type="button"
                  className="book-action"
                  aria-label={t("library.projectActionsLabel", { title: p.title })}
                  aria-expanded={projectMenuOpenId === p.id}
                  aria-haspopup="menu"
                  onClick={(event) => toggleProjectMenu(event, p.id)}
                >
                  <MoreHorizontal size={16} />
                </button>
                {projectMenuOpenId === p.id && (
                  <div className="lib-menu book-menu" role="menu">
                    <button type="button" role="menuitem" onClick={() => handleProjectExport(p)}>
                      <Download size={15} /> <span>{t("library.projectExport")}</span>
                    </button>
                    {foldersAvailable && (
                      <button type="button" role="menuitem" onClick={openBackupFolder}>
                        <FolderOpen size={15} /> <span>{t("library.menu.backupFolder")}</span>
                      </button>
                    )}
                    <button type="button" role="menuitem" onClick={() => handleProjectArchive(p)}>
                      <Archive size={15} /> <span>{t("library.archive")}</span>
                    </button>
                    <button type="button" role="menuitem" className="danger" onClick={() => handleProjectDelete(p)}>
                      <Trash2 size={15} /> <span>{t("library.deleteProject")}</span>
                    </button>
                  </div>
                )}
              </div>
            ))}
          </div>
        )}
      </section>

      <NewProjectModal
        open={modalOpen}
        onClose={() => setModalOpen(false)}
        onSubmit={handleCreate}
      />

      <SearchModal
        open={searchOpen}
        onClose={() => setSearchOpen(false)}
        onSelect={handleSearchSelect}
      />

      {pending && (
        <ImportPreviewModal
          preview={pending.preview}
          fileName={pending.fileName}
          busy={importing}
          onConfirm={confirmImport}
          onCancel={() => setPending(null)}
        />
      )}

      {exportingProject && (
        <ExportDialog
          projectId={exportingProject.id}
          scopes={[{ label: t("exportDialog.scope.work") }]}
          onClose={() => setExportingProject(null)}
          onMessage={showToast}
        />
      )}

      {importFillProjectId && (
        <ImportFillDialog
          estimate={importFillEstimate}
          providerNameKey={activeProvider ? nameKeyFor(activeProvider.id) : undefined}
          model={activeProvider?.model}
          onStart={() => void startImportFill()}
          onLater={closeImportFill}
        />
      )}

      {safetyOpen && !modalOpen && (() => {
        // Mobile builds have no Git sync and keep everything in the app's
        // sandbox, where a container path tells the writer nothing.
        const onDeviceOnly = diagnostics?.git_sync_available === false;
        return (
        <div className="modal-backdrop" role="dialog" aria-modal="true">
          <div className="modal safety-modal">
            <h2>{t("library.safety.title")}</h2>
            <ul className="safety-list">
              <li>
                <span>{t("library.safety.data")}</span>
                {onDeviceOnly
                  ? <strong>{t("library.safety.onDevice")}</strong>
                  : <code>{diagnostics?.home ?? t("library.safety.checking")}</code>}
              </li>
              <li>
                <span>{t("library.safety.backup")}</span>
                {onDeviceOnly
                  ? <strong>{t("library.safety.onDeviceBackup")}</strong>
                  : <code>{settingsRow?.backup_dir ?? t("library.safety.checking")}</code>}
              </li>
              {!onDeviceOnly && (
                <li>
                  <span>{t("library.safety.gitSync")}</span>
                  <strong>{settingsRow?.git_sync_dir ? t("library.safety.configured") : t("library.safety.disabled")}</strong>
                </li>
              )}
            </ul>
            <div className="modal-actions">
              {!onDeviceOnly && (
                <button type="button" onClick={() => navigate("/settings")}>{t("library.safety.gitSettings")}</button>
              )}
              <button type="button" onClick={dismissSafety}>{t("library.safety.dismiss")}</button>
            </div>
          </div>
        </div>
        );
      })()}

      {diagnosticsOpen && diagnostics && (
        <div className="modal-backdrop" role="dialog" aria-modal="true">
          <div className="modal diagnostics-modal">
            <h2>{t("library.diagnostics.title")}</h2>
            <pre>{JSON.stringify(diagnostics, null, 2)}</pre>
            <div className="modal-actions">
              <button type="button" onClick={() => setDiagnosticsOpen(false)}>{t("common.close")}</button>
            </div>
          </div>
        </div>
      )}

      <OnboardingTour
        open={tourOpen}
        steps={tourSteps}
        onFinish={finishLibraryTour}
        onSkip={skipLibraryTour}
      />
    </main>
  );
}
