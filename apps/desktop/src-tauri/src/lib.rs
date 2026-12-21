mod service;

use std::sync::Mutex;

use avari_desktop_core::FailoverMode;
use service::{DesktopService, UiState};
use tauri::State;

type AppState<'a> = State<'a, Mutex<DesktopService>>;

fn poisoned() -> String {
    "Desktop state lock poisoned".into()
}

#[tauri::command]
fn get_state(state: AppState<'_>) -> Result<UiState, String> {
    let service = state.lock().map_err(|_| poisoned())?;
    Ok(service.ui_state())
}

#[tauri::command]
fn sign_exit_switch(state: AppState<'_>) -> Result<UiState, String> {
    let mut service = state.lock().map_err(|_| poisoned())?;
    service.sign_exit_switch()
}

#[tauri::command]
fn simulate_failure(node: String, state: AppState<'_>) -> Result<UiState, String> {
    let mut service = state.lock().map_err(|_| poisoned())?;
    Ok(service.simulate_failure(&node))
}

#[tauri::command]
fn simulate_restore(node: String, state: AppState<'_>) -> Result<UiState, String> {
    let mut service = state.lock().map_err(|_| poisoned())?;
    Ok(service.simulate_restore(&node))
}

#[tauri::command]
fn set_mode(mode: FailoverMode, state: AppState<'_>) -> Result<UiState, String> {
    let mut service = state.lock().map_err(|_| poisoned())?;
    Ok(service.set_mode(mode))
}

#[tauri::command]
fn confirm_switch(candidate: String, state: AppState<'_>) -> Result<UiState, String> {
    let mut service = state.lock().map_err(|_| poisoned())?;
    service.confirm_switch(&candidate)
}

#[tauri::command]
fn select_node(node: String, state: AppState<'_>) -> Result<UiState, String> {
    let mut service = state.lock().map_err(|_| poisoned())?;
    service.select_node(&node)
}

#[tauri::command]
fn choose_auto(state: AppState<'_>) -> Result<UiState, String> {
    let mut service = state.lock().map_err(|_| poisoned())?;
    service.choose_auto()
}

#[tauri::command]
fn clear_pin(state: AppState<'_>) -> Result<UiState, String> {
    let mut service = state.lock().map_err(|_| poisoned())?;
    Ok(service.clear_pin())
}

#[tauri::command]
fn return_to_node(node: String, state: AppState<'_>) -> Result<UiState, String> {
    let mut service = state.lock().map_err(|_| poisoned())?;
    service.return_to_node(&node)
}

#[tauri::command]
fn toggle_trust(state: AppState<'_>) -> Result<UiState, String> {
    let mut service = state.lock().map_err(|_| poisoned())?;
    Ok(service.toggle_trust())
}

#[tauri::command]
fn clear_pending_demo(state: AppState<'_>) -> Result<UiState, String> {
    let mut service = state.lock().map_err(|_| poisoned())?;
    Ok(service.clear_pending_demo())
}

#[tauri::command]
fn reset_demo(state: AppState<'_>) -> Result<UiState, String> {
    let mut service = state.lock().map_err(|_| poisoned())?;
    Ok(service.reset_demo())
}

pub fn run() {
    tauri::Builder::default()
        .manage(Mutex::new(DesktopService::new()))
        .invoke_handler(tauri::generate_handler![
            get_state,
            sign_exit_switch,
            simulate_failure,
            simulate_restore,
            set_mode,
            confirm_switch,
            select_node,
            choose_auto,
            clear_pin,
            return_to_node,
            toggle_trust,
            clear_pending_demo,
            reset_demo
        ])
        .run(tauri::generate_context!())
        .expect("error while running Avari Desktop spike");
}

#[cfg(test)]
mod tests {
    use super::*;
    use avari_desktop_core::keystore::MemoryStore;

    #[test]
    fn command_flow_uses_memory_store_and_never_exposes_private_key() {
        let mut service = DesktopService::with_store(Box::new(MemoryStore::default()));
        let signed = service.sign_exit_switch().expect("sign");
        let json = serde_json::to_string(&signed).expect("state serializes");
        assert!(!json.contains("private"));
        assert!(!json.contains("seed"));
        assert!(signed.preflight.pending_exists);
        assert!(signed.key.fingerprint.is_some());
    }
}
