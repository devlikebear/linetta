//! Self-update from GitHub releases.
//!
//! The shell looks for a release shortly after launch and every few hours
//! after that, downloads it in the background, and puts it in place when the
//! writer quits or presses "restart". "Check for updates…" in the tray menu
//! and, on macOS, the app menu does the same on demand. The release workflow
//! signs each installer and publishes a `latest.json` naming them; the updater
//! plugin verifies the signature against the public key in `tauri.conf.json`
//! before installing anything.
//!
//! The work is shell-side: the webview's CSP does not let it reach GitHub.
//! The webview only draws the `UpdateStatus` it is sent, and draws it outside
//! the engine gate, because an update must be offerable even when the engine
//! failed to start. Mac App Store builds leave this module out — the store
//! updates those.

use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Mutex;
use std::time::{Duration, SystemTime};

use tauri::menu::MenuItem;
use tauri::utils::config::BundleType;
use tauri::{Emitter, Manager};
use tauri_plugin_updater::{Update, UpdaterExt};

use crate::tray;

const RELEASES_URL: &str = "https://github.com/devlikebear/linetta/releases/latest";
const STATUS_EVENT: &str = "update-status";

/// Long enough for the engine and the first project to load, so the check
/// does not compete with startup.
const FIRST_CHECK_AFTER: Duration = Duration::from_secs(30);
const CHECK_EVERY: Duration = Duration::from_secs(4 * 60 * 60);
/// A login start often runs before the network is up.
const RETRY_AFTER_FAILURE: Duration = Duration::from_secs(30 * 60);
/// How often the clock is looked at. A timer for the whole interval would not
/// count the time a laptop spends asleep.
const CLOCK_TICK: Duration = Duration::from_secs(60);
/// A connection that goes quiet must end, or no later check would ever run.
const NETWORK_SILENCE: Duration = Duration::from_secs(60);

#[cfg(target_os = "macos")]
const APP_MENU_ID: &str = "app-check-updates";

#[derive(Clone, Copy, PartialEq, Debug, serde::Serialize)]
#[serde(rename_all = "snake_case")]
enum Phase {
    /// This build cannot replace itself: a development build, or a package
    /// the system's own package manager owns.
    Unsupported,
    Idle,
    Checking,
    UpToDate,
    /// Found, and waiting for the writer to ask for the download.
    Available,
    Downloading,
    /// Downloaded and verified; applied by a restart.
    Ready,
    Installing,
    Failed,
}

/// Everything the webview needs to draw the update notice and settings.
#[derive(Clone, Debug, serde::Serialize)]
pub(crate) struct UpdateStatus {
    phase: Phase,
    current: String,
    version: Option<String>,
    downloaded: u64,
    total: Option<u64>,
    error: Option<String>,
    /// The writer asked for this check, so "up to date" and errors are shown.
    explicit: bool,
    /// The writer put this release's notice away.
    dismissed: bool,
    auto: bool,
    /// Whether a downloaded release goes in by itself when the app quits.
    applies_on_quit: bool,
}

struct Pending {
    update: Update,
    /// None until downloaded.
    bytes: Option<Vec<u8>>,
}

pub(crate) struct UpdaterState {
    /// The macOS app-menu entry, kept so its label can follow the language.
    app_item: Mutex<Option<MenuItem<tauri::Wry>>>,
    status: Mutex<UpdateStatus>,
    pending: Mutex<Option<Pending>>,
    /// One check or download at a time.
    busy: AtomicBool,
    last_check_failed: AtomicBool,
}

impl UpdaterState {
    pub(crate) fn new(app: &tauri::AppHandle) -> Self {
        Self {
            app_item: Mutex::new(None),
            status: Mutex::new(UpdateStatus {
                phase: if self_updating() { Phase::Idle } else { Phase::Unsupported },
                current: app.package_info().version.to_string(),
                version: None,
                downloaded: 0,
                total: None,
                error: None,
                explicit: false,
                dismissed: false,
                auto: auto_enabled(app),
                applies_on_quit: installs_unattended(app),
            }),
            pending: Mutex::new(None),
            busy: AtomicBool::new(false),
            last_check_failed: AtomicBool::new(false),
        }
    }

    fn is_ready(&self) -> bool {
        self.pending.lock().unwrap().as_ref().is_some_and(|p| p.bytes.is_some())
    }
}

#[derive(Clone, Copy, PartialEq, Debug)]
enum Lang {
    Ko,
    En,
    Ja,
}

