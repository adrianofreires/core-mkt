#!/usr/bin/env bash
# Follows docs/install.md: installs with HTTPS and the vault of accounts on, makes a backup, loses the server,
# installs another one, brings the backup from a storage, restores, signs in, and changes the master key. It needs ports 80 and 443 and removes
# everything at the end.
#   check-install.sh            Caddy takes the ports
#   check-install.sh traefik    the server already has Docker Swarm with Traefik in front of everything
#   check-install.sh stack      the same server, with deploy/stack.yaml, as Portainer deploys it
set -euo pipefail
cd "$(dirname "$0")/.."
MODE="${1:-caddy}"
case "$MODE" in caddy | traefik | stack) ;; *) echo "ERROR: unknown mode $MODE"; exit 1 ;; esac

[ ! -e deploy/.env ] && [ ! -e deploy/compose.override.yaml ] || { echo "ERROR: deploy/.env or deploy/compose.override.yaml exists. This check deletes the installation, so it only runs without one."; exit 1; }
if docker volume inspect core-mkt-server_postgres_data >/dev/null 2>&1 || docker volume inspect core-mkt_postgres_data >/dev/null 2>&1; then
  echo "ERROR: there is an installation on this machine, which this check would delete."
  exit 1
fi

KEPT=$(mktemp -d) # What the operator keeps outside the server.
DOMAIN=demo.localhost
OWNER=owner@demo.test
VERSION=$(git describe --tags --always --dirty)

# In its folder, like deploy/core-mkt, so that COMPOSE_FILE of .env counts.
compose() { (cd deploy && docker compose "$@"); }

# The container of a service of the stack.
container() { docker ps --quiet --filter "label=com.docker.swarm.service.name=core-mkt_$1" --filter status=running | head -n 1; }

# What Portainer does with "Update the stack": reads the variables again and deploys.
deploy_stack() {
  (
    while read -r line; do export "${line?}"; done <deploy/.env
    export CORE_MKT_IMAGE=core-mkt CORE_MKT_VERSION=check
    docker stack deploy --detach=true --resolve-image never --compose-file deploy/stack.yaml core-mkt
  )
  for _ in $(seq 90); do
    [ "$(docker service ls --filter label=com.docker.stack.namespace=core-mkt --format '{{.Replicas}}' | grep -vx 0/0 | sort -u)" = 1/1 ] &&
      [ "$(docker service ls --quiet --filter label=com.docker.stack.namespace=core-mkt | xargs docker service inspect --format '{{if .UpdateStatus}}{{.UpdateStatus.State}}{{end}}' | grep -c updating)" = 0 ] &&
      docker exec "$(container operator)" wget -q -O /dev/null http://core-mkt-app:8000/ready 2>/dev/null && return
    sleep 1
  done
  echo "ERROR: the stack did not start"
  exit 1
}

# A command of the application, a backup, and a restore, in the way of each mode.
operator() {
  if [ "$MODE" = stack ]; then docker exec "$(container operator)" core-mkt "$@"; else ./deploy/core-mkt run "$@"; fi
}
save_backup() {
  if [ "$MODE" = stack ]; then
    operator backup
    docker exec "$(container operator)" sh -c 'cat "$(ls /backups/core-mkt-*.dump | tail -n 1)"' >"$KEPT/backup.dump"
  else
    ./deploy/core-mkt backup
    cp deploy/backups/core-mkt-*.dump "$KEPT/backup.dump"
  fi
}
restore() {
  if [ "$MODE" = stack ]; then
    docker exec -i "$(container operator)" sh -c 'cat >/backups/from-another-server.dump' <"$KEPT/backup.dump"
    operator restore --yes from-another-server.dump
  else
    ./deploy/core-mkt restore --yes "$KEPT/backup.dump"
  fi
}
# The other modes read deploy/.env at each command.
apply_settings() { [ "$MODE" != stack ] || deploy_stack; }
# Also for what only a new container reads, such as VAULT_KEYS in the application.
restart_with_settings() {
  if [ "$MODE" = stack ]; then deploy_stack; else ./deploy/core-mkt start; fi
}
# Which master keys the database needs.
keys() {
  if [ "$MODE" = stack ]; then operator keys; else ./deploy/core-mkt keys; fi
}

