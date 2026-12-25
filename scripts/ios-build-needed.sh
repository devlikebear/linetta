#!/usr/bin/env bash
# Reads changed paths on stdin, one per line, and prints "true" when one of
# them can change the iOS build, "false" otherwise.
#
# macOS runners are scarce, so the iOS job runs only for these. The Go mobile
# tag tests, the Android build and the desktop checks cover everything else:
# the frontend is the same bundle on every platform, and a version bump
# changes no code.
set -euo pipefail

needed=false
while IFS= read -r path; do
  path="${path%$'\r'}"
  case "${path}" in
    engine/internal/appversion/version.go | *_test.go | */testdata/*) ;;
    .github/workflows/mobile-engine.yml | \
      engine/* | \
      apps/desktop/src-tauri/scripts/build-engine-* | \
      apps/desktop/src-tauri/build.rs | \
      apps/desktop/src-tauri/src/ffi.rs | \
      scripts/ios-build-needed.sh | \
      scripts/ios-toolchain/* | \
      scripts/test-cryptokit-aead.sh)
      needed=true
      ;;
  esac
done
echo "${needed}"