fn lang_of(language: &str) -> Lang {
    if language.starts_with("en") {
        Lang::En
    } else if language.starts_with("ja") {
        Lang::Ja
    } else {
        Lang::Ko
    }
}

pub(crate) fn menu_label(language: &str) -> &'static str {
    match lang_of(language) {
        Lang::En => "Check for Updates…",
        Lang::Ja => "アップデートを確認…",
        Lang::Ko => "업데이트 확인…",
    }
}

fn tooltip(phase: Phase, language: &str) -> &'static str {
    match (phase, lang_of(language)) {
        (Phase::Downloading, Lang::En) => "Linetta — downloading update…",
        (Phase::Downloading, Lang::Ja) => "Linetta — アップデートをダウンロード中…",
        (Phase::Downloading, Lang::Ko) => "Linetta — 업데이트 내려받는 중…",
        (Phase::Ready, Lang::En) => "Linetta — update ready",
        (Phase::Ready, Lang::Ja) => "Linetta — アップデートの準備ができました",
        (Phase::Ready, Lang::Ko) => "Linetta — 업데이트 준비됨",
        _ => "Linetta",
    }
}

/// A build can replace itself only when the bundler stamped it with the
/// installer it shipped in; `latest.json` is keyed by that installer.
fn self_updating() -> bool {
    !cfg!(debug_assertions) && tauri::utils::platform::bundle_type().is_some()
}

/// Whether this copy can be replaced without asking for a password. The rest
/// (MSI, deb, rpm, an app folder owned by someone else) would interrupt the
/// writer with a prompt, so those wait for the writer to ask.
fn installs_unattended(app: &tauri::AppHandle) -> bool {
    if !self_updating() {
        return false;
    }
    match tauri::utils::platform::bundle_type() {
        Some(BundleType::Nsis) => true,
        #[cfg(target_os = "linux")]
        Some(BundleType::AppImage) => app
            .env()
            .appimage
            .is_some_and(|path| replaceable(std::path::Path::new(&path))),
        #[cfg(target_os = "macos")]
        Some(BundleType::App | BundleType::Dmg) => {
            let _ = app;
            // Linetta.app/Contents/MacOS/linetta-desktop
            tauri::utils::platform::current_exe()
                .ok()
                .and_then(|exe| exe.ancestors().nth(3).map(replaceable))
                .unwrap_or(false)
        }
        _ => {
            let _ = app;
            false
        }
    }
}

/// Moving a file or bundle needs write access to it and to its folder.
#[cfg(any(target_os = "macos", target_os = "linux"))]
fn replaceable(target: &std::path::Path) -> bool {
    use std::os::unix::ffi::OsStrExt;
    let writable = |path: &std::path::Path| {
        std::ffi::CString::new(path.as_os_str().as_bytes())
            // SAFETY: `path` is a valid NUL-terminated string that outlives the call.
            .is_ok_and(|path| unsafe { libc::access(path.as_ptr(), libc::W_OK) } == 0)
    };
    writable(target) && target.parent().is_some_and(writable)
}

fn language(app: &tauri::AppHandle) -> String {
    app.try_state::<tray::TrayState>()
        .map(|s| s.prefs.lock().unwrap().language.clone())
        .unwrap_or_default()
}

fn auto_enabled(app: &tauri::AppHandle) -> bool {
    app.try_state::<tray::TrayState>()
        .map(|s| s.prefs.lock().unwrap().auto_update)
        .unwrap_or(true)
}

fn edit_prefs(app: &tauri::AppHandle, edit: impl FnOnce(&mut tray::ShellPrefs)) {
    let Some(state) = app.try_state::<tray::TrayState>() else { return };
    let snapshot = {
        let mut prefs = state.prefs.lock().unwrap();
        edit(&mut prefs);
        prefs.clone()
    };
    tray::save_prefs(app, &snapshot);
}

fn was_dismissed(app: &tauri::AppHandle, version: &str) -> bool {
    app.try_state::<tray::TrayState>()
        .is_some_and(|s| s.prefs.lock().unwrap().update_dismissed == version)
}

/// Change the status and tell the webview and the tray.
fn publish(app: &tauri::AppHandle, edit: impl FnOnce(&mut UpdateStatus)) -> UpdateStatus {
    let (before, status) = {
        let state = app.state::<UpdaterState>();
        let mut status = state.status.lock().unwrap();
        let before = status.phase;
        edit(&mut status);
        (before, status.clone())
    };
    if before != status.phase {
        if let Some(state) = app.try_state::<tray::TrayState>() {
            let text = tooltip(status.phase, &language(app));
            if let Some(tray) = state.tray.lock().unwrap().as_ref() {
                let _ = tray.set_tooltip(Some(text));
            }
        }
    }
    if let Err(e) = app.emit(STATUS_EVENT, &status) {
        eprintln!("[linetta] could not send the update status: {e}");
    }
    status
}