lose_stack() {
  docker stack rm core-mkt >/dev/null 2>&1 || true
  for _ in $(seq 60); do
    docker volume rm core-mkt_postgres_data core-mkt_backups core-mkt_clamav_data >/dev/null 2>&1 || true
    [ -n "$(docker volume ls --quiet --filter name=core-mkt_)$(docker network ls --quiet --filter name=core-mkt_)" ] || break
    sleep 1
  done
}

lose_server() {
  [ "$MODE" != stack ] || lose_stack
  compose down --volumes --timeout 5 >/dev/null 2>&1 || true
  if [ "$MODE" = traefik ]; then
    docker stack rm core-mkt-edge >/dev/null 2>&1 || true
    # The containers leave some seconds after the stack, and only then the network can go.
    for _ in $(seq 30); do
      docker network inspect core-mkt-edge >/dev/null 2>&1 || break
      docker network rm core-mkt-edge >/dev/null 2>&1 || sleep 1
    done
  fi
  rm -rf deploy/.env deploy/.env.partial deploy/backups
}
finish() {
  local result=$?
  if [ $result -ne 0 ]; then
    [ "$MODE" = stack ] || compose logs --tail 50 || true
    [ "$MODE" != traefik ] || docker service logs --tail 50 core-mkt-edge_proxy || true
    if [ "$MODE" = stack ]; then
      docker stack ps --no-trunc core-mkt || true
      for service in postgres operator app worker proxy; do docker service logs --tail 30 "core-mkt_$service" || true; done
    fi
    [ "$MODE" = caddy ] || docker logs --tail 50 "$TRAEFIK" || true
  fi
  lose_server
  docker rm --force "$STORAGE" >/dev/null 2>&1 || true
  if [ "$MODE" != caddy ]; then
    docker rm --force "$TRAEFIK" >/dev/null 2>&1 || true
    docker network rm "$PUBLIC" >/dev/null 2>&1 || true
    [ "$SWARM_IS_OURS" = no ] || docker swarm leave --force >/dev/null || true
  fi
  rm -rf "$KEPT" deploy/compose.override.yaml
}
TRAEFIK=core-mkt-check-traefik
STORAGE=core-mkt-check-storage
PUBLIC=core-mkt-check-public
SWARM_IS_OURS=no
trap finish EXIT

# Some machines of GitHub Actions keep 127.0.0.2:443 for themselves, and then 0.0.0.0:443 is not free:
# https://github.com/actions/runner-images/issues/15496
if [ "$MODE" = caddy ]; then
  cat >deploy/compose.override.yaml <<'YAML'
services:
  caddy:
    ports: !override
      - "127.0.0.1:80:80"
      - "127.0.0.1:443:443"
YAML
else
  if [ "$(docker info --format '{{.Swarm.LocalNodeState}}')" != active ]; then
    docker swarm init --advertise-addr 127.0.0.1 >/dev/null
    SWARM_IS_OURS=yes
  fi
  docker network create --driver overlay --attachable "$PUBLIC" >/dev/null
  # Without a public domain there is no certificate from Let's Encrypt, so Traefik answers with its own.
  docker run --detach --name "$TRAEFIK" --network "$PUBLIC" --publish 127.0.0.1:80:80 --publish 127.0.0.1:443:443 \
    --volume /var/run/docker.sock:/var/run/docker.sock:ro traefik:v3.7 \
    --providers.swarm=true --providers.swarm.exposedbydefault=false --providers.swarm.refreshseconds=2 \
    --entrypoints.web.address=:80 --entrypoints.websecure.address=:443 \
    --certificatesresolvers.letsencryptresolver.acme.storage=/acme.json \
    --certificatesresolvers.letsencryptresolver.acme.caserver=https://127.0.0.1:1/ \
    --certificatesresolvers.letsencryptresolver.acme.httpchallenge.entrypoint=web >/dev/null
fi

