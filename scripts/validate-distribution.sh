#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="$(awk -F'"' '/"version":/ {print $4; exit}' "${ROOT}/apps/desktop/package.json")"

fail() {
  echo "distribution validation failed: $*" >&2
  exit 1
}

require_file() {
  local path="$1"
  [[ -f "${ROOT}/${path}" ]] || fail "missing ${path}"
}

require_executable() {
  local path="$1"
  [[ -x "${ROOT}/${path}" ]] || fail "missing executable ${path}"
}

require_contains() {
  local path="$1"
  local needle="$2"
  require_file "${path}"
  grep -Fq -- "${needle}" "${ROOT}/${path}" || fail "${path} does not contain: ${needle}"
}

require_file ".github/workflows/build.yml"
require_file ".github/workflows/mobile-engine.yml"
require_file ".github/workflows/mobile-release.yml"
require_file "apps/desktop/src-tauri/tauri.windows.conf.json"
require_executable "scripts/patch-tauri-android-signing.sh"
require_executable "scripts/build-android-release-smoke.sh"
require_executable "scripts/smoke-ios-simulator.sh"
require_contains "scripts/build-android-release-smoke.sh" "pnpm tauri android build --aab"
require_contains ".github/workflows/build.yml" "bundles: appimage,deb,rpm"
require_contains ".github/workflows/build.yml" "bundles: nsis,msi"
require_contains ".github/workflows/build.yml" "rpm"
require_contains ".github/workflows/build.yml" "cp rpm/*.rpm dist/"
require_contains ".github/workflows/build.yml" "cp msi/*.msi dist/"
require_contains ".github/workflows/build.yml" "Linetta-winget-manifests.tar.gz"
require_contains ".github/workflows/build.yml" "SHA256SUMS"
require_contains ".github/workflows/build.yml" "tauri.windows.conf.json"
require_contains "apps/desktop/src-tauri/build.rs" "build_windows_engine"
require_contains "apps/desktop/src-tauri/build.rs" "-buildmode=c-shared"
require_contains "apps/desktop/src-tauri/build.rs" "linetta_engine_ffi.dll"
require_contains "apps/desktop/src-tauri/src/ffi.rs" "libloading::Library"
require_contains "apps/desktop/src-tauri/src/ffi.rs" "windows_engine_library_path"
require_contains "apps/desktop/src-tauri/tauri.windows.conf.json" "linetta_engine_ffi.dll"
require_contains ".github/workflows/mobile-engine.yml" "go test -tags mobile ./..."
require_contains ".github/workflows/mobile-engine.yml" "build-engine-ios.sh"
require_contains ".github/workflows/mobile-engine.yml" "build-engine-android.sh"
require_contains ".github/workflows/mobile-engine.yml" "pnpm tauri android build --debug --apk --target aarch64 --ci"
require_contains ".github/workflows/mobile-release.yml" "pnpm tauri ios build"
require_contains ".github/workflows/mobile-release.yml" "pnpm tauri android build"
require_contains ".github/workflows/mobile-release.yml" "ANDROID_KEY_BASE64"
require_contains ".github/workflows/mobile-release.yml" "patch-tauri-android-signing.sh"

# The stdio MCP bridge is what Claude Desktop launches. A release without it
# leaves Desktop users with no way to connect at all, so the packaging path is
# checked the same way as the engine's.
require_executable "scripts/build-mcp-bridge.sh"
require_contains "Makefile" "build-mcp-bridge:"
require_contains ".github/workflows/build.yml" "bash scripts/build-mcp-bridge.sh"
# The local macOS release path bundles the bridge too, and an ad-hoc signed
# Mach-O fails notarization for the whole app.
require_contains "scripts/release-macos-local.sh" "build-mcp-bridge.sh"
require_contains "scripts/release-macos-local.sh" "--options runtime"
require_contains ".github/workflows/build.yml" "dist/linetta-mcp-windows.exe"
require_contains ".github/workflows/build.yml" 'dist/linetta-mcp-${{ matrix.artifact }}'
require_contains "apps/desktop/src-tauri/src/lib.rs" "mcp_bridge_path"
require_contains "apps/desktop/src-tauri/tauri.conf.json" "resources/*"
# Tauri merges configs with RFC 7386 semantics, so a platform override replaces
# the resource list outright. Windows has to name the bridge in its own map or
# the base glob never runs there.
require_contains "apps/desktop/src-tauri/tauri.windows.conf.json" '"resources/*": "resources"'
# Mac App Store builds ship without the bridge; those writers install it from
# the release assets or Homebrew instead.
require_contains "apps/desktop/src-tauri/tauri.mas.conf.json" '"resources": []'
# A glob that matches nothing is a Tauri build error, so the directory keeps a
# committed file even before the bridge is built.
require_file "apps/desktop/src-tauri/resources/README.md"

# In-app updates: the app trusts one public key, CI signs with the private
# half, and latest.json is what installed copies poll. Dropping any link
# strands every install on its current version without an error at build time.
require_contains "apps/desktop/src-tauri/tauri.conf.json" '"pubkey":'
require_contains "apps/desktop/src-tauri/tauri.conf.json" "releases/latest/download/latest.json"
require_contains "apps/desktop/src-tauri/tauri.updater.conf.json" '"createUpdaterArtifacts": true'
require_contains ".github/workflows/build.yml" "TAURI_SIGNING_PRIVATE_KEY"
require_contains ".github/workflows/build.yml" "tauri.updater.conf.json"
require_contains ".github/workflows/build.yml" "dist/Linetta-macos.app.tar.gz.sig"
require_contains ".github/workflows/build.yml" "dist/latest.json"
require_executable "scripts/render-updater-manifest.sh"