/// Add "Check for Updates…" under About in the macOS app menu.
#[cfg(target_os = "macos")]
pub(crate) fn setup_app_menu(app: &tauri::AppHandle) -> tauri::Result<()> {
    let menu = tauri::menu::Menu::default(app)?;
    let item = MenuItem::with_id(
        app,
        APP_MENU_ID,
        menu_label(&language(app)),
        true,
        None::<&str>,
    )?;
    if let Some(app_menu) = menu.items()?.first().and_then(|i| i.as_submenu()) {
        app_menu.insert(&item, 1)?;
    }
    app.set_menu(menu)?;
    app.on_menu_event(|app, event| {
        if event.id().as_ref() == APP_MENU_ID {
            check(app, true);
        }
    });
    *app.state::<UpdaterState>().app_item.lock().unwrap() = Some(item);
    Ok(())
}

/// Follow a language change; the tray rebuilds its own menu.
pub(crate) fn relabel(app: &tauri::AppHandle, language: &str) {
    if let Some(state) = app.try_state::<UpdaterState>() {
        if let Some(item) = state.app_item.lock().unwrap().as_ref() {
            let _ = item.set_text(menu_label(language));
        }
    }
}

/// Look for a release after launch and then every few hours.
pub(crate) fn schedule_checks(app: &tauri::AppHandle) {
    if !self_updating() {
        return;
    }
    let app = app.clone();
    tauri::async_runtime::spawn(async move {
        tokio::time::sleep(FIRST_CHECK_AFTER).await;
        let mut last: Option<SystemTime> = None;
        loop {
            let failed = app.state::<UpdaterState>().last_check_failed.load(Ordering::SeqCst);
            if check_due(last, SystemTime::now(), failed) {
                last = Some(SystemTime::now());
                check(&app, false);
            }
            tokio::time::sleep(CLOCK_TICK).await;
        }
    });
}

fn check_due(last: Option<SystemTime>, now: SystemTime, failed: bool) -> bool {
    let wait = if failed { RETRY_AFTER_FAILURE } else { CHECK_EVERY };
    match last.map(|last| now.duration_since(last)) {
        Some(Ok(elapsed)) => elapsed >= wait,
        // Never checked, or the clock was set back.
        None | Some(Err(_)) => true,
    }
}

/// `explicit` is the writer asking: it reports "up to date" and errors. The
/// scheduled check stays silent unless there is a release.
pub(crate) fn check(app: &tauri::AppHandle, explicit: bool) {
    let state = app.state::<UpdaterState>();
    if explicit {
        tray::show_main_window(app);
        // Also what a check already running, or a release already downloaded,
        // needs: its notice comes back and its outcome is reported.
        publish(app, |s| {
            s.explicit = true;
            s.dismissed = false;
        });
        if !self_updating() || state.is_ready() {
            return;
        }
    }
    if state.busy.swap(true, Ordering::SeqCst) {
        return;
    }
    let app = app.clone();
    tauri::async_runtime::spawn(async move {
        let result = run_check(&app).await;
        finish(&app, result);
    });
}

/// Release the busy flag and settle a failure. A scheduled check fails
/// quietly and is retried; a release that was already downloaded stays ready.
fn finish(app: &tauri::AppHandle, result: tauri_plugin_updater::Result<()>) {
    let state = app.state::<UpdaterState>();
    state.last_check_failed.store(result.is_err(), Ordering::SeqCst);
    if let Err(e) = result {
        eprintln!("[linetta] update failed: {e}");
        if !state.is_ready() {
            publish(app, |s| {
                if s.phase == Phase::Installing {
                    return;
                }
                s.phase = if s.explicit { Phase::Failed } else { Phase::Idle };
                s.error = Some(e.to_string());
            });
        }
    }
    state.busy.store(false, Ordering::SeqCst);
}

