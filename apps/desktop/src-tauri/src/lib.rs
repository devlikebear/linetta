mod ffi;
mod folder_sync;
mod mcp_connect;
#[cfg(desktop)]
mod tray;
#[cfg(all(desktop, not(feature = "mas")))]
mod updater;
#[cfg(all(target_os = "macos", feature = "mas"))]
mod macos_bookmarks;

use serde_json::Value;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::Duration;
use tauri::Manager;

const ENGINE_STATUS_TIMEOUT: Duration = Duration::from_secs(2);

// Keep renderer access explicit. New engine methods must be reviewed before the
// Tauri webview can call them.
const RENDERER_ENGINE_METHODS: &[&str] = &[
    "agent.cancel",
    "agent.clear",
    "agent.conversations",
    "agent.delete_conversation",
    "agent.history",
    "agent.open_conversation",
    "agent.organize",
    "agent.prompts",
    "agent.review_status",
    "agent.run",
    "agent.start_fresh",
    "agent.status",
    "agent.steer",
    "agent.undo",
    "agent.usage",
    "agent.world_edit",
    "backup.create_recovery",
    "backup.list",
    "backup.peek",
    "backup.restore_project",
    "beats.create",
    "beats.delete",
    "beats.list_by_node",
    "beats.list_by_thread",
    "beats.reorder",
    "beats.update",
    "codex.login_start",
    "codex.login_status",
    "codex.logout",
    "contextual.apply_change",
    "contextual.check_consistency",
    "contextual.plan_change",
    "contextual.resolve_target",
    "continuity.delete",
    "continuity.impact_check",
    "continuity.list",
    "continuity.open_counts",
    "continuity.sample_check",
    "continuity.set_status",
    "diagnostics.get",
    "direction.get_focus",
    "direction.get_scene_intent",
    "direction.set_focus",
    "direction.set_scene_intent",
    "entities.create",
    "entities.delete",
    "entities.get",
    "entities.list",
    "entities.scenes",
    "entities.search",
    "entities.update",
    "export.companion_history",
    "export.document",
    "export.node",
    "export.nodeText",
    "export.project",
    "facts.create",
    "facts.create_from_url",
    "facts.delete",
    "facts.list",
    "facts.update",
    "forecast.clear_selection",
    "forecast.delete",
    "forecast.list",
    "forecast.select",
    "git_sync.init",
    "git_sync.run",
    "illustration_requests.approve",
    "illustration_requests.get",
    "illustration_requests.list",
    "illustration_requests.reject",
    "illustrations.compose",
    "illustrations.delete",
    "illustrations.generate",
    "illustrations.get",
    "illustrations.list",
    "illustrations.representatives",
    "illustrations.set_representative",
    "illustrations.suggest_prior",
    "illustrations.update",
    "image_providers.list",
    "image_providers.list_models",
    "imports.markdown",
    "imports.preview",
    "ledger.delete",
    "ledger.knows_at",
    "ledger.list",
    "ledger.pending_settlement",
    "ledger.save",
    "ledger.set_arc",
    "ledger.set_pinned",
    "ledger.story_time",
    "ledger.timeline",
    "manuscript.replace_apply",
    "manuscript.replace_preview",
    "manuscript.search",
    "mcp.activity",
    "mcp.disable",
    "mcp.enable",
    "mcp.regenerate_token",
    "mcp.status",
    "memory.archive.delete",
    "memory.archive.list",
    "memory.archive.restore",
    "memory.get",
    "memory.set",
    "mentions.list_for_node",
    "mentions.relink_preview",
    "mentions.relink_work",
    "nodes.convert_to_container",
    "nodes.create_child",
    "nodes.create_sibling",
    "nodes.delete",
    "nodes.get",
    "nodes.list_tree",
    "nodes.move_down",
    "nodes.move_to",
    "nodes.move_to_parent",
    "nodes.move_to_root",
    "nodes.move_up",
    "nodes.rename",
    "nodes.restore_outline",
    "nodes.set_flashback",
    "nodes.set_last_opened",
    "nodes.set_plan",
    "nodes.set_status",
    "nodes.update_content",
    "notes.create",
    "notes.delete",
    "notes.get",
    "notes.list_for_node",
    "notes.list_for_project",
    "notes.move",
    "notes.set_resolved",
    "notes.update",
    "ops_status.clear_error",
    "ops_status.get",
    "plot.spine_panel",
    "projects.archive",
    "projects.clear_synopsis",
    "projects.create",
    "projects.delete",
    "projects.duplicate",
    "projects.get",
    "projects.list",
    "projects.manuscript_pages",
    "projects.restore",
    "projects.rewrite_synopsis",
    "projects.submission_check",
    "projects.update",
    "proposals.accept",
    "proposals.dismissed",
    "proposals.extraction_estimate",
    "proposals.extraction_progress",
    "proposals.forget_dismissed",
    "proposals.list",
    "proposals.pending_count",
    "proposals.reject",
    "proposals.revert_fields",
    "proposals.undo",
    "providers.list",
    "providers.list_models",
    "providers.quota",
    "providers.test",
    "providers.update_cli",
    "publish.approval_answer",
    "publish.approvals_pending",
    "publish.connect_start",
    "publish.connect_status",
    "publish.cover_publish",
    "publish.cover_set",
    "publish.disconnect",
    "publish.episode_publish",
    "publish.episode_set_visibility",
    "publish.sheet_get",
    "publish.sheet_set",
    "publish.sheets_sync",
    "publish.work_status",
    "publish.work_upsert",
    "relationships.change",
    "relationships.create_one",
    "relationships.create_pair",
    "relationships.delete",
    "relationships.graph",
    "relationships.list",
    "relationships.list_by_entity",
    "relationships.update",
    "search.query",
    "search.semantic_disable",
    "search.semantic_enable",
    "search.semantic_status",
    "settings.get",
    "settings.set",
    "skills.delete",
    "skills.history",
    "skills.list",
    "skills.orphaned",
    "skills.read",
    "skills.restore",
    "skills.write",
    "snapshots.compare_current",
    "snapshots.create_auto",
    "snapshots.create_manual",
    "snapshots.list_for_node",
    "snapshots.restore",
    "stats.range",
    "stats.summary",
    "stats.today",
    "style.approve_draft",
    "style.approve_writer_draft",
    "style.check",
    "style.compare",
    "style.corrections.add",
    "style.corrections.decide",
    "style.corrections.delete",
    "style.corrections.list",
    "style.discard_draft",
    "style.discard_writer_draft",
    "style.get_draft",
    "style.get_rules",
    "style.get_writer_draft",
    "style.get_writer_rules",
    "style.set_rules",
    "style.set_writer_notes",
    "style.set_writer_rules",
    "summarizer.usage",
    "sync.preview",
    "sync.restore",
    "sync.run_now",
    "sync.set_active",
    "sync.set_auto",
    "sync.set_targets",
    "sync.status",
    "sync.targets",
    "sync.touch",
    "threads.close",
    "threads.create",
    "threads.get",
    "threads.list",
    "threads.reopen",
    "threads.update",
    "trial.status",
    "vault.delete_item",
    "vault.items_get",
    "vault.items_set",
    "vault.pull",
    "vault.push",
    "vault.resolve_conflict",
    "vault.setup",
    "vault.status",
    "vault.work_status",
    "visuals.add_image",
    "visuals.delete_image",
    "visuals.get_art_style",
    "visuals.get_image",
    "visuals.get_sheet",
    "visuals.list_images",
    "visuals.set_art_style",
    "visuals.set_sheet",
    "visuals.update_image",
    "works.gallery",
    "works.gallery_cover",
    "writer_notes.list",
    "writer_notes.set",
];

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    let builder = tauri::Builder::default()
        .plugin(tauri_plugin_shell::init())
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_fs::init());
    #[cfg(desktop)]
    let builder = builder
        .plugin(tauri_plugin_autostart::init(
            tauri_plugin_autostart::MacosLauncher::LaunchAgent,
            Some(vec!["--hidden"]),
        ))
        // Close-to-tray: converting close into hide keeps the engine — and
        // with it the MCP server — alive for external agents (#81).
        .on_window_event(|window, event| {
            if let tauri::WindowEvent::CloseRequested { api, .. } = event {
                if tray::handle_close_requested(window.app_handle()) {
                    api.prevent_close();
                }
            }
        });
    // Direct-download builds update themselves; the store updates MAS builds.
    #[cfg(all(desktop, not(feature = "mas")))]
    let builder = builder.plugin(tauri_plugin_updater::Builder::new().build());
    builder
        .setup(|app| {
            let handle = app.handle().clone();
            #[cfg(desktop)]
            {
                handle.manage(tray::TrayState {
                    prefs: std::sync::Mutex::new(tray::load_prefs(&handle)),
                    tray: std::sync::Mutex::new(None),
                });
                if let Err(e) = tray::setup(&handle) {
                    eprintln!("[linetta] tray setup failed: {e}");
                }
                // Autostart launches with --hidden: the app becomes a tray
                // resident until the writer asks for the window.
                let reopen = tray::take_reopen_window(&handle);
                if !reopen && std::env::args().any(|a| a == "--hidden") {
                    tray::hide_to_tray(&handle);
                }
            }
            #[cfg(all(desktop, not(feature = "mas")))]
            {
                handle.manage(updater::UpdaterState::new(&handle));
                #[cfg(target_os = "macos")]
                if let Err(e) = updater::setup_app_menu(&handle) {
                    eprintln!("[linetta] update menu setup failed: {e}");
                }
                updater::schedule_checks(&handle);
            }
            let recovery_home = resolve_recovery_home(&handle).ok();
            let state = match mobile_engine_home(&handle)
                .and_then(|home| ffi::Engine::start(&handle, home.as_deref()))
            {
                Ok(engine) => EngineState {
                    engine: Some(Arc::new(engine)),
                    startup_error: None,
                    recovery_home,
                },
                Err(e) => {
                    eprintln!("[linetta] failed to start engine: {e}");
                    EngineState {
                        engine: None,
                        startup_error: Some(e),
                        recovery_home,
                    }
                }
            };
            handle.manage(state);
            #[cfg(all(target_os = "macos", feature = "mas"))]
            {
                let timer_handle = app.handle().clone();
                tauri::async_runtime::spawn(async move {
                    use tauri::Manager;
                    // Let the engine settle after launch, then run daily.
                    tokio::time::sleep(std::time::Duration::from_secs(30)).await;
                    loop {
                        let state = timer_handle.state::<EngineState>();
                        let _ = folder_sync::run_export(&timer_handle, state.inner()).await;
                        tokio::time::sleep(std::time::Duration::from_secs(86_400)).await;
                    }
                });
            }
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![
            engine_ping,
            engine_call,
            mcp_bridge_path,
            engine_status,
            open_recovery_folder,
            restore_latest_backup,
            open_path,
            open_external_url,
            folder_sync::set_folder_sync_dir,
            folder_sync::folder_sync_now,
            mcp_connect::mcp_client_status,
            mcp_connect::mcp_connect_client,
            #[cfg(desktop)]
            tray::background_prefs_get,
            #[cfg(desktop)]
            tray::background_prefs_set,
            #[cfg(all(desktop, not(feature = "mas")))]
            updater::update_status,
            #[cfg(all(desktop, not(feature = "mas")))]
            updater::update_check,
            #[cfg(all(desktop, not(feature = "mas")))]
            updater::update_download,
            #[cfg(all(desktop, not(feature = "mas")))]
            updater::update_restart,
            #[cfg(all(desktop, not(feature = "mas")))]
            updater::update_dismiss,
            #[cfg(all(desktop, not(feature = "mas")))]
            updater::update_set_auto,
            #[cfg(all(desktop, not(feature = "mas")))]
            updater::update_open_release_page
        ])
        .build(tauri::generate_context!())
        .expect("error while running tauri application")
        .run(|_app, _event| {
            #[cfg(desktop)]
            if let tauri::RunEvent::Exit = _event {
                // The webview is gone on a real quit. Finish the last export
                // before the engine drops, including the MAS bookmark copy.
                if let Some(state) = _app.try_state::<EngineState>() {
                    tauri::async_runtime::block_on(async {
                        let backup = folder_sync::backup_on_exit(_app, state.inner());
                        match tokio::time::timeout(Duration::from_secs(15), backup).await {
                            Ok(Ok(())) => {}
                            Ok(Err(e)) => eprintln!("folder backup: {e}"),
                            Err(_) => eprintln!("folder backup timed out"),
                        }
                    });
                }
                #[cfg(not(feature = "mas"))]
                updater::apply_on_quit(_app);
            }
        });
}