install_server() {
  if [ "$MODE" = stack ]; then
    # A console of Portainer has no quotes to remove, so neither may the values.
    docker run --rm core-mkt:check-operator new-env "$DOMAIN" | sed "s/^TRAEFIK_NETWORK=.*/TRAEFIK_NETWORK=$PUBLIC/" >deploy/.env
    echo CLIENT_VAULT=true >>deploy/.env
    deploy_stack
    return
  fi
  if [ "$MODE" = traefik ]; then
    ./deploy/core-mkt install --traefik-network "$PUBLIC" --domain "$DOMAIN"
  else
    # The certificates come from an authority inside Caddy, because no public one knows demo.localhost.
    CADDY_OPTIONS=local_certs ./deploy/core-mkt install
  fi
  # The vault comes off. This check keeps a password in it, which has to come back from the backup.
  echo CLIENT_VAULT=true >>deploy/.env
  ./deploy/core-mkt start
}

# Another company, where the backups go. Its address is that of this machine for the containers.
GATEWAY=$(docker network inspect bridge --format '{{(index .IPAM.Config 0).Gateway}}')
docker run --detach --name "$STORAGE" --publish "$GATEWAY:7070:7070" --env ROOT_ACCESS_KEY=check --env ROOT_SECRET_KEY=check-secret \
  --entrypoint sh versity/versitygw:v1.12.0 -c 'mkdir -p /data/copies && exec /usr/local/bin/docker-entrypoint.sh posix /data' >/dev/null

# Fills in the settings of the backups that leave the server.
use_storage() {
  sed -i '/^BACKUP_/d' deploy/.env
  cat >>deploy/.env <<TEXT
BACKUP_PUBLIC_KEY=$1
BACKUP_ENDPOINT=http://$GATEWAY:7070
BACKUP_BUCKET=copies
BACKUP_REGION=us-east-1
BACKUP_ACCESS_KEY=check
BACKUP_SECRET_KEY=check-secret
TEXT
  restart_with_settings
}

# Brings a backup from the storage to $KEPT/fetched.dump, with the private key of the standard input.
fetch() {
  if [ "$MODE" = stack ]; then
    docker exec -i "$(container operator)" core-mkt fetch "$1" &&
      docker exec "$(container operator)" cat "/backups/fetched-$1" >"$KEPT/fetched.dump"
  else
    ./deploy/core-mkt fetch "$1" && cp "deploy/backups/fetched-$1" "$KEPT/fetched.dump"
  fi
}

expect() {
  local want="$1" got
  shift
  got=$(curl --noproxy '*' --silent --output /dev/null --write-out '%{http_code}' "${TRUST[@]}" \
    --resolve "$DOMAIN:80:127.0.0.1" --resolve "$DOMAIN:443:127.0.0.1" --resolve "other.localhost:443:127.0.0.1" "$@" || true)
  [ "$got" = "$want" ] || { echo "ERROR: $* answered $got, want $want"; exit 1; }
  echo "OK: $* answered $got"
}

# Traefik finds the service some seconds after it starts. With Caddy the first request already works.
wait_for_traefik() {
  [ "$MODE" != caddy ] || return 0
  curl --noproxy '*' --silent --fail --insecure --output /dev/null --resolve "$DOMAIN:443:127.0.0.1" \
    --retry 60 --retry-delay 1 --retry-all-errors "https://$DOMAIN/auth/agency/login"
}

# Chrome drops its requests when an address of the machine changes (ERR_NETWORK_CHANGED), and each
# container that starts gets IPv6 addresses some seconds later. Only a browser on the server itself sees that.
browse() {
  local before='' now quiet=0
  wait_for_traefik
  while [ $quiet -lt 4 ]; do
    now=$(cat /proc/net/fib_trie /proc/net/if_inet6 2>/dev/null | md5sum || true)
    if [ "$now" = "$before" ]; then quiet=$((quiet + 1)); else quiet=0; fi
    before="$now"
    sleep 1
  done
  node scripts/check-restore.mjs "$@"
}

if [ "$MODE" = stack ]; then
  docker build --tag core-mkt:check --build-arg "VERSION=$VERSION" .
  docker build --tag core-mkt:check-operator --target operator --build-arg "COMMIT=$(git rev-parse HEAD)" .
