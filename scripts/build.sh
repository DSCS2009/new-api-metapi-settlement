#!/usr/bin/env bash
# Build from a clean, tracked source tree. The dashboard offers its source for download.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
for tool in git go bun tar; do
  command -v "$tool" >/dev/null || { echo "Missing tool: $tool" >&2; exit 1; }
done
git diff --quiet HEAD -- new-api || { echo "Commit changes in new-api/ before building." >&2; exit 1; }
work=$(mktemp -d "${TMPDIR:-/tmp}/metapi-build.XXXXXXXX")
trap 'rm -r -- "$work"' EXIT
git archive HEAD:new-api | tar -xf - -C "$work"
mkdir "$work/.tools"
(cd "$work" && bash build-route-release.sh) || {
  tail -30 "$work/.tools/build-ui.log" >&2 || true
  exit 1
}
mkdir -p dist
install -m 0755 "$work/.tools/friends-api" dist/new-api.next
mv dist/new-api.next dist/new-api
install -m 0644 "$work"/{LICENSE,NOTICE,THIRD-PARTY-LICENSES.md,metapi-receipts.mjs} "$work/.tools/new-api-source.tar.gz" dist/
echo 'Built dist/new-api and dist/metapi-receipts.mjs'