pub(crate) struct EngineState {
    pub(crate) engine: Option<Arc<ffi::Engine>>,
    pub(crate) startup_error: Option<String>,
    recovery_home: Option<PathBuf>,
}

#[derive(serde::Serialize)]
struct EngineStatus {
    ok: bool,
    error: Option<String>,
    version: Option<String>,
    home: Option<String>,
    db_path: Option<String>,
    migration_version: Option<i64>,
    migration_count: Option<i64>,
}

/// Absolute path to the bundled MCP bridge, or None when it is not present
/// (the Mac App Store build ships without it, and a dev build may not have run
/// the build script yet). The settings pane prints this into the writer's
/// client config, so it must be the real installed path, not a guess.
#[tauri::command]
fn mcp_bridge_path(app: tauri::AppHandle) -> Option<String> {
    resolve_bridge_path(&app)
}

/// Shared with mcp_connect: the one-click client buttons write this path into
/// other apps' configs, so both callers must agree on what "the bridge" is.
pub(crate) fn resolve_bridge_path(app: &tauri::AppHandle) -> Option<String> {
    let name = if cfg!(target_os = "windows") {
        "linetta-mcp.exe"
    } else {
        "linetta-mcp"
    };
    // Dev builds hand out the source-tree bridge, not the one under
    // target/debug: every rebuild overwrites target/debug, and a client
    // keeping that bridge alive then blocks the build itself with a file
    // lock (observed: os error 32 in build.rs). The source path survives
    // rebuilds, so a registration made while developing keeps working.
    if cfg!(debug_assertions) {
        if let Some(dev) = std::env::current_dir()
            .ok()
            .map(|d| d.join("src-tauri/resources").join(name))
            .filter(|p| p.is_file())
        {
            return Some(dev.to_string_lossy().into_owned());
        }
    }
    let candidate = app.path().resource_dir().ok()?.join("resources").join(name);
    if candidate.is_file() {
        return Some(candidate.to_string_lossy().into_owned());
    }
    // Dev fallback when the current directory is not the crate's parent.
    let dev = std::env::current_dir().ok()?.join("src-tauri/resources").join(name);
    dev.is_file().then(|| dev.to_string_lossy().into_owned())
}

