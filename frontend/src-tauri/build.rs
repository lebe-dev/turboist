use std::process::Command;

const APP_VERSION_ENV: &str = "TURBOIST_DESKTOP_APP_VERSION";

fn main() {
    // Tauri embeds the Dock icon in the dev binary; track changes to the source assets.
    println!("cargo:rerun-if-changed=icons");
    println!("cargo:rerun-if-changed=../../VERSION");
    println!("cargo:rerun-if-env-changed={APP_VERSION_ENV}");

    // `tauri dev` runs an unbundled executable, so the About panel cannot read
    // the version from Info.plist; the shell gets it from here instead. A release
    // build stamps the version it packages, so the shell and the updater manifest
    // always name the same release; otherwise the root VERSION file is the source.
    let version = std::env::var(APP_VERSION_ENV)
        .ok()
        .map(|value| value.trim().to_string())
        .filter(|value| !value.is_empty())
        .or_else(|| {
            std::fs::read_to_string("../../VERSION")
                .map(|value| value.trim().to_string())
                .ok()
                .filter(|value| !value.is_empty())
        })
        .or_else(|| std::env::var("CARGO_PKG_VERSION").ok())
        .unwrap_or_default();
    let dev = std::env::var("PROFILE").as_deref() != Ok("release");
    let build = match git_short_hash() {
        Some(hash) if dev => hash,
        _ => version.clone(),
    };

    println!("cargo:rustc-env=TURBOIST_APP_VERSION={version}");
    println!("cargo:rustc-env=TURBOIST_APP_BUILD={build}");

    tauri_build::build()
}

fn git_short_hash() -> Option<String> {
    let output = Command::new("git")
        .args(["rev-parse", "--short", "HEAD"])
        .output()
        .ok()?;
    if !output.status.success() {
        return None;
    }
    let hash = String::from_utf8(output.stdout).ok()?.trim().to_string();
    (!hash.is_empty()).then_some(hash)
}
