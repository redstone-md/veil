#!/usr/bin/env bash
# Fails unless the APK carries libveil for every ABI the app ships and
# the embedded JS bundle. A green Gradle run does not prove either.
#
#   check-apk.sh path/to/app.apk
set -euo pipefail

listing=$(unzip -l "$1")
for entry in \
  lib/arm64-v8a/libveil.so \
  lib/armeabi-v7a/libveil.so \
  lib/x86_64/libveil.so \
  assets/index.android.bundle; do
  grep -q " $entry\$" <<<"$listing" || { echo "missing from APK: $entry" >&2; exit 1; }
done