fi

echo "[1/7] Installing on a clean server..."
install_server
operator agency:create --name Demo --domain "$DOMAIN" --owner-name "Demo Owner" --owner-email "$OWNER"
PASSWORD=$(operator user:password --domain "$DOMAIN" --email "$OWNER" | tail -n 1 | tr -d '\r')

echo "[2/7] Checking HTTPS..."
if [ "$MODE" != caddy ]; then
  TRUST=(--insecure)
  wait_for_traefik
  expect 301 "http://$DOMAIN/"
  expect 404 "https://other.localhost/" # Traefik does not know it.
else
  compose cp caddy:/data/caddy/pki/authorities/local/root.crt "$KEPT/authority.crt"
  TRUST=(--cacert "$KEPT/authority.crt")
  expect 308 "http://$DOMAIN/"
  expect 000 "https://other.localhost/" # No certificate for a domain without an agency.
fi
expect 200 "https://$DOMAIN/auth/agency/login"
if [ "$MODE" = stack ]; then
  check_password=(docker exec -e PGPASSWORD=erp_app_dev_only "$(container operator)" psql -h postgres)
else
  check_password=(docker run --rm --network core-mkt-server_data -e PGPASSWORD=erp_app_dev_only postgres:16-alpine psql -h postgres)
fi
if "${check_password[@]}" -U erp_app core_mkt -c 'SELECT 1' >"$KEPT/refusal" 2>&1; then
  echo "ERROR: the database accepts the password of development"
  exit 1
fi
grep -q 'password authentication failed' "$KEPT/refusal" || { cat "$KEPT/refusal"; exit 1; }
echo "OK: the database refuses the password of development"

echo "[3/7] Working, and making a backup..."
browse before "https://$DOMAIN" "$OWNER" "$PASSWORD" "$KEPT/app" "$VERSION"
operator backup:key | tr -d '\r' >"$KEPT/backup-keys"
use_storage "$(sed -n 's/^BACKUP_PUBLIC_KEY=//p' "$KEPT/backup-keys")"
operator backup:check
save_backup
NAME=$(operator backup:list | grep -o 'core-mkt-[0-9TZ]*\.dump' | tail -n 1)
if docker exec "$STORAGE" grep -rq PGDMP /data/copies; then
  echo "ERROR: the storage can read the backup"
  exit 1
fi
grep '^VAULT_KEYS=' deploy/.env | tr -d "'" >"$KEPT/vault-keys"
# What docs/backups.md tells people to do every month, on a computer that is not the server.
if [ "$MODE" = stack ]; then
  try_backup() {
    printf '%s\n' "http://$GATEWAY:7070" us-east-1 copies check check-secret "$(grep -o 'AGE-SECRET-KEY-1[A-Z0-9]*' "$KEPT/backup-keys")" "$1" |
      IMAGE=core-mkt:check-operator ./deploy/try-backup
  }
  docker volume ls --quiet | sort >"$KEPT/volumes"
  try_backup "$(cut -d= -f2- "$KEPT/vault-keys")" | tee "$KEPT/tried"
  grep -qx "CAME BACK: $NAME" "$KEPT/tried"
  grep -qE '^Agencies +1$' "$KEPT/tried"
  grep -qE '^Encrypted secrets +[1-9][0-9]*$' "$KEPT/tried"
  if try_backup "$(operator vault:key | tail -n 1 | tr -d '\r')" >"$KEPT/refusal" 2>&1; then
    echo "ERROR: another master key passed the test of a backup"
    exit 1
  fi
  grep -q 'VAULT_KEYS does not open the secrets' "$KEPT/refusal" || { cat "$KEPT/refusal"; exit 1; }
  docker volume ls --quiet | sort | cmp - "$KEPT/volumes"
  [ -z "$(docker ps --all --quiet --filter name=core-mkt-try-)" ]
  echo "OK: the test of a backup passes only with the right keys, and leaves nothing behind"
fi

echo "[4/7] Losing the server and installing another one..."
lose_server
install_server