#[tauri::command]
async fn engine_ping(state: tauri::State<'_, EngineState>) -> Result<String, String> {
    let engine = engine_handle(state.inner())?;
    let result = call_engine(engine, "ping".to_string(), None).await?;
    result
        .as_str()
        .map(|s| s.to_string())
        .ok_or_else(|| format!("ping result is not a string: {result}"))
}

#[tauri::command]
async fn engine_call(
    state: tauri::State<'_, EngineState>,
    method: String,
    params: Option<Value>,
) -> Result<Value, ffi::EngineCallError> {
    if !is_renderer_engine_method(&method) {
        return Err(ffi::EngineCallError {
            code: Some(-32601),
            message: format!("renderer RPC method is not allowed: {method}"),
            data: None,
            request_id: None,
        });
    }
    let engine = engine_handle(state.inner()).map_err(|message| ffi::EngineCallError {
        code: None,
        message,
        data: None,
        request_id: None,
    })?;
    call_engine_typed(engine, method, params).await
}

#[tauri::command]
async fn engine_status(state: tauri::State<'_, EngineState>) -> Result<EngineStatus, String> {
    let Some(engine) = state.engine.clone() else {
        let home = state
            .recovery_home
            .as_ref()
            .map(|path| path.to_string_lossy().into_owned());
        let db_path = state
            .recovery_home
            .as_ref()
            .map(|path| path.join("library.db").to_string_lossy().into_owned());
        return Ok(EngineStatus {
            ok: false,
            error: Some(
                state
                    .startup_error
                    .clone()
                    .unwrap_or_else(|| "engine unavailable".to_string()),
            ),
            version: None,
            home,
            db_path,
            migration_version: None,
            migration_count: None,
        });
    };
    if let Err(e) = call_engine_with_timeout(
        engine.clone(),
        "ping".to_string(),
        None,
        ENGINE_STATUS_TIMEOUT,
    )
    .await
    {
        return Ok(EngineStatus {
            ok: false,
            error: Some(e.to_string()),
            version: None,
            home: None,
            db_path: None,
            migration_version: None,
            migration_count: None,
        });
    }

    match call_engine_with_timeout(
        engine,
        "diagnostics.version".to_string(),
        None,
        ENGINE_STATUS_TIMEOUT,
    )
    .await
    {
        Ok(v) => Ok(EngineStatus {
            ok: true,
            error: None,
            version: opt_string(&v, "version"),
            home: opt_string(&v, "home"),
            db_path: opt_string(&v, "db_path"),
            migration_version: opt_i64(&v, "migration_version"),
            migration_count: opt_i64(&v, "migration_count"),
        }),
        Err(e) => Ok(EngineStatus {
            ok: true,
            error: Some(format!("diagnostics unavailable: {e}")),
            version: None,
            home: None,
            db_path: None,
            migration_version: None,
            migration_count: None,
        }),
    }
}

