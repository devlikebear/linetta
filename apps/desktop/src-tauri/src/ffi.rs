use serde::Serialize;
use serde_json::Value;
use std::ffi::{c_char, c_int, CStr, CString};
use std::sync::atomic::{AtomicI64, Ordering};
use std::sync::OnceLock;
#[cfg(target_os = "windows")]
use tauri::Manager;
use tauri::{AppHandle, Emitter};

type NotifyCallback = extern "C" fn(*const c_char, *const c_char);

#[cfg(not(target_os = "windows"))]
mod engine_abi {
    use super::{c_char, c_int, NotifyCallback};

    unsafe extern "C" {
        fn LinettaEngineStart(home: *const c_char) -> c_int;
        fn LinettaEngineCall(request: *const c_char) -> *mut c_char;
        fn LinettaEngineFreeCString(s: *mut c_char);
        fn LinettaEngineStop() -> c_int;
        fn LinettaEngineSetNotifyCallback(cb: NotifyCallback);
    }

    pub fn set_notify_callback(cb: NotifyCallback) -> Result<(), String> {
        unsafe { LinettaEngineSetNotifyCallback(cb) };
        Ok(())
    }

    pub fn start(home: *const c_char) -> Result<c_int, String> {
        Ok(unsafe { LinettaEngineStart(home) })
    }

    pub fn call(request: *const c_char) -> Result<*mut c_char, String> {
        Ok(unsafe { LinettaEngineCall(request) })
    }

    pub fn free_cstring(s: *mut c_char) -> Result<(), String> {
        unsafe { LinettaEngineFreeCString(s) };
        Ok(())
    }

    pub fn stop() -> Result<c_int, String> {
        Ok(unsafe { LinettaEngineStop() })
    }
}

#[cfg(target_os = "windows")]
mod engine_abi {
    use super::{c_char, c_int, NotifyCallback};
    use libloading::Library;
    use std::path::PathBuf;
    use std::sync::OnceLock;

    const DLL_NAME: &str = "linetta_engine_ffi.dll";

    type StartFn = unsafe extern "C" fn(*const c_char) -> c_int;
    type CallFn = unsafe extern "C" fn(*const c_char) -> *mut c_char;
    type FreeCStringFn = unsafe extern "C" fn(*mut c_char);
    type StopFn = unsafe extern "C" fn() -> c_int;
    type SetNotifyCallbackFn = unsafe extern "C" fn(NotifyCallback);

    struct EngineApi {
        start: StartFn,
        call: CallFn,
        free_cstring: FreeCStringFn,
        stop: StopFn,
        set_notify_callback: SetNotifyCallbackFn,
    }

    static RESOURCE_DIR: OnceLock<PathBuf> = OnceLock::new();
    static API: OnceLock<Result<EngineApi, String>> = OnceLock::new();

    pub fn set_resource_dir(path: PathBuf) {
        let _ = RESOURCE_DIR.set(path);
    }

    pub fn set_notify_callback(cb: NotifyCallback) -> Result<(), String> {
        let api = api()?;
        unsafe { (api.set_notify_callback)(cb) };
        Ok(())
    }

    pub fn start(home: *const c_char) -> Result<c_int, String> {
        let api = api()?;
        Ok(unsafe { (api.start)(home) })
    }

    pub fn call(request: *const c_char) -> Result<*mut c_char, String> {
        let api = api()?;
        Ok(unsafe { (api.call)(request) })
    }

    pub fn free_cstring(s: *mut c_char) -> Result<(), String> {
        let api = api()?;
        unsafe { (api.free_cstring)(s) };
        Ok(())
    }

    pub fn stop() -> Result<c_int, String> {
        let api = api()?;
        Ok(unsafe { (api.stop)() })
    }

    pub(crate) fn windows_engine_library_path() -> Result<PathBuf, String> {
        let candidates = windows_engine_library_candidates();
        for candidate in &candidates {
            if candidate.is_file() {
                return Ok(candidate.clone());
            }
        }
        let checked = candidates
            .iter()
            .map(|path| path.display().to_string())
            .collect::<Vec<_>>()
            .join(", ");
        Err(format!("{DLL_NAME} not found; checked: {checked}"))
    }

