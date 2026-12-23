#!/usr/bin/env bash
set -euo pipefail

MODULE='github.com/adrianofreires/core-mkt'
FRAMEWORK='go.laravel.com'

# check_deps <forbidden import path> <message> <package pattern>...
# Reads the real dependency graph, including indirect and test imports. A text search misses a
# forbidden package that arrives through an allowed one.
check_deps() {
  local forbidden="$1" message="$2" graph hits
  shift 2
  # Assigned separately so that a `go list` failure stops the script instead of passing the gate.
  graph=$(go list -deps -test -f '{{.ImportPath}}{{range .Imports}} {{.}}{{end}}' "$@")
  hits=$(awk -v forbidden="$forbidden" '
    function matches(path) { return path == forbidden || index(path, forbidden "/") == 1 }
    !matches($1) { for (i = NF; i > 1; i--) if (matches($i)) print "  " $1 " imports " $i }
  ' <<<"$graph" | sort -u)
  if [ -n "$hits" ]; then
    echo "ERROR: $message"
    echo "$hits"
    exit 1
  fi
}

echo "[1/4] Checking SDK single-gate boundary (ADR-03)..."
check_deps "$MODULE/internal/core" "sdk/ and modules/ must not depend on internal/core. Modules use sdk/ only." ./sdk/... ./modules/...

echo "[2/4] Checking RLS set_config invariant (EM-34: no parameterized SET LOCAL)..."
if grep -rnE 'SET[[:space:]]+LOCAL[[:space:]]+app\.' --include='*.go' --exclude-dir=node_modules . 2>/dev/null; then
  echo "ERROR: Parameterized SET LOCAL app.* detected. Use SELECT set_config(..., \$1, true) instead (EM-34)."
  exit 1
fi

echo "[3/4] Checking that sdk/, modules/ and internal/core/ do not depend on the framework (ADR-08)..."
check_deps "$FRAMEWORK" "sdk/, modules/ and internal/core/ must not depend on $FRAMEWORK." ./sdk/... ./modules/... ./internal/core/...

echo "[4/4] Checking pinned Laravel Go baseline in go.mod (EM-37 / ADR-08)..."
if ! grep -qE 'go\.laravel\.com[[:space:]]+v0\.5\.0([[:space:]]|$)' go.mod; then
  echo "ERROR: go.mod does not pin go.laravel.com v0.5.0 (ADR-08). Framework upgrades require a dedicated ADR/regression PR."
  exit 1
fi

echo "OK: All Go architecture boundaries passed."