#[tauri::command]
async fn open_recovery_folder(
    app: tauri::AppHandle,
    state: tauri::State<'_, EngineState>,
) -> Result<(), String> {
    let home = state
        .recovery_home
        .as_ref()
        .ok_or_else(|| "recovery folder is unavailable".to_string())?;
    let backups = home.join("backups");
    let target = if backups.is_dir() { &backups } else { home };
    open_validated(&app, &target.to_string_lossy())
}

#[derive(serde::Serialize)]
struct RestoreBackupResult {
    backup_path: String,
    quarantined_path: Option<String>,
}

#[tauri::command]
async fn restore_latest_backup(
    state: tauri::State<'_, EngineState>,
) -> Result<RestoreBackupResult, String> {
    if state.engine.is_some() {
        return Err("recovery is only available when the engine failed to start".to_string());
    }
    let home = state
        .recovery_home
        .as_ref()
        .ok_or_else(|| "recovery folder is unavailable".to_string())?;
    let backup = latest_completed_backup(home)?;
    let quarantined = restore_backup_database(home, &backup)?;
    Ok(RestoreBackupResult {
        backup_path: backup.to_string_lossy().into_owned(),
        quarantined_path: quarantined.map(|path| path.to_string_lossy().into_owned()),
    })
}

#[tauri::command]
async fn open_path(
    app: tauri::AppHandle,
    state: tauri::State<'_, EngineState>,
    path: String,
) -> Result<(), String> {
    let home = state
        .recovery_home
        .as_ref()
        .ok_or_else(|| "app data folder is unavailable".to_string())?;
    let path = validate_open_path(Path::new(path.trim()), home)?;
    open_validated(&app, &path.to_string_lossy())
}

