#!/usr/bin/env bash
set -euo pipefail

echo "[1/3] Checking SDK single-gate boundary (ADR-03)..."
if grep -rn 'core-mkt/internal/core' sdk/ modules/ 2>/dev/null; then
  echo "ERROR: Direct import of internal/core detected outside core! Modules must import sdk/ only."
  exit 1
fi

echo "[2/3] Checking RLS set_config invariant (EM-34: no parameterized SET LOCAL)..."
if grep -rnE 'SET[[:space:]]+LOCAL[[:space:]]+app\.' --include='*.go' internal/ sdk/ modules/ handlers/ services/ 2>/dev/null; then
  echo "ERROR: Parameterized SET LOCAL app.* detected. Use SELECT set_config(..., \$1, true) instead (EM-34)."
  exit 1
fi

echo "[3/3] Checking pinned Laravel Go baseline in go.mod (EM-37)..."
if ! grep -qE 'go\.laravel\.com[[:space:]]+v0\.4\.0([[:space:]]|$)' go.mod; then
  echo "ERROR: go.mod does not pin go.laravel.com v0.4.0 (EM-37). Framework upgrades require a dedicated ADR/regression PR."
  exit 1
fi

echo "OK: All Go architecture boundaries passed."