use_storage "$(sed -n 's/^BACKUP_PUBLIC_KEY=//p' "$KEPT/backup-keys")"
if operator backup:key | grep -o 'AGE-SECRET-KEY-1[A-Z0-9]*' | fetch "$NAME" >"$KEPT/refusal" 2>&1; then
  echo "ERROR: another key opened the backup"
  exit 1
fi
grep -q 'does not open this backup' "$KEPT/refusal" || { cat "$KEPT/refusal"; exit 1; }
grep -o 'AGE-SECRET-KEY-1[A-Z0-9]*' "$KEPT/backup-keys" | fetch "$NAME"
cmp "$KEPT/fetched.dump" "$KEPT/backup.dump"
echo "OK: the backup came back from the storage as it was, and only with its private key"

echo "[5/7] Refusing to restore without the master key..."
refuse() {
  if restore >"$KEPT/refusal" 2>&1; then
    echo "ERROR: restored a backup whose secrets it cannot open"
    exit 1
  fi
  grep -q "$1" "$KEPT/refusal" || { cat "$KEPT/refusal"; exit 1; }
}
refuse 'is missing'
cp deploy/.env "$KEPT/env"
# The name of the right key with the value of another.
name=$(cut -d= -f2- "$KEPT/vault-keys" | cut -d: -f1)
sed -i "s/^\(VAULT_KEYS='\{0,1\}\)[^:]*:/\1$name:/" deploy/.env
apply_settings
refuse 'the wrong value'
cp "$KEPT/env" deploy/.env
apply_settings
if [ "$MODE" != stack ]; then
  # Another key does not matter here, and nothing may stay behind.
  ./deploy/core-mkt rehearse "$KEPT/backup.dump" | tee "$KEPT/rehearsal"
  grep -qE '^[1-9][0-9]* rows of [1-9][0-9]* tables compared, 0 changed or disappeared$' "$KEPT/rehearsal"
  [ "$(compose exec -T postgres psql -U postgres -At -c "SELECT count(*) FROM pg_database WHERE datname LIKE '%rehears%'")" = 0 ]
fi
if [ "$MODE" = stack ]; then
  expect 200 "https://$DOMAIN/up"
else
  [ "$(compose ps --status running --services | grep -vx caddy | sort | xargs)" = "app postgres worker" ]
fi
echo "OK: refused, and the server is still running"

echo "[6/7] Restoring with the master key, updating, and signing in..."
sed -i '/^VAULT_KEYS=/d' deploy/.env
cat "$KEPT/vault-keys" >>deploy/.env
apply_settings
restore
if [ "$MODE" = stack ]; then
  # Another version makes its own backup before it touches the database.
  docker build --quiet --tag core-mkt:check-operator --target operator --build-arg COMMIT=another . >/dev/null
  docker service update --quiet --force --no-resolve-image --image core-mkt:check-operator core-mkt_operator >/dev/null
  docker exec "$(container operator)" sh -c 'ls /backups/before-update-*.dump' >/dev/null
  operator backups
else
  ./deploy/core-mkt update
fi
browse after "https://$DOMAIN" "$OWNER" "$PASSWORD" "$KEPT/app"

echo "[7/7] Changing the master key, as the guide says..."
old=$(cut -d= -f2- "$KEPT/vault-keys")
sleep 1 # The name of a key is the second when it was made.
new=$(operator vault:key | tail -n 1 | tr -d '\r')
[ "${new%%:*}" != "${old%%:*}" ] || { echo "ERROR: the new key has the name of the old one"; exit 1; }
use_keys() {
  sed -i '/^VAULT_KEYS=/d' deploy/.env
  echo "VAULT_KEYS=$1" >>deploy/.env
  restart_with_settings
}
use_keys "$new,$old"
operator vault:rotate
# Only the names of the keys are printed.
keys | tee "$KEPT/keys"
grep -q "^${new%%:*}: [1-9]" "$KEPT/keys" || { echo "ERROR: no secret is under the new key"; exit 1; }
if grep -q "^${old%%:*}: " "$KEPT/keys"; then
  echo "ERROR: a secret still needs the old key"
  exit 1
fi
use_keys "$new"
browse rotated "https://$DOMAIN" "$OWNER" "$PASSWORD" "$KEPT/app"
