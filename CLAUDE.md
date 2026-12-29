# CLAUDE.md — Core MKT Instructions for Claude Code

@AGENTS.md

## Claude Code Quick Reference

- **Primary Architecture & Rules:** Always follow `AGENTS.md`, `docs/adr/README.md` (`ADR_01.md`–`ADR_08.md`, `v1.2`), `docs/adr/amendments-log.md` (`EM-01`–`EM-100`), and `docs/design-system.md` (`v1.0`).
- **Laravel Go Framework Skills:** Reference `.agents/skills/` for Laravel Go (`v0.5.0`) conventions, but **Core MKT ADRs and `docs/design-system.md` always take precedence** over generic starter template defaults.
- **Hard Guardrails (Never Violate):**
  1. Never import `internal/core/...` from `sdk/` or `modules/`.
  2. Never change `go.laravel.com v0.5.0` in `go.mod` unless explicitly tasked with a framework upgrade PR.
  3. Never use `SET LOCAL app.* = $1`; always use `rls.WithTenantTx` (`SELECT set_config($1, $2, true)`).
  4. Never create tables in `public`; use `framework`, `core`, `mod_<slug>`, or `pack_<region>` with `ENABLE` + `FORCE ROW LEVEL SECURITY`.
  5. Never hardcode color literals (`#hex`, `rgb`, `hsl`, `oklch`) outside `web/ui-kit/tokens.css`, never use `!important`, and never use physical RTL-breaking Tailwind classes (`ml-*`, `mr-*`, `left-*`, `right-*`, `text-left`, `text-right`) outside `.rtl-physical-surface`.
  6. Never add `<script type="importmap">` inline; keep `/runtime/*.js` + `window.__ERP_HOST__` and `external: [/^\/vendor\//]` in `vite.config.ts`.
  7. Write all code, comments, identifiers, commits, and source translation keys (`en`) in **English**.
- **Required Checks Before Finishing Any Task:**
  - `make lint`
  - `go test -race -v -count=1 ./sdk/... ./internal/core/... ./tests/arch/...` (or `make test-arch` when PostgreSQL 16 is running)
  - `make certify` after a change in `modules/` or `sdk/`
  - `npm run types:check`, `npm run lint`, `npm run i18n:check`, `npm test` and `npm run build`