    fn api() -> Result<&'static EngineApi, String> {
        match API.get_or_init(load_engine_api) {
            Ok(api) => Ok(api),
            Err(e) => Err(e.clone()),
        }
    }

    fn load_engine_api() -> Result<EngineApi, String> {
        let path = windows_engine_library_path()?;
        let library = unsafe { Library::new(&path) }
            .map_err(|e| format!("load {} failed: {e}", path.display()))?;
        let start = unsafe { load_symbol(&library, b"LinettaEngineStart\0")? };
        let call = unsafe { load_symbol(&library, b"LinettaEngineCall\0")? };
        let free_cstring = unsafe { load_symbol(&library, b"LinettaEngineFreeCString\0")? };
        let stop = unsafe { load_symbol(&library, b"LinettaEngineStop\0")? };
        let set_notify_callback =
            unsafe { load_symbol(&library, b"LinettaEngineSetNotifyCallback\0")? };

        // Keep the DLL loaded for the process lifetime so copied function
        // pointers remain valid after `load_engine_api` returns.
        let _ = Box::leak(Box::new(library));

        Ok(EngineApi {
            start,
            call,
            free_cstring,
            stop,
            set_notify_callback,
        })
    }

    unsafe fn load_symbol<T: Copy>(library: &Library, name: &'static [u8]) -> Result<T, String> {
        let symbol = unsafe { library.get::<T>(name) }
            .map_err(|e| format!("load symbol {} failed: {e}", symbol_name(name)))?;
        Ok(*symbol)
    }

    fn symbol_name(name: &[u8]) -> String {
        String::from_utf8_lossy(name.strip_suffix(&[0]).unwrap_or(name)).into_owned()
    }

    fn windows_engine_library_candidates() -> Vec<PathBuf> {
        let mut candidates = Vec::new();
        if let Some(resource_dir) = RESOURCE_DIR.get() {
            candidates.push(resource_dir.join(DLL_NAME));
        }
        if let Ok(path) = std::env::var("LINETTA_ENGINE_DLL_PATH") {
            candidates.push(PathBuf::from(path));
        }
        if let Ok(exe) = std::env::current_exe() {
            if let Some(dir) = exe.parent() {
                candidates.push(dir.join(DLL_NAME));
            }
        }
        if let Some(path) = option_env!("LINETTA_ENGINE_DLL_BUILD_PATH") {
            candidates.push(PathBuf::from(path));
        }
        candidates
    }
}

static NOTIFY_APP: OnceLock<AppHandle> = OnceLock::new();

extern "C" fn notify_trampoline(method: *const c_char, params: *const c_char) {
    let _ = std::panic::catch_unwind(|| {
        if method.is_null() {
            return;
        }
        let method = unsafe { CStr::from_ptr(method) }
            .to_string_lossy()
            .into_owned();
        let params_str = if params.is_null() {
            "null".to_string()
        } else {
            unsafe { CStr::from_ptr(params) }
                .to_string_lossy()
                .into_owned()
        };
        let payload: Value = match serde_json::from_str(&params_str) {
            Ok(payload) => payload,
            Err(error) => {
                eprintln!("[linetta] ignored invalid {method} notification payload: {error}");
                return;
            }
        };
        let Some(event) = notification_event(&method) else {
            return;
        };
        if let Some(app) = NOTIFY_APP.get() {
            if let Err(error) = app.emit(event, payload) {
                eprintln!("[linetta] failed to emit {method} notification: {error}");
            }
        }
    });
}

