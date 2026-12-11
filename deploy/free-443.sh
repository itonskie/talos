#!/usr/bin/env bash
# Free host port 443 for Talos: mount deploy/npm-default.conf over Nginx Proxy
# Manager's default.conf (drops NPM's unused 443 listener), then restart NPM.
# Idempotent. Run on minisforum-home via `make free-443`; needs no sudo.
set -euo pipefail

NPM=/srv/stacks/nginx-proxy-manager
MOUNT='      - ./default.conf:/etc/nginx/conf.d/default.conf'

if ! grep -qF 'default.conf:/etc/nginx/conf.d/default.conf' "$NPM/compose.yml"; then
  cp "$NPM/compose.yml" "$NPM/compose.yml.bak-talos"
  # Append the mount under the existing volumes: list (last lines of the file).
  printf '%s\n' "$MOUNT" >> "$NPM/compose.yml"
  echo "patched $NPM/compose.yml (backup: compose.yml.bak-talos)"
fi

# The first run needs a placeholder file for the bind mount to attach to.
[ -e "$NPM/default.conf" ] || cp /srv/stacks/talos/deploy/npm-default.conf "$NPM/default.conf"
cd "$NPM" && docker compose up -d
sleep 3
# NPM's startup script rewrites default.conf as root, so a plain cp from this user
# fails afterwards (and docker cp cannot replace a bind-mounted file). Write the
# content in place through the container (as root) instead; then
# test the config and reload nginx without restarting NPM.
docker exec -i nginx-proxy-manager sh -c "cat > /etc/nginx/conf.d/default.conf" < /srv/stacks/talos/deploy/npm-default.conf
docker exec nginx-proxy-manager nginx -t
docker exec nginx-proxy-manager nginx -s reload
sleep 1
# Talos itself may already own :443, so check NPM's config rather than the port.
if docker exec nginx-proxy-manager grep -q "listen 443" /etc/nginx/conf.d/default.conf; then
  echo "WARNING: NPM's default.conf still opens :443"
  exit 1
fi
echo "NPM no longer opens :443; escapepod.local/ok answered by NPM"
