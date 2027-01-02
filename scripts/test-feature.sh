#!/usr/bin/env bash
# Runs the feature tests in small groups, four at the same time. Each group has a process and a database of its own, and
# whoever finishes one takes the next.
#
# The groups are small for two reasons. What runs by itself, such as the reminders, looks at every agency of the
# database, so a test gets slower with each one that ran before it in the same database. And the limit of time is of one
# group: it stops a test that hangs, and never a suite that only grew.
#
# CI also divides the suite among machines: PART=2/5 runs the second fifth of the tests. Without it, all of them run.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."

PART="${PART:-1/1}"
if ! [[ "$PART" =~ ^([1-9][0-9]*)/([1-9][0-9]*)$ ]] || ((BASH_REMATCH[1] > BASH_REMATCH[2])); then
  echo "PART is the number of the part and how many there are, such as 2/5, not '$PART'." >&2
  exit 1
fi
machine="${BASH_REMATCH[1]}"
machines="${BASH_REMATCH[2]}"

logs="$(mktemp -d)"
trap 'rm -rf "$logs"' EXIT

# The race detector watches this code, the framework, and every library, but not the cryptography of Go: hashing
# passwords there took more than a third of the time of CI, and has no goroutines to watch.
go test -race -gcflags='crypto/...=-race=false' -c -o "$logs/feature.test" ./tests/feature

(cd tests/feature && "$logs/feature.test" -test.list .) | grep '^Test' |
  awk -v part="$machine" -v parts="$machines" 'NR % parts == part - 1' >"$logs/tests"
total="$(wc -l <"$logs/tests")"
groups=$(((total + 7) / 8))
for ((i = 0; i < groups; i++)); do
  awk -v i="$i" -v groups="$groups" 'NR % groups == i' "$logs/tests" | paste -sd '|' >"$logs/$i.group"
done

export logs
failed=0
# shellcheck disable=SC2016 # The group expands the variables, and not this line.
seq 0 $((groups - 1)) | xargs -P 4 -I{} bash -c '
  cd tests/feature && exec "$logs/feature.test" -test.v -test.count=1 -test.timeout=10m -test.run "^($(cat "$logs/{}.group"))\$" >"$logs/{}.log" 2>&1
' || failed=1
for ((i = 0; i < groups; i++)); do
  cat "$logs/$i.log"
done

echo "Feature tests: $(cat "$logs"/*.log | grep -c '^--- PASS: ') passed," \
  "$(cat "$logs"/*.log | grep -c '^--- FAIL: ' || true) failed," \
  "$(cat "$logs"/*.log | grep -c '^--- SKIP: ' || true) skipped."
if [ "$(cat "$logs"/*.log | grep -cE '^--- (PASS|FAIL|SKIP): ')" -ne "$total" ]; then
  echo "Some feature tests did not run." >&2
  failed=1
fi
exit "$failed"
