#!/usr/bin/env bash
set -euo pipefail

SCAN_DIRS=()
[ -d "web" ] && SCAN_DIRS+=("web")
[ -d "modules" ] && SCAN_DIRS+=("modules")

if [ ${#SCAN_DIRS[@]} -eq 0 ]; then
  echo "No UI directories to scan."
  exit 0
fi

echo "[1/3] Checking hardcoded color literals outside web/ui-kit/tokens.css (ADR-04 Gate 1)..."
COLOR_HITS=$(grep -rnE '(#[0-9a-fA-F]{3,8}([^0-9a-fA-F]|$)|(^|[^a-zA-Z0-9_-])(rgb|rgba|hsl|hsla|oklch)\()' \
  --include='*.ts' --include='*.tsx' --include='*.css' \
  --exclude='tokens.css' \
  "${SCAN_DIRS[@]}" 2>/dev/null || true)
if [ -n "$COLOR_HITS" ]; then
  echo "ERROR: Hardcoded color literals found outside web/ui-kit/tokens.css:"
  echo "$COLOR_HITS"
  exit 1
fi

echo "[2/3] Checking !important usage in UI kit and modules (ADR-04 Gate 1)..."
IMPORTANT_HITS=$(grep -rn '!important' \
  --include='*.ts' --include='*.tsx' --include='*.css' \
  "${SCAN_DIRS[@]}" 2>/dev/null || true)
if [ -n "$IMPORTANT_HITS" ]; then
  echo "ERROR: !important is forbidden in UI kit and modules:"
  echo "$IMPORTANT_HITS"
  exit 1
fi

echo "[3/3] Checking physical RTL-breaking utility classes outside rtl-physical-surface (ADR-04 Gate 2)..."
RTL_HITS=$(grep -rnE '(^|[^a-zA-Z0-9_-])((ml|mr|pl|pr|left|right|border-l|border-r)-([0-9a-zA-Z]+|\[[^]]+\])|text-(left|right)([^a-zA-Z0-9_-]|$))' \
  --include='*.ts' --include='*.tsx' \
  "${SCAN_DIRS[@]}" 2>/dev/null | grep -v 'rtl-physical-surface' || true)
if [ -n "$RTL_HITS" ]; then
  echo "ERROR: Physical direction classes detected (use logical ms-/me-/ps-/pe-/start-/end-/text-start/text-end):"
  echo "$RTL_HITS"
  exit 1
fi

echo "OK: All Design System & RTL static gates passed."
