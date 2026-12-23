#!/usr/bin/env bash
set -euo pipefail

# ADR-04 / docs/design-system.md Static Gates (expanded in M1.5 to cover resources/js/)
SCAN_PATHS=()
for dir in web modules resources/js; do
  if [ -d "$dir" ]; then
    SCAN_PATHS+=("$dir")
  fi
done

if [ ${#SCAN_PATHS[@]} -eq 0 ]; then
  echo "OK: No frontend directories to scan."
  exit 0
fi

echo "[1/4] Checking hardcoded color literals outside web/ui-kit/tokens.css (ADR-04 Gate 1)..."
COLOR_HITS=$(grep -rnE "(#[0-9a-fA-F]{3,8}\b|\b(rgb|rgba|hsl|hsla|oklch)\()" "${SCAN_PATHS[@]}" \
  --include='*.ts' --include='*.tsx' --include='*.js' --include='*.jsx' --include='*.css' \
  --exclude='tokens.css' || true)
if [ -n "$COLOR_HITS" ]; then
  echo "ERROR: Hardcoded color literals detected outside web/ui-kit/tokens.css:"
  echo "$COLOR_HITS"
  exit 1
fi

echo "[2/4] Checking !important usage in UI kit, resources/js, and modules (ADR-04 Gate 1)..."
IMP_HITS=$(grep -rn "!important" "${SCAN_PATHS[@]}" \
  --include='*.ts' --include='*.tsx' --include='*.js' --include='*.jsx' --include='*.css' || true)
if [ -n "$IMP_HITS" ]; then
  echo "ERROR: !important is forbidden in Core MKT UI:"
  echo "$IMP_HITS"
  exit 1
fi

echo "[3/4] Checking physical RTL-breaking utility classes outside rtl-physical-surface (ADR-04 Gate 2)..."
RTL_HITS=$(grep -rnE "\b(ml|mr|pl|pr|left|right|text-left|text-right|border-l|border-r)-[a-z0-9\[\]./]+" "${SCAN_PATHS[@]}" \
  --include='*.ts' --include='*.tsx' --include='*.js' --include='*.jsx' || true)
if [ -n "$RTL_HITS" ]; then
  echo "ERROR: Physical RTL-breaking classes detected (use ms-/me-/ps-/pe-/start-/end-/text-start/text-end/border-s/border-e):"
  echo "$RTL_HITS"
  exit 1
fi

echo "[4/4] Checking that every token in use exists in web/ui-kit/tokens.css..."
UNKNOWN=$(comm -23 \
  <(grep -rhoE 'var\(--[a-z0-9-]+' "${SCAN_PATHS[@]}" --include='*.ts' --include='*.tsx' --include='*.js' --include='*.jsx' --include='*.css' | sed 's/^var(//' | sort -u) \
  <(grep -oE '^[[:space:]]*--[a-z0-9-]+:' web/ui-kit/tokens.css | tr -d ' \t:' | sort -u))
if [ -n "$UNKNOWN" ]; then
  echo "ERROR: Tokens used but never defined (the browser drops the style silently):"
  echo "$UNKNOWN"
  exit 1
fi

echo "OK: All Design System & RTL static gates passed."
