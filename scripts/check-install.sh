#!/usr/bin/env bash
# Follows docs/install.md: installs with HTTPS, makes a backup, loses the server, installs another one,
# restores, and signs in. It needs ports 80 and 443 and removes everything at the end.
set -euo pipefail
cd "$(dirname "$0")/.."

[ ! -e deploy/.env ] && [ ! -e deploy/compose.override.yaml ] || { echo "ERROR: deploy/.env or deploy/compose.override.yaml exists. This check deletes the installation, so it only runs without one."; exit 1; }
if docker volume inspect core-mkt-server_postgres_data >/dev/null 2>&1; then
  echo "ERROR: there is an installation on this machine, which this check would delete."
  exit 1
fi

KEPT=$(mktemp -d) # What the operator keeps outside the server.
DOMAIN=demo.localhost
OWNER=owner@demo.test

lose_server() {
  docker compose --project-directory deploy --env-file deploy/.env down --volumes --timeout 5 >/dev/null 2>&1 || true
  rm -rf deploy/.env deploy/.env.partial deploy/backups
}
finish() {
  local result=$?
  [ $result -eq 0 ] || docker compose --project-directory deploy logs --tail 50 || true
  lose_server
  rm -rf "$KEPT" deploy/compose.override.yaml
}
trap finish EXIT

# Some machines of GitHub Actions keep 127.0.0.2:443 for themselves, and then 0.0.0.0:443 is not free:
# https://github.com/actions/runner-images/issues/15496
cat >deploy/compose.override.yaml <<'YAML'
services:
  caddy:
    ports: !override
      - "127.0.0.1:80:80"
      - "127.0.0.1:443:443"
YAML

# The certificates come from an authority inside Caddy, because no public one knows demo.localhost.
install_server() { CADDY_OPTIONS=local_certs ./deploy/core-mkt install; }

expect() {
  local want="$1" got
  shift
  got=$(curl --noproxy '*' --silent --output /dev/null --write-out '%{http_code}' --cacert "$KEPT/authority.crt" \
    --resolve "$DOMAIN:80:127.0.0.1" --resolve "$DOMAIN:443:127.0.0.1" --resolve "other.localhost:443:127.0.0.1" "$@" || true)
  [ "$got" = "$want" ] || { echo "ERROR: $* answered $got, want $want"; exit 1; }
  echo "OK: $* answered $got"
}

# Chrome drops its requests when an address of the machine changes (ERR_NETWORK_CHANGED), and each
# container that starts gets IPv6 addresses some seconds later. Only a browser on the server itself sees that.
browse() {
  local before='' now quiet=0
  while [ $quiet -lt 4 ]; do
    now=$(cat /proc/net/fib_trie /proc/net/if_inet6 2>/dev/null | md5sum || true)
    if [ "$now" = "$before" ]; then quiet=$((quiet + 1)); else quiet=0; fi
    before="$now"
    sleep 1
  done
  node scripts/check-restore.mjs "$@"
}

echo "[1/6] Installing on a clean server..."
install_server
./deploy/core-mkt run agency:create --name Demo --domain "$DOMAIN" --owner-name "Demo Owner" --owner-email "$OWNER"
PASSWORD=$(./deploy/core-mkt run user:password --domain "$DOMAIN" --email "$OWNER" | tail -n 1 | tr -d '\r')

echo "[2/6] Checking HTTPS..."
docker compose --project-directory deploy cp caddy:/data/caddy/pki/authorities/local/root.crt "$KEPT/authority.crt"
expect 308 "http://$DOMAIN/"
expect 200 "https://$DOMAIN/auth/agency/login"
expect 000 "https://other.localhost/" # No certificate for a domain without an agency.
if docker run --rm --network core-mkt-server_data -e PGPASSWORD=erp_app_dev_only postgres:16-alpine \
  psql -h postgres -U erp_app core_mkt -c 'SELECT 1' >/dev/null 2>&1; then
  echo "ERROR: the database accepts the password of development"
  exit 1
fi
echo "OK: the database refuses the password of development"

echo "[3/6] Working, and making a backup..."
browse before "https://$DOMAIN" "$OWNER" "$PASSWORD" "$KEPT/app" "$(git rev-parse HEAD)"
./deploy/core-mkt backup
cp deploy/backups/core-mkt-*.dump "$KEPT/backup.dump"
grep '^VAULT_KEYS=' deploy/.env >"$KEPT/vault-keys"

echo "[4/6] Losing the server and installing another one..."
lose_server
install_server

echo "[5/6] Refusing to restore without the master key..."
refuse() {
  if ./deploy/core-mkt restore --yes "$KEPT/backup.dump" >"$KEPT/refusal" 2>&1; then
    echo "ERROR: restored a backup whose secrets it cannot open"
    exit 1
  fi
  grep -q "$1" "$KEPT/refusal" || { cat "$KEPT/refusal"; exit 1; }
}
refuse 'is missing'
cp deploy/.env "$KEPT/env"
# The name of the right key with the value of another.
name=$(cut -d"'" -f2 "$KEPT/vault-keys" | cut -d: -f1)
sed -i "s/^VAULT_KEYS='[^:]*:/VAULT_KEYS='$name:/" deploy/.env
refuse 'the wrong value'
cp "$KEPT/env" deploy/.env
[ "$(docker compose --project-directory deploy ps --status running --services | sort | xargs)" = "app caddy postgres worker" ]
echo "OK: refused, and the server is still running"

echo "[6/6] Restoring with the master key, updating, and signing in..."
sed -i '/^VAULT_KEYS=/d' deploy/.env
cat "$KEPT/vault-keys" >>deploy/.env
./deploy/core-mkt restore --yes "$KEPT/backup.dump"
./deploy/core-mkt update
browse after "https://$DOMAIN" "$OWNER" "$PASSWORD" "$KEPT/app"