async fn run_check(app: &tauri::AppHandle) -> tauri_plugin_updater::Result<()> {
    let state = app.state::<UpdaterState>();
    if !state.is_ready() {
        publish(app, |s| {
            s.phase = Phase::Checking;
            s.error = None;
        });
    }
    let found = app
        .updater_builder()
        .configure_client(|c| {
            c.connect_timeout(NETWORK_SILENCE).read_timeout(NETWORK_SILENCE)
        })
        .build()?
        .check()
        .await?;
    let Some(update) = found else {
        if !state.is_ready() {
            publish(app, |s| {
                s.phase = if s.explicit { Phase::UpToDate } else { Phase::Idle };
                s.version = None;
            });
        }
        return Ok(());
    };

    let version = update.version.clone();
    let downloaded = state
        .pending
        .lock()
        .unwrap()
        .as_ref()
        .is_some_and(|p| p.bytes.is_some() && p.update.version == version);
    if downloaded {
        return Ok(());
    }
    if auto_enabled(app) && installs_unattended(app) {
        return download(app, update).await;
    }
    if state.is_ready() {
        // The writer downloaded a release and a newer one came out. Keep the
        // one in hand; the newer one is offered after the restart.
        return Ok(());
    }
    *state.pending.lock().unwrap() = Some(Pending { update, bytes: None });
    let seen = was_dismissed(app, &version);
    publish(app, |s| {
        s.phase = Phase::Available;
        s.version = Some(version);
        s.dismissed = seen && !s.explicit;
    });
    Ok(())
}

async fn download(app: &tauri::AppHandle, update: Update) -> tauri_plugin_updater::Result<()> {
    let state = app.state::<UpdaterState>();
    let version = update.version.clone();
    let seen = was_dismissed(app, &version);
    // A newer release replacing one that is already waiting: that one stays
    // on offer until this one is whole.
    let quiet = state.is_ready();
    if !quiet {
        publish(app, |s| {
            s.phase = Phase::Downloading;
            s.version = Some(version.clone());
            s.downloaded = 0;
            s.total = None;
            s.error = None;
            s.dismissed = seen && !s.explicit;
        });
    }
    let mut downloaded = 0u64;
    let mut shown = 0u64;
    let bytes = update
        .download(
            |chunk, total| {
                downloaded += chunk as u64;
                let step = progress_step(downloaded, total);
                if !quiet && step != shown {
                    shown = step;
                    publish(app, |s| {
                        s.downloaded = downloaded;
                        s.total = total;
                    });
                }
            },
            || {},
        )
        .await?;
    {
        let mut pending = state.pending.lock().unwrap();
        if quiet && pending.is_none() {
            // The older one is being installed right now.
            return Ok(());
        }
        *pending = Some(Pending { update, bytes: Some(bytes) });
    }
    publish(app, |s| {
        s.phase = Phase::Ready;
        s.version = Some(version);
        s.dismissed = seen && !s.explicit;
    });
    Ok(())
}

/// The status is sent once per percent, or per megabyte when the server does
/// not say how much is coming, rather than for every network chunk.
fn progress_step(downloaded: u64, total: Option<u64>) -> u64 {
    match total {
        Some(total) if total > 0 => downloaded.saturating_mul(100) / total,
        _ => downloaded / (1024 * 1024),
    }
}

/// Put a downloaded release in place as the app quits, so the next launch is
/// the new version and the writer never waits for it.
pub(crate) fn apply_on_quit(app: &tauri::AppHandle) {
    let Some(state) = app.try_state::<UpdaterState>() else { return };
    if !auto_enabled(app) || !installs_unattended(app) {
        return;
    }
    let Some(Pending { update, bytes: Some(bytes) }) = state.pending.lock().unwrap().take() else {
        return;
    };
    if let Some(window) = app.get_webview_window("main") {
        let _ = window.hide();
    }
    // Windows runs the installer after this process and must not reopen an
    // app the writer has just closed.
    if let Err(e) = update.restart_after_install(false).install(bytes) {
        eprintln!("[linetta] update on quit failed: {e}");
    }
}

#[tauri::command]
pub(crate) fn update_status(app: tauri::AppHandle) -> UpdateStatus {
    app.state::<UpdaterState>().status.lock().unwrap().clone()
}

#[tauri::command]
pub(crate) fn update_check(app: tauri::AppHandle) {
    check(&app, true);
}

/// Download the release `Phase::Available` offers.
#[tauri::command]
pub(crate) fn update_download(app: tauri::AppHandle) {
    let state = app.state::<UpdaterState>();
    if state.is_ready() || state.busy.swap(true, Ordering::SeqCst) {
        return;
    }
    let Some(pending) = state.pending.lock().unwrap().take() else {
        state.busy.store(false, Ordering::SeqCst);
        return;
    };
    publish(&app, |s| s.explicit = true);
    let app = app.clone();
    tauri::async_runtime::spawn(async move {
        let result = download(&app, pending.update).await;
        finish(&app, result);
    });
}

