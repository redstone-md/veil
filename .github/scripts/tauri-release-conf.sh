#!/usr/bin/env bash
# Writes <src-tauri>/tauri.release.conf.json, merged over tauri.conf.json
# by `tauri build --config` (JSON Merge Patch).
#
#   tauri-release-conf.sh <src-tauri dir> [tag]
#
# - version: the tag without its leading "v". The in-app updater
#   compares the app's own version against latest.json (built from the
#   tag), so the two must match. Without a tag (workflow_dispatch) the
#   checked-in version is kept.
# - bundle.windows.wix.version: MSI only accepts numeric versions
#   (major.minor.patch.build), so "0.1.0-alpha.6" becomes "0.1.0.6".
set -euo pipefail

dir="$1"
tag="${2:-}"

if [ -n "$tag" ]; then
  version="${tag#v}"
else
  version="$(jq -r .version "$dir/tauri.conf.json")"
fi

core="${version%%-*}"
if [ "$core" = "$version" ]; then
  wix="$core"
else
  build="${version##*.}"
  case "$build" in
    '' | *[!0-9]*) build=0 ;;
  esac
  wix="$core.$build"
fi

jq -n --arg v "$version" --arg w "$wix" \
  '{version: $v, bundle: {windows: {wix: {version: $w}}}}' \
  > "$dir/tauri.release.conf.json"
cat "$dir/tauri.release.conf.json"