/// Hosts the renderer may ask the OS browser to open, each with whether its
/// subdomains count too.
///
/// The renderer hands back a URL the engine produced, so this is a narrow
/// allowlist rather than a general "open anything" primitive, matching the way
/// `open_path` is confined to the app data directory. auth.openai.com is the
/// Codex login's authorize endpoint (#92); the settings pane that will call
/// `open_external_url` with it is #94, so nothing in the app calls this
/// command yet — the allowlist is here to be right before there is a caller,
/// not to describe one.
///
/// works.marvin-42.com is Linetta Works: the device-connect page the publish
/// settings open, and the published episode and work pages the publish dialog
/// opens.
///
/// x.com, www.threads.com and share.naver.com are the share pages the publish
/// dialog opens for a public episode (each takes the episode's address as a
/// query parameter), and www.instagram.com is where the writer pastes the
/// copied link, since Instagram has no share page that takes one.
///
/// Each is an exact match: the endpoint is that host and nothing under it,
/// and every subdomain admitted is another name a mistake could hide behind.
const EXTERNAL_URL_HOSTS: [(&str, bool); 6] = [
    ("auth.openai.com", false),
    ("works.marvin-42.com", false),
    ("x.com", false),
    ("www.threads.com", false),
    ("share.naver.com", false),
    ("www.instagram.com", false),
];

fn validate_external_url(raw: &str) -> Result<String, String> {
    let parsed = url::Url::parse(raw.trim()).map_err(|e| format!("invalid url: {e}"))?;
    if parsed.scheme() != "https" {
        return Err("only https urls can be opened".to_string());
    }
    // Reject credentials, which can make a hostile host look like an allowed
    // one in the address bar (https://auth.openai.com@example.com/).
    if !parsed.username().is_empty() || parsed.password().is_some() {
        return Err("urls with credentials cannot be opened".to_string());
    }
    let host = parsed.host_str().unwrap_or_default().to_ascii_lowercase();
    let allowed = EXTERNAL_URL_HOSTS.iter().any(|(candidate, with_subdomains)| {
        host == *candidate || (*with_subdomains && host.ends_with(&format!(".{candidate}")))
    });
    if !allowed {
        return Err(format!("host is not allowed: {host}"));
    }
    Ok(parsed.to_string())
}

// Only the commands below and the recovery folder may supply a target.
// No generic open command is exposed to the webview.
#[cfg(desktop)]
fn open_validated(_app: &tauri::AppHandle, target: &str) -> Result<(), String> {
    open::that_detached(target).map_err(|e| e.to_string())
}

#[cfg(mobile)]
fn open_validated(app: &tauri::AppHandle, target: &str) -> Result<(), String> {
    use tauri_plugin_shell::ShellExt;
    // The shell plugin forwards this to the native URL handler on mobile.
    #[allow(deprecated)]
    app.shell().open(target, None).map_err(|e| e.to_string())
}

/// Open an external URL in the OS browser.
///
/// `window.open` does not reach the system browser from the webview, so the
/// OAuth flow has to go through the Rust allowlist.
#[tauri::command]
async fn open_external_url(app: tauri::AppHandle, url: String) -> Result<(), String> {
    let url = validate_external_url(&url)?;
    open_validated(&app, &url)
}

fn is_renderer_engine_method(method: &str) -> bool {
    RENDERER_ENGINE_METHODS.binary_search(&method).is_ok()
}

fn validate_open_path(requested: &Path, home: &Path) -> Result<PathBuf, String> {
    if requested.as_os_str().is_empty() {
        return Err("path required".to_string());
    }
    let requested = requested
        .canonicalize()
        .map_err(|e| format!("resolve requested path: {e}"))?;
    let home = home
        .canonicalize()
        .map_err(|e| format!("resolve app data folder: {e}"))?;
    let backups = home.join("backups");
    let backups = backups.canonicalize().ok();
    if requested == home || backups.as_ref() == Some(&requested) {
        return Ok(requested);
    }
    Err("opening this path is not allowed".to_string())
}

pub(crate) fn engine_handle(state: &EngineState) -> Result<Arc<ffi::Engine>, String> {
    state.engine.clone().ok_or_else(|| {
        state
            .startup_error
            .clone()
            .unwrap_or_else(|| "engine unavailable".to_string())
    })
}

