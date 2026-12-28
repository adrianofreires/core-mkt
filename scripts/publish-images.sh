#!/usr/bin/env bash
# Builds and pushes the two images of a version, only to a package that nobody can read without signing in.
#   publish-images.sh ghcr.io/<owner>/<package> <tag>
# GitHub never makes a public package private again. So an empty image goes first, and the real ones only
# after ghcr.io refuses to show that one to a visitor.
set -euo pipefail
cd "$(dirname "$0")/.."
IMAGE="${1:?say the image, such as ghcr.io/owner/package}"
TAG="${2:?say the tag, such as main}"
NAME="${IMAGE#ghcr.io/}"
[ "$NAME" != "$IMAGE" ] || { echo "ERROR: this script only knows ghcr.io"; exit 1; }
PROBE=visibility-check
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

# What a visitor gets for the empty image: public, private, or anything else, which is not an answer.
visibility() {
  local status token
  status=$(curl --silent --show-error --max-time 30 --output "$WORK/token" --write-out '%{http_code}' \
    "https://ghcr.io/token?service=ghcr.io&scope=repository:$NAME:pull") || { echo unknown; return; }
  case "$status" in
    401 | 403) echo private; return ;;
    200) ;;
    *) echo "unknown ($status)"; return ;;
  esac
  token=$(jq --raw-output '.token // empty' "$WORK/token") || { echo unknown; return; }
  status=$(curl --silent --show-error --max-time 30 --output /dev/null --write-out '%{http_code}' \
    --header "Authorization: Bearer $token" \
    --header 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json' \
    "https://ghcr.io/v2/$NAME/manifests/$PROBE") || { echo unknown; return; }
  case "$status" in
    200) echo public ;;
    401 | 403) echo private ;;
    *) echo "unknown ($status)" ;;
  esac
}

mkdir "$WORK/empty"
echo 'Only checks who can read this package.' >"$WORK/empty/README"
printf 'FROM scratch\nCOPY README /\n' >"$WORK/empty/Dockerfile"
docker build --tag "$IMAGE:$PROBE" "$WORK/empty"
docker push "$IMAGE:$PROBE"

answer=$(visibility)
if [ "$answer" != private ]; then
  echo "ERROR: $IMAGE is not private: $answer. Nothing of this version was published." >&2
  exit 1
fi
echo "$IMAGE is private."

args=(--pull --build-arg "VERSION=$(git describe --tags --always)" --build-arg "COMMIT=$(git rev-parse HEAD)")
docker build "${args[@]}" --tag "$IMAGE:$TAG" .
docker build "${args[@]}" --target operator --tag "$IMAGE:$TAG-operator" .
docker push "$IMAGE:$TAG"
docker push "$IMAGE:$TAG-operator"
