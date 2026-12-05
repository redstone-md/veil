#!/usr/bin/env bash
# Prints the path of a Go root, copied into <work dir>, whose internal/cpu
# detects CPU features on iOS. build-libveil-ios.sh builds with it.
#
# Why: Go's internal/cpu does no feature detection for GOOS=ios.
# cpu_darwin.go and cpu_arm64_darwin.go are built for "darwin && !ios", and
# ios gets cpu_arm64_other.go, whose osInit does nothing. ARM64.HasAES and
# HasPMULL stay false, so crypto/aes and GCM take the software path, and on
# an iPhone the tunnel used a full core at about 7 MB/s. With this patch the
# session log's aes_gcm_mb_s shows the speed the device actually gets.
# The runtime already provides the sysctlbyname hooks those files
# use on ios (runtime/os_darwin.go), so building them for ios is the fix.
#
# The shared Go root is never touched. Each edit checks for the exact line
# it replaces and fails loudly if a Go upgrade changed it: recheck then.
#
# Usage: goroot=$(go-ios-cpu-detect.sh <work dir>)
set -euo pipefail

work=${1:?usage: go-ios-cpu-detect.sh <work dir>}
dst="$work/goroot"
cp -R "$(go env GOROOT)" "$dst"
# A Go root from the module cache is read-only; the copy must be editable
# and removable.
chmod -R u+w "$dst"
cpu="$dst/src/internal/cpu"

# constrain <file> <expected build line> <new build line>
constrain() {
  local file="$cpu/$1"
  if ! grep -qxF "$2" "$file"; then
    echo "go-ios-cpu-detect: $1 no longer has '$2'; recheck the patch for this Go" >&2
    exit 1
  fi
  awk -v old="$2" -v new="$3" '$0 == old { print new; next } { print }' "$file" >"$file.new"
  mv "$file.new" "$file"
}

constrain cpu_darwin.go \
  '//go:build darwin && !ios' \
  '//go:build darwin'
constrain cpu_arm64_darwin.go \
  '//go:build arm64 && darwin && !ios' \
  '//go:build arm64 && darwin'
constrain cpu_arm64_other.go \
  '//go:build arm64 && !linux && !freebsd && !android && (!darwin || ios) && !openbsd && !windows' \
  '//go:build arm64 && !linux && !freebsd && !android && !darwin && !openbsd && !windows'

echo "$dst"
