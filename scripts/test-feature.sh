#!/usr/bin/env bash
# Runs the feature tests in four parts at the same time, each on its own
# database. Under the race detector every password takes seconds, and in one part
# the suite passes the limit of 10 minutes of go test.
#
# Each part takes every fourth test, so that they stay even as the suite grows.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."

logs="$(mktemp -d)"
trap 'rm -rf "$logs"' EXIT

go test -race -c -o "$logs/feature.test" ./tests/feature

pids=()
part() {
  (cd tests/feature && exec "$logs/feature.test" -test.v -test.count=1 -test.timeout=10m "$@") \
    >"$logs/${#pids[@]}.log" 2>&1 &
  pids+=("$!")
}

(cd tests/feature && "$logs/feature.test" -test.list .) | grep '^Test' >"$logs/tests"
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
