#!/usr/bin/env bash
# Runs the feature tests in four parts at the same time, each on its own
# database. Under the race detector every password takes about a second, and in
# one part the suite passes the limit of 10 minutes of go test. The machines of
# CI differ by more than half in speed, so each part has a limit of 15 minutes,
# which is there to stop a test that hangs.
#
# Each part takes every fourth test, so that they stay even as the suite grows.
#
# CI also divides the suite among machines: PART=2/3 runs the second third of the tests. Without it, all of them run.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."

PART="${PART:-1/1}"
if ! [[ "$PART" =~ ^([1-9][0-9]*)/([1-9][0-9]*)$ ]] || ((BASH_REMATCH[1] > BASH_REMATCH[2])); then
  echo "PART is the number of the part and how many there are, such as 2/3, not '$PART'." >&2
  exit 1
fi
machine="${BASH_REMATCH[1]}"
machines="${BASH_REMATCH[2]}"

logs="$(mktemp -d)"
trap 'rm -rf "$logs"' EXIT

# The race detector watches this code, the framework, and every library, but not the cryptography of Go: hashing
# passwords there took more than a third of the time of CI, and has no goroutines to watch.
go test -race -gcflags='crypto/...=-race=false' -c -o "$logs/feature.test" ./tests/feature

pids=()
part() {
  (cd tests/feature && exec "$logs/feature.test" -test.v -test.count=1 -test.timeout=15m "$@") \
    >"$logs/${#pids[@]}.log" 2>&1 &
  pids+=("$!")
}

(cd tests/feature && "$logs/feature.test" -test.list .) | grep '^Test' |
  awk -v part="$machine" -v parts="$machines" 'NR % parts == part - 1' >"$logs/tests"
for i in 0 1 2 3; do
  part -test.run "^($(awk -v i="$i" 'NR % 4 == i' "$logs/tests" | paste -sd '|'))\$"
done

failed=0
for i in "${!pids[@]}"; do
  wait "${pids[$i]}" || failed=1
  cat "$logs/$i.log"
done

echo "Feature tests: $(cat "$logs"/*.log | grep -c '^--- PASS: ') passed," \
  "$(cat "$logs"/*.log | grep -c '^--- FAIL: ' || true) failed," \
  "$(cat "$logs"/*.log | grep -c '^--- SKIP: ' || true) skipped."
if [ "$(cat "$logs"/*.log | grep -cE '^--- (PASS|FAIL|SKIP): ')" -ne "$(wc -l <"$logs/tests")" ]; then
  echo "Some feature tests did not run." >&2
  failed=1
fi
exit "$failed"