pub(crate) async fn call_engine(
    engine: Arc<ffi::Engine>,
    method: String,
    params: Option<Value>,
) -> Result<Value, String> {
    call_engine_typed(engine, method, params)
        .await
        .map_err(|e| e.to_string())
}

async fn call_engine_typed(
    engine: Arc<ffi::Engine>,
    method: String,
    params: Option<Value>,
) -> Result<Value, ffi::EngineCallError> {
    tauri::async_runtime::spawn_blocking(move || engine.call(&method, params))
        .await
        .map_err(|e| ffi::EngineCallError {
            code: None,
            message: e.to_string(),
            data: None,
            request_id: None,
        })?
}

async fn call_engine_with_timeout(
    engine: Arc<ffi::Engine>,
    method: String,
    params: Option<Value>,
    timeout: Duration,
) -> Result<Value, String> {
    match tokio::time::timeout(timeout, call_engine(engine, method, params)).await {
        Ok(result) => result,
        Err(_) => Err(format!("engine timeout after {}ms", timeout.as_millis())),
    }
}

fn opt_string(v: &Value, key: &str) -> Option<String> {
    v.get(key).and_then(|x| x.as_str()).map(|s| s.to_string())
}

fn opt_i64(v: &Value, key: &str) -> Option<i64> {
    v.get(key).and_then(|x| x.as_i64())
}

fn mobile_engine_home(app: &tauri::AppHandle) -> Result<Option<String>, String> {
    #[cfg(any(target_os = "android", target_os = "ios"))]
    {
        let dir = app.path().app_data_dir().map_err(|e| e.to_string())?;
        std::fs::create_dir_all(&dir).map_err(|e| e.to_string())?;
        Ok(Some(dir.to_string_lossy().into_owned()))
    }
    #[cfg(not(any(target_os = "android", target_os = "ios")))]
    {
        let _ = app;
        Ok(None)
    }
}

fn resolve_recovery_home(app: &tauri::AppHandle) -> Result<PathBuf, String> {
    if let Ok(value) = std::env::var("LINETTA_HOME") {
        if !value.trim().is_empty() {
            return Ok(PathBuf::from(value));
        }
    }
    app.path().app_data_dir().map_err(|e| e.to_string())
}

fn latest_completed_backup(home: &Path) -> Result<PathBuf, String> {
    let root = home.join("backups");
    let directories = std::fs::read_dir(&root)
        .map_err(|e| format!("read backup folder: {e}"))?
        .filter_map(Result::ok)
        .filter(|entry| entry.path().is_dir())
        .collect::<Vec<_>>();
    let mut latest: Option<(u128, PathBuf)> = None;
    for directory in directories {
        let dir = directory.path();
        let marker = match std::fs::read_to_string(dir.join(".complete")) {
            Ok(value) => value,
            Err(_) => continue,
        };
        let (filename, manifest_created_at) = match parse_completed_marker(&marker) {
            Some(value) => value,
            None => continue,
        };
        let candidate_name = Path::new(&filename);
        if candidate_name.file_name().and_then(|name| name.to_str()) != Some(filename.as_str())
            || !matches!(
                candidate_name.extension().and_then(|ext| ext.to_str()),
                Some("db" | "linetta")
            )
        {
            continue;
        }
        let candidate = dir.join(&filename);
        let Ok(metadata) = candidate.metadata() else {
            continue;
        };
        if !metadata.is_file() || metadata.len() == 0 {
            continue;
        }
        let modified = metadata
            .modified()
            .ok()
            .and_then(|time| time.duration_since(std::time::UNIX_EPOCH).ok())
            .map(|duration| duration.as_millis())
            .unwrap_or(0);
        let score = manifest_created_at
            .map(|value| value as u128)
            .unwrap_or(modified);
        if latest
            .as_ref()
            .map(|(best, _)| score > *best)
            .unwrap_or(true)
        {
            latest = Some((score, candidate));
        }
    }
    latest
        .map(|(_, path)| path)
        .ok_or_else(|| "no completed database backup was found".to_string())
}

fn parse_completed_marker(marker: &str) -> Option<(String, Option<u64>)> {
    let trimmed = marker.trim();
    if trimmed.starts_with('{') {
        let value: Value = serde_json::from_str(trimmed).ok()?;
        if value.get("format").and_then(Value::as_str) != Some("linetta-library-backup")
            || value.get("format_version").and_then(Value::as_u64) != Some(1)
        {
            return None;
        }
        return Some((
            value.get("database")?.as_str()?.to_string(),
            value.get("created_at").and_then(Value::as_u64),
        ));
    }
    Some((trimmed.to_string(), None))
}

