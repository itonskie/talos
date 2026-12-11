#!/usr/bin/env bash
# Free host port 443 for Talos: mount deploy/npm-default.conf over Nginx Proxy
# Manager's default.conf (drops NPM's unused 443 listener), then restart NPM.
# Idempotent. Run on minisforum-home via `make free-443`; needs no sudo.
set -euo pipefail

NPM=/srv/stacks/nginx-proxy-manager
MOUNT='      - ./default.conf:/etc/nginx/conf.d/default.conf'

cp /srv/stacks/talos/deploy/npm-default.conf "$NPM/default.conf"

if ! grep -qF 'default.conf:/etc/nginx/conf.d/default.conf' "$NPM/compose.yml"; then
  cp "$NPM/compose.yml" "$NPM/compose.yml.bak-talos"
  # Append the mount under the existing volumes: list (last lines of the file).
  printf '%s\n' "$MOUNT" >> "$NPM/compose.yml"
  echo "patched $NPM/compose.yml (backup: compose.yml.bak-talos)"
fi

cd "$NPM" && docker compose up -d
sleep 3
if ss -ltn | grep -qE '[:.]443\s'; then
  echo "WARNING: something still listens on :443:"; ss -ltn | grep -E '[:.]443\s'
  exit 1
fi
echo "port 443 is free"
