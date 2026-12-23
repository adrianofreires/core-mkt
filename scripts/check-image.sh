#!/usr/bin/env bash
# Installs Core MKT from a Docker image, as an operator would, on a PostgreSQL that already ran
# database/init/01-bootstrap.sql: check-image.sh <image> [host:port of PostgreSQL]
set -euo pipefail

IMAGE="$1"
POSTGRES="${2:-127.0.0.1:5432}"
SERVER=core-mkt-check

dsn() { echo "postgres://$1:$1_dev_only@$POSTGRES/core_mkt?sslmode=disable&search_path=$2"; }

APP_KEY=$(docker run --rm "$IMAGE" key:generate --show)
FLAGS=(--network host --read-only --cap-drop ALL -e "APP_KEY=$APP_KEY" -e "DATABASE_URL=$(dsn erp_app framework)")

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

docker run --detach --name "$SERVER" "${FLAGS[@]}" "$IMAGE" >/dev/null
trap 'docker rm --force "$SERVER" >/dev/null' EXIT
curl --fail --silent --output /dev/null --retry 20 --retry-delay 1 --retry-connrefused http://127.0.0.1:8000/up

echo "[1/4] Refusing traffic before the migrations..."
expect 503 http://127.0.0.1:8000/ready

echo "[2/4] Migrating and creating an agency..."
docker run --rm "${FLAGS[@]}" -e "DATABASE_MIGRATION_URL=$(dsn erp_migrator framework)" "$IMAGE" erp:migrate --force
docker run --rm "${FLAGS[@]}" -e "DATABASE_CONTROL_URL=$(dsn erp_control core)" "$IMAGE" agency:create \
  --name "Demo" --domain demo.localhost --owner-name "Demo Owner" --owner-email owner@demo.test --timezone America/Sao_Paulo

echo "[3/4] Serving only the domain of the agency..."
expect 200 http://127.0.0.1:8000/ready
expect 302 http://demo.localhost:8000/
expect 200 http://demo.localhost:8000/auth/agency/login
expect 404 http://unknown.localhost:8000/

echo "[4/4] Signing in and out with a browser..."
PASSWORD=$(docker run --rm "${FLAGS[@]}" "$IMAGE" user:password --domain demo.localhost --email owner@demo.test)
node "$(dirname "$0")/check-browser.mjs" http://demo.localhost:8000 owner@demo.test "$PASSWORD" || {
  docker logs "$SERVER"
  exit 1
}
