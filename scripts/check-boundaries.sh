#!/usr/bin/env bash
set -euo pipefail

echo "[1/4] Checking SDK single-gate boundary (ADR-03)..."
if grep -rn 'core-mkt/internal/core' sdk/ modules/ 2>/dev/null; then
  echo "ERROR: Direct import of internal/core detected outside core! Modules must import sdk/ only."
  exit 1
fi

echo "[2/4] Checking RLS set_config invariant (EM-34: no parameterized SET LOCAL)..."
if grep -rnE 'SET[[:space:]]+LOCAL[[:space:]]+app\.' --include='*.go' internal/ sdk/ modules/ handlers/ services/ 2>/dev/null; then
  echo "ERROR: Parameterized SET LOCAL app.* detected. Use SELECT set_config(..., \$1, true) instead (EM-34)."
  exit 1
fi

echo "[3/4] Checking that sdk/ and internal/core/ do not depend on the framework (ADR-08)..."
if grep -rnE '"go\.laravel\.com(/|")' --include='*.go' sdk/ internal/core/ 2>/dev/null; then
  echo "ERROR: sdk/ and internal/core/ must not import go.laravel.com."
  exit 1
fi

echo "[4/4] Checking pinned Laravel Go baseline in go.mod (EM-37 / ADR-08)..."
if ! grep -qE 'go\.laravel\.com[[:space:]]+v0\.5\.0([[:space:]]|$)' go.mod; then
  echo "ERROR: go.mod does not pin go.laravel.com v0.5.0 (ADR-08). Framework upgrades require a dedicated ADR/regression PR."
  exit 1
fi

echo "OK: All Go architecture boundaries passed."