fn notification_event(method: &str) -> Option<&'static str> {
    match method {
        // An external MCP client changed the manuscript. Without this the
        // writer would keep looking at text the agent already replaced.
        "mcp.changed" => Some("mcp-changed"),
        // The built-in agent's turn (#93). The panel is driven entirely by
        // these: text as it streams, tool activity, and the three ways a turn
        // ends. The removed companion's ai.* names are deliberately not
        // reused — a stale listener must never match a new event.
        "agent.delta" => Some("agent-delta"),
        "agent.tool" => Some("agent-tool"),
        // Which tool call the model is writing, before it runs: a long one
        // (a whole scene) streams nothing else for a minute or more.
        "agent.composing" => Some("agent-composing"),
        // A message the writer sent mid-turn was injected into the model's
        // conversation; the panel moves it from the queue into the log.
        "agent.steered" => Some("agent-steered"),
        "agent.done" => Some("agent-done"),
        "agent.error" => Some("agent-error"),
        "agent.cancelled" => Some("agent-cancelled"),
        "agent.history_cut" => Some("agent-history-cut"),
        // How a scene's independent review stands changed: it began, ended or
        // failed. The agent panel's status line under a reply reads it.
        "agent.review" => Some("agent-review"),
        "agent.impact" => Some("agent-impact"),
        "agent.world" => Some("agent-world"),
        // How far an upload or a download of a work has got.
        "vault.progress" => Some("vault-progress"),
        "sync.status" => Some("sync-status"),
        // Memory changed under the app: an agent recorded something, or
        // another window saved. Settings holds an unsent textarea draft, so
        // without this the next blur silently overwrites it.
        "memory.changed" => Some("memory-changed"),
        // A skill moved under the app: an agent wrote one, or another window
        // saved. Settings lists skills and holds an editor open on one, so
        // without this the next save silently overwrites what just landed.
        "skills.changed" => Some("skills-changed"),
        // A continuity observation's status changed from Story World
        // (story-assist Phase 2). The scene panel's open-observation badge
        // reads a count fetched once; without this event it would keep
        // showing an observation the writer just resolved or dismissed
        // until something unrelated happened to remount the panel.
        "continuity.changed" => Some("continuity-changed"),
        // A correction example was added, decided or deleted: the style
        // section's list is fetched once and would not hear it otherwise.
        "style.corrections_changed" => Some("style-corrections-changed"),
        // The proposals inbox changed — an agent submitted a batch
        // (linetta_propose_story_ops), or the writer accepted/rejected an
        // item (story-assist Phase 3). This is NOT mcp.changed: that name
        // means an MCP client wrote the manuscript, and an accept/reject
        // click is the writer's own action, applied through storyops just
        // like any other change. CanonPanel's "제안함 N" badge and the
        // inbox itself read a count fetched once; without this event they
        // would stay stale until something unrelated remounted them.
        "proposals.changed" => Some("proposals-changed"),
        // An illustration request was left, approved, drawn, failed or
        // rejected (illustration Phase 4). The agent panel's approval card
        // and the gallery's requests section read it; when a drawing was
        // put into a scene, node_ids names it so an open editor reloads.
        "illustrations.changed" => Some("illustrations-changed"),
        // An agent is waiting for the writer to approve putting something
        // on Linetta Works (#238). Missing here, the dialog never opens and
        // every publish the writer asked for times out.
        "publish.approvals_changed" => Some("publish-approvals-changed"),
        // Meaning search (#384): the model downloading and each work's
        // paragraphs being embedded. The settings pane and the search box
        // show the progress; without it they would sit at 0% until reopened.
        "search.semantic_progress" => Some("search-semantic-progress"),
        _ => None,
    }
}

#[derive(Serialize)]
struct Request<'a> {
    jsonrpc: &'static str,
    id: i64,
    method: &'a str,
    #[serde(skip_serializing_if = "Option::is_none")]
    params: Option<&'a Value>,
}

pub struct Engine {
    next_id: AtomicI64,
}

#[derive(Debug, Clone, Serialize)]
pub struct EngineCallError {
    #[serde(skip_serializing_if = "Option::is_none")]
    pub code: Option<i64>,
    pub message: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub data: Option<Value>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub request_id: Option<i64>,
}

impl EngineCallError {
    fn transport(message: impl Into<String>, request_id: Option<i64>) -> Self {
        Self {
            code: None,
            message: message.into(),
            data: None,
            request_id,
        }
    }
}

impl std::fmt::Display for EngineCallError {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(formatter, "{}", self.message)
    }
}

impl std::error::Error for EngineCallError {}

impl Engine {
    pub fn start(app: &AppHandle, home: Option<&str>) -> Result<Engine, String> {
        let _ = NOTIFY_APP.set(app.clone());
        #[cfg(target_os = "windows")]
        if let Ok(resource_dir) = app.path().resource_dir() {
            engine_abi::set_resource_dir(resource_dir);
        }
        engine_abi::set_notify_callback(notify_trampoline)?;
        if let Some(home) = home.filter(|home| !home.is_empty()) {
            std::env::set_var("LINETTA_HOME", home);
        }
        Self::start_raw(home.unwrap_or(""))
    }