fn restore_backup_database(home: &Path, backup: &Path) -> Result<Option<PathBuf>, String> {
    let db = home.join("library.db");
    let tmp = home.join("library.db.restore.tmp");
    let _ = std::fs::remove_file(&tmp);
    std::fs::copy(backup, &tmp).map_err(|e| format!("copy recovery database: {e}"))?;
    folder_sync::sync_file(&tmp).map_err(|e| format!("sync recovery database: {e}"))?;

    let timestamp = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|duration| duration.as_millis())
        .unwrap_or(0);
    let quarantined = if db.exists() {
        let path = home.join(format!("library.db.corrupt-{timestamp}"));
        std::fs::rename(&db, &path).map_err(|e| format!("quarantine current database: {e}"))?;
        Some(path)
    } else {
        None
    };

    for suffix in ["-wal", "-shm"] {
        let sidecar = PathBuf::from(format!("{}{}", db.to_string_lossy(), suffix));
        if sidecar.exists() {
            let quarantine = home.join(format!("library.db{suffix}.corrupt-{timestamp}"));
            if let Err(e) = std::fs::rename(&sidecar, quarantine) {
                if let Some(previous) = &quarantined {
                    let _ = std::fs::rename(previous, &db);
                }
                let _ = std::fs::remove_file(&tmp);
                return Err(format!("quarantine database sidecar: {e}"));
            }
        }
    }

    if let Err(e) = std::fs::rename(&tmp, &db) {
        if let Some(previous) = &quarantined {
            let _ = std::fs::rename(previous, &db);
        }
        let _ = std::fs::remove_file(&tmp);
        return Err(format!("publish recovered database: {e}"));
    }
    Ok(quarantined)
}

#[cfg(test)]
mod recovery_tests {
    use super::{latest_completed_backup, restore_backup_database};

    #[test]
    fn finds_completed_backup_and_quarantines_current_database() {
        let home = tempdir();
        let day = home.join("backups/2026-07-12");
        std::fs::create_dir_all(&day).unwrap();
        let backup = day.join("library-090000.db");
        std::fs::write(&backup, b"recovered database").unwrap();
        std::fs::write(day.join(".complete"), b"library-090000.db\n").unwrap();
        std::fs::write(home.join("library.db"), b"broken database").unwrap();

        let manual = home.join("backups/recovery-20260712-100000.000");
        std::fs::create_dir_all(&manual).unwrap();
        let archive = manual.join("library.linetta");
        std::fs::write(&archive, b"newest recovered database").unwrap();
        std::fs::write(
            manual.join(".complete"),
            br#"{"format":"linetta-library-backup","format_version":1,"database":"library.linetta","created_at":9000000000000}"#,
        )
        .unwrap();

        assert_eq!(latest_completed_backup(&home).unwrap(), archive);
        let quarantined = restore_backup_database(&home, &archive).unwrap().unwrap();
        assert_eq!(
            std::fs::read(home.join("library.db")).unwrap(),
            b"newest recovered database"
        );
        assert_eq!(std::fs::read(quarantined).unwrap(), b"broken database");
    }

    fn tempdir() -> std::path::PathBuf {
        let mut path = std::env::temp_dir();
        path.push(format!(
            "linetta-recovery-test-{}-{}",
            std::process::id(),
            std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .unwrap()
                .as_nanos()
        ));
        std::fs::create_dir_all(&path).unwrap();
        path
    }
}

#[cfg(test)]
mod security_boundary_tests {
    use super::{
        is_renderer_engine_method, validate_external_url, validate_open_path,
        RENDERER_ENGINE_METHODS,
    };

    #[test]
    fn external_url_allows_only_https_openai_auth() {
        assert!(validate_external_url("https://auth.openai.com/oauth/authorize?callback=x").is_ok());
        assert!(validate_external_url("  https://auth.openai.com/oauth/authorize  ").is_ok());

        // The allowlist is exact. This case used to assert an invented
        // subdomain was allowed; the authorize endpoint has none, so admitting
        // them only widens what a mistake could hide behind.
        assert!(validate_external_url("https://api.auth.openai.com/v1").is_err());

        assert!(validate_external_url("http://auth.openai.com/oauth/authorize").is_err());
        assert!(validate_external_url("https://example.com/").is_err());
        assert!(validate_external_url("https://works.marvin-42.com/connect?pairing=abc").is_ok());
        assert!(validate_external_url("https://works.marvin-42.com/me/vault").is_ok());
        assert!(validate_external_url("https://works.marvin-42.com/@devlikebear/k-office-god/3").is_ok());
        assert!(validate_external_url("https://evil.works.marvin-42.com/").is_err());
        assert!(validate_external_url("http://works.marvin-42.com/").is_err());
        assert!(validate_external_url("file:///C:/Windows/System32").is_err());
        assert!(validate_external_url("javascript:alert(1)").is_err());
        assert!(validate_external_url("not a url").is_err());
        assert!(validate_external_url("").is_err());
    }

