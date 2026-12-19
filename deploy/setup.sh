#!/usr/bin/env bash
# Linux with rootful Docker and no UID remapping.
set -euo pipefail
cd "$(dirname "$0")"
test -x ../dist/new-api && test -f ../dist/metapi-receipts.mjs || {
  echo 'Build the release before initialization.' >&2
  exit 1
}
if [[ $EUID -ne 0 ]]; then
  echo 'Run this setup as root to set the bind mount owners.' >&2
  exit 1
fi
umask 077
if [[ ! -e .env ]]; then
  (
    set -o noclobber
    {
      for name in METAPI_ADMIN_TOKEN METAPI_PROXY_TOKEN NEW_API_SESSION_SECRET NEW_API_CRYPTO_SECRET; do
        value=$(openssl rand -hex 32)
        printf '%s=%s\n' "$name" "$value"
      done
      printf 'METAPI_COST_KEY_ID=0\n'
    } >.env
  )
fi
install -d -m 0700 -o 1000 -g 1000 data/metapi data/runtime
install -d -m 0700 -o root -g root data/new-api
install -d -m 2750 -o root -g 1000 ipc
echo 'Prepared private data directories, .env and the shared socket directory.'