require_file "packaging/README.md"
require_file "packaging/flathub/com.devlikebear.linetta.yml"
require_contains "packaging/flathub/com.devlikebear.linetta.yml" "app-id: com.devlikebear.linetta"
require_contains "packaging/flathub/com.devlikebear.linetta.yml" "command: linetta-desktop"
require_contains "packaging/flathub/com.devlikebear.linetta.yml" "tag: v${VERSION}"

require_file "packaging/winget/Devlikebear.Linetta.yaml.template"
require_file "packaging/winget/Devlikebear.Linetta.installer.yaml.template"
require_file "packaging/winget/Devlikebear.Linetta.locale.en-US.yaml.template"
require_executable "scripts/render-winget-manifest.sh"

tmp="$(mktemp -d)"
trap 'rm -rf "${tmp}"' EXIT

"${ROOT}/scripts/render-winget-manifest.sh" \
  "0.4.0" \
  "https://github.com/devlikebear/linetta/releases/download/v0.4.0" \
  "Linetta_0.4.0_x64-setup.exe" \
  "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" \
  "${tmp}"

require_rendered_contains() {
  local path="$1"
  local needle="$2"
  [[ -f "${path}" ]] || fail "rendered file missing: ${path}"
  grep -Fq "${needle}" "${path}" || fail "${path} does not contain: ${needle}"
}

require_rendered_contains "${tmp}/Devlikebear.Linetta.yaml" "PackageIdentifier: Devlikebear.Linetta"
require_rendered_contains "${tmp}/Devlikebear.Linetta.yaml" "PackageVersion: 0.4.0"
require_rendered_contains "${tmp}/Devlikebear.Linetta.installer.yaml" "InstallerType: nullsoft"
require_rendered_contains "${tmp}/Devlikebear.Linetta.installer.yaml" "InstallerUrl: https://github.com/devlikebear/linetta/releases/download/v0.4.0/Linetta_0.4.0_x64-setup.exe"
require_rendered_contains "${tmp}/Devlikebear.Linetta.installer.yaml" "InstallerSha256: 0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF"
require_rendered_contains "${tmp}/Devlikebear.Linetta.locale.en-US.yaml" "PackageName: Linetta"

updater_assets="${tmp}/updater"
mkdir -p "${updater_assets}"
for asset in Linetta-macos.app.tar.gz Linetta_0.4.0_amd64.AppImage Linetta_0.4.0_x64-setup.exe; do
  : > "${updater_assets}/${asset}"
  printf 'sig-of-%s\n' "${asset}" > "${updater_assets}/${asset}.sig"
done
# Unsigned, so it must stay out of the manifest.
: > "${updater_assets}/Linetta_0.4.0_amd64.deb"
"${ROOT}/scripts/render-updater-manifest.sh" \
  "0.4.0" \
  "https://github.com/devlikebear/linetta/releases/download/v0.4.0" \
  "${updater_assets}" > "${tmp}/latest.json" 2>/dev/null

require_rendered_contains "${tmp}/latest.json" '"version": "0.4.0"'
require_rendered_contains "${tmp}/latest.json" '"darwin-aarch64-app"'
require_rendered_contains "${tmp}/latest.json" '"linux-x86_64-appimage"'
require_rendered_contains "${tmp}/latest.json" '"windows-x86_64-nsis"'
require_rendered_contains "${tmp}/latest.json" '"signature": "sig-of-Linetta-macos.app.tar.gz"'
require_rendered_contains "${tmp}/latest.json" '"url": "https://github.com/devlikebear/linetta/releases/download/v0.4.0/Linetta_0.4.0_x64-setup.exe"'
if grep -Fq '"linux-x86_64-deb"' "${tmp}/latest.json"; then
  fail "latest.json lists an installer that has no signature"
fi

# A release without the macOS files must still render a manifest.
rm "${updater_assets}/Linetta-macos.app.tar.gz" "${updater_assets}/Linetta-macos.app.tar.gz.sig"
"${ROOT}/scripts/render-updater-manifest.sh" \
  "0.4.0" \
  "https://github.com/devlikebear/linetta/releases/download/v0.4.0" \
  "${updater_assets}" > "${tmp}/latest-no-macos.json" 2>/dev/null
require_rendered_contains "${tmp}/latest-no-macos.json" '"windows-x86_64-nsis"'
if grep -Fq '"darwin-' "${tmp}/latest-no-macos.json"; then
  fail "latest.json lists macOS without a macOS build"
fi

expect_ios_build() {
  local want="$1" got
  shift
  got="$(printf '%s\n' "$@" | bash "${ROOT}/scripts/ios-build-needed.sh")"
  [[ "${got}" == "${want}" ]] || fail "ios-build-needed.sh said ${got}, want ${want}, for: $*"
}
expect_ios_build false CHANGELOG.md apps/desktop/package.json apps/desktop/src-tauri/tauri.conf.json engine/internal/appversion/version.go
expect_ios_build false apps/desktop/src/App.tsx engine/internal/llm/client_test.go
expect_ios_build true README.md engine/internal/llm/client.go
expect_ios_build true apps/desktop/src-tauri/src/ffi.rs

echo "distribution metadata ok"