/// Install the downloaded release and start it. The webview saves the open
/// scene before calling this, because the process ends here.
#[tauri::command]
pub(crate) async fn update_restart(app: tauri::AppHandle) -> Result<(), String> {
    let taken = {
        let state = app.state::<UpdaterState>();
        let mut pending = state.pending.lock().unwrap();
        if pending.as_ref().is_some_and(|p| p.bytes.is_some()) {
            pending.take()
        } else {
            None
        }
    };
    let Some(Pending { update, bytes: Some(bytes) }) = taken else {
        return Err("no update is ready".to_string());
    };
    publish(&app, |s| s.phase = Phase::Installing);
    // A copy started hidden at login restarts with the same arguments, and
    // the writer who pressed the button expects the window back.
    edit_prefs(&app, |p| p.reopen_window = true);
    let installed = tauri::async_runtime::spawn_blocking(move || {
        update.install(&bytes).map_err(|e| (e.to_string(), Pending { update, bytes: Some(bytes) }))
    })
    .await;
    let error = match installed {
        Ok(Ok(())) => app.restart(),
        Ok(Err((error, pending))) => {
            // Still downloaded: the writer can press the button again.
            *app.state::<UpdaterState>().pending.lock().unwrap() = Some(pending);
            error
        }
        Err(e) => e.to_string(),
    };
    eprintln!("[linetta] update install failed: {error}");
    edit_prefs(&app, |p| p.reopen_window = false);
    publish(&app, |s| {
        s.phase = Phase::Failed;
        s.explicit = true;
        s.error = Some(error.clone());
    });
    Err(error)
}

#[tauri::command]
pub(crate) fn update_dismiss(app: tauri::AppHandle) -> UpdateStatus {
    let status = publish(&app, |s| {
        s.dismissed = true;
        s.explicit = false;
        if matches!(s.phase, Phase::UpToDate | Phase::Failed) {
            s.phase = Phase::Idle;
        }
    });
    if let (Phase::Available | Phase::Ready, Some(version)) = (status.phase, &status.version) {
        edit_prefs(&app, |p| p.update_dismissed = version.clone());
    }
    status
}

#[tauri::command]
pub(crate) fn update_set_auto(app: tauri::AppHandle, enabled: bool) -> UpdateStatus {
    edit_prefs(&app, |p| p.auto_update = enabled);
    let status = publish(&app, |s| s.auto = enabled);
    if enabled && self_updating() {
        check(&app, false);
    }
    status
}

#[tauri::command]
pub(crate) fn update_open_release_page(app: tauri::AppHandle) -> Result<(), String> {
    use tauri_plugin_opener::OpenerExt;
    app.opener()
        .open_url(RELEASES_URL, None::<&str>)
        .map_err(|e| e.to_string())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn language_falls_back_to_korean() {
        assert_eq!(lang_of("en-US"), Lang::En);
        assert_eq!(lang_of("ja"), Lang::Ja);
        assert_eq!(lang_of("ko"), Lang::Ko);
        assert_eq!(lang_of(""), Lang::Ko);
    }

    #[test]
    fn a_debug_build_does_not_update_itself() {
        assert!(!self_updating());
    }

    #[test]
    fn checks_every_few_hours_and_sooner_after_a_failure() {
        let start = SystemTime::UNIX_EPOCH + Duration::from_secs(1_000_000);
        let after = |minutes: u64| start + Duration::from_secs(minutes * 60);
        assert!(check_due(None, start, false));
        assert!(!check_due(Some(start), after(239), false));
        assert!(check_due(Some(start), after(240), false));
        assert!(!check_due(Some(start), after(29), true));
        assert!(check_due(Some(start), after(30), true));
        assert!(check_due(Some(after(60)), start, false), "the clock was set back");
    }

    #[test]
    fn progress_moves_by_percent_or_by_megabyte() {
        assert_eq!(progress_step(0, Some(200)), 0);
        assert_eq!(progress_step(99, Some(200)), 49);
        assert_eq!(progress_step(200, Some(200)), 100);
        assert_eq!(progress_step(3 * 1024 * 1024 + 5, None), 3);
        assert_eq!(progress_step(5, Some(0)), 0);
    }

    #[cfg(any(target_os = "macos", target_os = "linux"))]
    #[test]
    fn a_missing_target_is_not_replaceable() {
        assert!(!replaceable(std::path::Path::new("/nonexistent/Linetta.app")));
    }
}
