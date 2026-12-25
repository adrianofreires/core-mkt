#!/usr/bin/env bash
# Runs the feature tests in three parts at the same time, each on its own
# database. Under the race detector every password takes seconds, and in one part
# the suite passes the limit of 10 minutes of go test.
#
# The last part runs whatever the others leave out, so no test is ever lost.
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

part -test.run '^Test[A-C]'
part -test.run '^Test[D-R]'
part -test.skip '^Test[A-R]'

failed=0
for i in "${!pids[@]}"; do
  wait "${pids[$i]}" || failed=1
  cat "$logs/$i.log"
done

echo "Feature tests: $(cat "$logs"/*.log | grep -c '^--- PASS: ') passed," \
  "$(cat "$logs"/*.log | grep -c '^--- FAIL: ' || true) failed," \
  "$(cat "$logs"/*.log | grep -c '^--- SKIP: ' || true) skipped."
exit "$failed"
