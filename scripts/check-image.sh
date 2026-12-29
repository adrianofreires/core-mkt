#!/usr/bin/env bash
# Installs Core MKT from a Docker image, as an operator would, on a PostgreSQL that already ran
# database/init/01-bootstrap.sql: check-image.sh <image> [host:port of PostgreSQL]
set -euo pipefail

IMAGE="$1"
POSTGRES="${2:-127.0.0.1:5432}"
SERVER=core-mkt-check
WORKER=core-mkt-check-worker
MAILBOX=core-mkt-check-mailbox
STORAGE=core-mkt-check-storage

dsn() { echo "postgres://$1:$1_dev_only@$POSTGRES/core_mkt?sslmode=disable&search_path=$2"; }

APP_KEY=$(docker run --rm "$IMAGE" key:generate --show)
VAULT_KEYS=$(docker run --rm "$IMAGE" vault:key)
FLAGS=(--network host --read-only --cap-drop ALL -e "APP_KEY=$APP_KEY" -e "VAULT_KEYS=$VAULT_KEYS" -e "DATABASE_URL=$(dsn erp_app framework)"
  -e CLIENT_VAULT=true -e CLIENT_PORTAL=on -e MAIL_MAILER=smtp -e MAIL_HOST=127.0.0.1 -e MAIL_PORT=1025 -e MAIL_ENCRYPTION=none -e MAIL_FROM_ADDRESS=erp@demo.test
  -e STORAGE_ENDPOINT=http://127.0.0.1:7070 -e STORAGE_BUCKET=files -e STORAGE_REGION=us-east-1 -e STORAGE_ACCESS_KEY=check -e STORAGE_SECRET_KEY=check_only)

expect() {
  local want="$1" url="$2" got
  got=$(curl --silent --output /dev/null --write-out '%{http_code}' "$url")
  if [ "$got" != "$want" ]; then
    echo "ERROR: $url answered $got, want $want"
    docker logs "$SERVER"
    exit 1
  fi
  echo "OK: $url answered $got"
}

trap 'docker rm --force "$SERVER" "$WORKER" "$MAILBOX" "$STORAGE" >/dev/null 2>&1' EXIT
docker run --detach --name "$SERVER" "${FLAGS[@]}" "$IMAGE" >/dev/null
docker run --detach --name "$MAILBOX" --network host axllent/mailpit:v1.35.1 >/dev/null
docker run --detach --name "$STORAGE" --network host -e ROOT_ACCESS_KEY=check -e ROOT_SECRET_KEY=check_only --entrypoint sh versity/versitygw:v1.12.0 \
  -c "mkdir -p /tmp/s3/files && exec /usr/local/bin/docker-entrypoint.sh --cors-allow-origin '*' posix /tmp/s3" >/dev/null
curl --fail --silent --output /dev/null --retry 20 --retry-delay 1 --retry-connrefused http://127.0.0.1:8000/up

echo "[1/5] Refusing traffic before the migrations..."
expect 503 http://127.0.0.1:8000/ready

echo "[2/5] Migrating and creating an agency..."
docker run --rm "${FLAGS[@]}" -e "DATABASE_MIGRATION_URL=$(dsn erp_migrator framework)" "$IMAGE" erp:migrate --force
for name in demo themes; do
  docker run --rm "${FLAGS[@]}" -e "DATABASE_CONTROL_URL=$(dsn erp_control core)" "$IMAGE" agency:create \
    --name "Demo" --domain "$name.localhost" --owner-name "Demo Owner" --owner-email "owner@$name.test" --timezone America/Sao_Paulo
done

echo "[3/5] Serving only the domain of the agency..."
expect 200 http://127.0.0.1:8000/ready
expect 302 http://demo.localhost:8000/
expect 200 http://demo.localhost:8000/auth/agency/login
expect 404 http://unknown.localhost:8000/

echo "[4/5] Starting the worker and sending a test e-mail and a file..."
docker run --detach --name "$WORKER" "${FLAGS[@]}" "$IMAGE" queue:work --sleep 1 >/dev/null
docker run --rm "${FLAGS[@]}" "$IMAGE" mail:test --to operator@demo.test
docker run --rm "${FLAGS[@]}" "$IMAGE" storage:check --origin http://themes.localhost:8000

echo "[5/5] Using it with a browser..."
password_in() { docker run --rm "${FLAGS[@]}" "$IMAGE" user:password --domain "$1.localhost" --email "owner@$1.test"; }
failed() {
  docker logs "$SERVER"
  docker logs "$WORKER"
  exit 1
}
node "$(dirname "$0")/check-browser.mjs" http://demo.localhost:8000 owner@demo.test "$(password_in demo)" http://127.0.0.1:8025 || failed
node "$(dirname "$0")/check-themes.mjs" http://themes.localhost:8000 owner@themes.test "$(password_in themes)" || failed