    #[test]
    fn external_url_allows_the_share_pages() {
        assert!(validate_external_url("https://x.com/intent/post?text=a&url=b").is_ok());
        assert!(validate_external_url("https://www.threads.com/intent/post?text=a").is_ok());
        assert!(validate_external_url("https://share.naver.com/web/shareView?url=a").is_ok());
        assert!(validate_external_url("https://www.instagram.com/").is_ok());
        assert!(validate_external_url("https://evil.x.com/").is_err());
        assert!(validate_external_url("https://threads.com.evil.test/").is_err());
        assert!(validate_external_url("http://x.com/intent/post").is_err());
    }

    #[test]
    fn external_url_rejects_a_host_disguised_by_credentials() {
        // https://auth.openai.com@example.com/ resolves to example.com.
        assert!(validate_external_url("https://auth.openai.com@example.com/").is_err());
        assert!(validate_external_url("https://user:pass@auth.openai.com/").is_err());
    }

    #[test]
    fn external_url_rejects_a_lookalike_suffix() {
        assert!(validate_external_url("https://notauth.openai.com/").is_err());
        assert!(validate_external_url("https://auth.openai.com.evil.test/").is_err());
    }

    #[test]
    fn renderer_rpc_allowlist_rejects_internal_and_unknown_methods() {
        assert!(is_renderer_engine_method("projects.list"));
        assert!(is_renderer_engine_method("export.companion_history"));
        assert!(is_renderer_engine_method("export.document"));
        // The webnovel "copy episode text" command calls this; it was missing
        // and the command was silently refused.
        assert!(is_renderer_engine_method("export.nodeText"));
        for method in [
            "vault.delete_item",
            "vault.items_get",
            "vault.items_set",
            "vault.pull",
            "vault.push",
            "vault.resolve_conflict",
            "vault.setup",
            "vault.status",
            "vault.work_status",
            "sync.preview",
            "sync.restore",
            "sync.run_now",
            "sync.set_active",
            "sync.set_auto",
            "sync.set_targets",
            "sync.status",
            "sync.targets",
            "sync.touch",
        ] {
            assert!(is_renderer_engine_method(method), "{method}");
        }
        // The companion's own methods are gone; the allowlist must not still
        // be handing them to the renderer.
        assert!(!is_renderer_engine_method("companion.send"));
        // providers.list/list_models/test are real (#91); providers.reset
        // isn't a method at all, so it stands in for "unknown".
        assert!(!is_renderer_engine_method("providers.reset"));
        assert!(!is_renderer_engine_method("diagnostics.version"));
        assert!(!is_renderer_engine_method("debug.execute"));
    }

    #[test]
    fn renderer_rpc_allowlist_is_sorted() {
        // is_renderer_engine_method binary-searches this list. An entry out
        // of order is unreachable, and binary_search on unsorted data does
        // not fail loudly — it just sometimes returns Err for a method that
        // is actually present, which is a silent refusal the panel cannot
        // tell apart from a missing feature.
        assert!(
            RENDERER_ENGINE_METHODS.windows(2).all(|pair| pair[0] <= pair[1]),
            "RENDERER_ENGINE_METHODS is not sorted"
        );
    }

    #[test]
    fn agent_methods_are_reachable_from_the_renderer() {
        for method in [
            "agent.run",
            "agent.cancel",
            "agent.history",
            "agent.status",
            "agent.clear",
            "agent.start_fresh",
            "agent.conversations",
            "agent.open_conversation",
            "agent.delete_conversation",
            "agent.steer",
            "agent.undo",
            "agent.prompts",
            "agent.usage",
            "agent.organize",
            "agent.review_status",
            "agent.world_edit",
        ] {
            assert!(
                is_renderer_engine_method(method),
                "{method} is not in RENDERER_ENGINE_METHODS; the panel would get a silent refusal"
            );
        }
    }

    #[test]
    fn open_path_only_allows_the_app_home_and_backup_directory() {
        let root = tempdir();
        let home = root.join("app-data");
        let backups = home.join("backups");
        let sibling = root.join("private");
        std::fs::create_dir_all(&backups).unwrap();
        std::fs::create_dir_all(&sibling).unwrap();

        assert_eq!(
            validate_open_path(&home, &home).unwrap(),
            home.canonicalize().unwrap()
        );
        assert_eq!(
            validate_open_path(&backups, &home).unwrap(),
            backups.canonicalize().unwrap()
        );
        assert!(validate_open_path(&sibling, &home).is_err());
        assert!(validate_open_path(&backups.join("2026-07-12"), &home).is_err());
    }

    fn tempdir() -> std::path::PathBuf {
        let mut path = std::env::temp_dir();
        path.push(format!(
            "linetta-security-boundary-test-{}-{}",
            std::process::id(),
            std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .unwrap()
                .as_nanos()
        ));
        std::fs::create_dir_all(&path).unwrap();
        path
    }
}