    pub fn start_raw(home: &str) -> Result<Engine, String> {
        let c_home = CString::new(home).map_err(|e| e.to_string())?;
        let rc = engine_abi::start(c_home.as_ptr())?;
        if rc != 0 {
            return Err(format!("LinettaEngineStart failed (code {rc})"));
        }
        Ok(Engine {
            next_id: AtomicI64::new(1),
        })
    }

    pub fn call(&self, method: &str, params: Option<Value>) -> Result<Value, EngineCallError> {
        let id = self.next_id.fetch_add(1, Ordering::Relaxed);
        let request = Request {
            jsonrpc: "2.0",
            id,
            method,
            params: params.as_ref(),
        };
        let body = serde_json::to_string(&request)
            .map_err(|e| EngineCallError::transport(e.to_string(), Some(id)))?;
        let c_req =
            CString::new(body).map_err(|e| EngineCallError::transport(e.to_string(), Some(id)))?;
        let ptr = engine_abi::call(c_req.as_ptr())
            .map_err(|e| EngineCallError::transport(e, Some(id)))?;
        if ptr.is_null() {
            return Err(EngineCallError::transport("engine returned null", Some(id)));
        }
        let resp_str = unsafe { CStr::from_ptr(ptr) }
            .to_string_lossy()
            .into_owned();
        engine_abi::free_cstring(ptr).map_err(|e| EngineCallError::transport(e, Some(id)))?;
        let resp: Value = serde_json::from_str(&resp_str)
            .map_err(|e| EngineCallError::transport(e.to_string(), Some(id)))?;
        if let Some(err) = resp.get("error") {
            let msg = err
                .get("message")
                .and_then(|m| m.as_str())
                .unwrap_or("engine error");
            return Err(EngineCallError {
                code: err.get("code").and_then(Value::as_i64),
                message: msg.to_string(),
                data: err.get("data").cloned(),
                request_id: resp.get("id").and_then(Value::as_i64).or(Some(id)),
            });
        }
        Ok(resp.get("result").cloned().unwrap_or(Value::Null))
    }
}

impl Drop for Engine {
    fn drop(&mut self) {
        let _ = engine_abi::stop();
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::{Mutex, OnceLock};

    fn test_lock() -> std::sync::MutexGuard<'static, ()> {
        static LOCK: OnceLock<Mutex<()>> = OnceLock::new();
        LOCK.get_or_init(|| Mutex::new(())).lock().unwrap()
    }

    #[test]
    fn ping_round_trips() {
        let _guard = test_lock();
        let tmp = std::env::temp_dir().join(format!("linetta-ffi-test-{}", std::process::id()));
        std::fs::create_dir_all(&tmp).unwrap();
        let eng = Engine::start_raw(tmp.to_str().unwrap()).expect("start");
        assert_eq!(
            eng.call("ping", None).expect("ping"),
            serde_json::json!("pong")
        );
    }

    #[test]
    fn diagnostics_version_present() {
        let _guard = test_lock();
        let tmp = std::env::temp_dir().join(format!("linetta-ffi-ver-{}", std::process::id()));
        std::fs::create_dir_all(&tmp).unwrap();
        let eng = Engine::start_raw(tmp.to_str().unwrap()).unwrap();
        let v = eng.call("diagnostics.version", None).unwrap();
        assert!(
            v.get("version").and_then(|x| x.as_str()).is_some(),
            "version missing: {v}"
        );
    }

    #[test]
    fn jsonrpc_error_preserves_code_data_and_request_id() {
        let _guard = test_lock();
        let tmp = std::env::temp_dir().join(format!("linetta-ffi-error-{}", std::process::id()));
        std::fs::create_dir_all(&tmp).unwrap();
        let eng = Engine::start_raw(tmp.to_str().unwrap()).unwrap();
        let error = eng.call("method.that.does.not.exist", None).unwrap_err();

        assert_eq!(error.code, Some(-32601));
        assert!(error.message.contains("method not found"));
        assert!(error.request_id.is_some());
    }

    #[test]
    fn mcp_changed_is_forwarded_to_the_renderer() {
        // A notification the renderer never receives is a writer staring at
        // text an external agent already replaced.
        assert_eq!(notification_event("mcp.changed"), Some("mcp-changed"));
        assert_eq!(notification_event("mcp.unmapped"), None);
    }

    #[test]
    fn agent_notifications_are_forwarded_to_the_renderer() {
        // The panel is driven entirely by these. A method missing here fails
        // silently: the engine emits, nothing listens, and the panel hangs on
        // a reply that already arrived.
        assert_eq!(notification_event("agent.delta"), Some("agent-delta"));
        assert_eq!(notification_event("agent.tool"), Some("agent-tool"));
        assert_eq!(notification_event("agent.composing"), Some("agent-composing"));
        assert_eq!(notification_event("agent.steered"), Some("agent-steered"));
        assert_eq!(notification_event("agent.done"), Some("agent-done"));
        assert_eq!(notification_event("agent.error"), Some("agent-error"));
        assert_eq!(notification_event("agent.cancelled"), Some("agent-cancelled"));
        assert_eq!(notification_event("agent.history_cut"), Some("agent-history-cut"));
        assert_eq!(notification_event("agent.review"), Some("agent-review"));
        assert_eq!(notification_event("agent.world"), Some("agent-world"));
        // The removed companion's names must never come back.
        assert_eq!(notification_event("ai.delta"), None);
    }

    #[test]
    fn vault_progress_is_forwarded_to_the_renderer() {
        // Missing here, a long upload would show no movement at all.
        assert_eq!(notification_event("vault.progress"), Some("vault-progress"));
        assert_eq!(notification_event("sync.status"), Some("sync-status"));
    }

    #[test]
    fn memory_changed_is_forwarded_to_the_renderer() {
        // Settings holds an unsent textarea draft. Without this event the
        // next blur would silently overwrite what an agent, or another
        // window, just saved.
        assert_eq!(notification_event("memory.changed"), Some("memory-changed"));
        assert_eq!(notification_event("memory.unmapped"), None);
    }

    #[test]
    fn skills_changed_is_forwarded_to_the_renderer() {
        // Settings lists the writer's skills and holds an editor open on one.
        // Without this event a skill an agent wrote mid-session is invisible
        // until the pane is reopened, and the open editor's next save
        // overwrites it.
        assert_eq!(notification_event("skills.changed"), Some("skills-changed"));
        assert_eq!(notification_event("skills.unmapped"), None);
    }

    #[test]
    fn continuity_changed_is_forwarded_to_the_renderer() {
        // The scene panel's open-observation badge is fetched once and
        // cached. Without this event, resolving or dismissing an
        // observation from Story World would leave the badge showing a
        // stale count until an unrelated remount refreshed it.
        assert_eq!(notification_event("continuity.changed"), Some("continuity-changed"));
        assert_eq!(notification_event("continuity.unmapped"), None);
    }

    #[test]
    fn style_corrections_changed_is_forwarded_to_the_renderer() {
        assert_eq!(
            notification_event("style.corrections_changed"),
            Some("style-corrections-changed")
        );
    }

    #[test]
    fn semantic_progress_is_forwarded_to_the_renderer() {
        assert_eq!(notification_event("search.semantic_progress"), Some("search-semantic-progress"));
    }

    #[test]
    fn proposals_changed_is_forwarded_to_the_renderer() {
        // CanonPanel's "제안함 N" badge and the inbox itself are fetched
        // once and cached. Without this event, an agent submitting a
        // batch or the writer accepting/rejecting an item would leave
        // both showing a stale count until an unrelated remount refreshed
        // them (story-assist Phase 3).
        assert_eq!(notification_event("proposals.changed"), Some("proposals-changed"));
        assert_eq!(notification_event("illustrations.changed"), Some("illustrations-changed"));
        assert_eq!(notification_event("proposals.unmapped"), None);
    }

    #[test]
    fn publish_approvals_are_forwarded_to_the_renderer() {
        // The publish tools wait on this dialog. Missing here, nothing an
        // agent publishes can ever be approved.
        assert_eq!(
            notification_event("publish.approvals_changed"),
            Some("publish-approvals-changed")
        );
    }

    #[cfg(target_os = "windows")]
    #[test]
    fn windows_engine_dll_is_discoverable() {
        let path = engine_abi::windows_engine_library_path().expect("engine dll path");
        assert_eq!(
            path.file_name().and_then(|name| name.to_str()),
            Some("linetta_engine_ffi.dll")
        );
    }
}
