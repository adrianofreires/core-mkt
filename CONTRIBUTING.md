# Contributing to Core MKT

**Core MKT is proprietary ([`LICENSE`](./LICENSE)).** Running, copying, or changing the code needs written permission of the owner, so talk to them in an issue before you write any code.

Thank you for your interest in **Core MKT**. Because this project is a multi-tenant ERP with strict security, isolation, and UI consistency guarantees, please review the architecture guidelines before opening a Pull Request.

## Before You Start

1. **Read the Architecture & Design System:**
   - [`docs/adr/README.md`](./docs/adr/README.md) — All 8 ADRs (`v1.2`) and amendments (`EM-01` to `EM-89`)
   - [`docs/design-system.md`](./docs/design-system.md) — "Operational Calm" principles, tokens, 3 Shells, and 7 Archetypes
2. **English-First Repository:** All code, identifiers, comments, commits, PRs, ADR titles/docs going forward, and source translation keys (`en`) must be written in **English**. Regional translations (e.g., `pt-BR`) live exclusively in `lang/` i18n files.
3. **Respect the Code of Conduct:** Participation is governed by [`CODE_OF_CONDUCT.md`](./CODE_OF_CONDUCT.md).

## Contributor License Agreement (CLA)

Before your first Pull Request can be merged, you must accept the applicable CLA:

- **Individual contributors:** [`legal/CLA-INDIVIDUAL.md`](./legal/CLA-INDIVIDUAL.md)
- **Contributing on behalf of a company/organization:** [`legal/CLA-CORPORATE.md`](./legal/CLA-CORPORATE.md)

## Non-Negotiable Engineering Rules

Every PR is checked by automated CI gates (ADR-03, ADR-04, ADR-05):

- **SDK Single Gate:** Domain modules must only import `github.com/adrianofreires/core-mkt/sdk`. Importing `internal/core` directly is prohibited and enforced by Go's `internal/` boundary and CI linters.
- **Certification Gates:** Every module passes `make certify`. [`docs/modules.md`](./docs/modules.md) explains how to create one, and [`docs/gateways.md`](./docs/gateways.md) how to connect a payment service.
- **Database Isolation & RLS:**
  - Never use `SET LOCAL app.current_tenant_id = $1` with parameterized queries; always use transaction-scoped `SELECT set_config(..., $1, true)` (`EM-34`).
  - Never create tables in `public`; framework tables reside in `framework`, core tables in `core`, and module tables in `mod_<slug>` with `ENABLE` + `FORCE ROW LEVEL SECURITY`.
  - No cross-module SQL `JOIN`s or foreign keys; use `core.entity_links`, SDK service interfaces, or `core.outbox_events`.
- **Design System & RTL:**
  - Never hardcode hex/RGB/HSL/OKLCH colors or `!important` outside the central token file.
  - Always use logical CSS/Tailwind properties (`ms-*`, `me-*`, `start-*`, `end-*`, `text-start`) except inside explicitly annotated `/* rtl-physical-surface */` blocks for creative media.
  - Level 2A hybrid widgets must externalize React and `@core-mkt/ui-kit` to `/runtime/*.js` (`EM-36`) and stay within the bundle budget (`50 KB` gzip warning / `150 KB` gzip block).
- **Framework Baseline:** Updates to `go.laravel.com` (`v0.5.0`), `pgx`, Vite, or React must be isolated in dedicated PRs and pass all 4 architectural regression tests (`EM-37`).

## Pull Request Workflow

1. For structural changes, open an ADR PR first (see [`docs/adr/README.md`](./docs/adr/README.md)).
2. After cloning or pulling, run `npm ci` and `npm run build`: `node_modules/` and `public/build/` are never committed.
3. Create a focused branch from `main` (e.g., `feat/core-rls-middleware`, `fix/portal-preview-header`, `docs/adr-0008`).
4. Use [Conventional Commits](https://www.conventionalcommits.org/) (`feat:`, `fix:`, `docs:`, `refactor:`, `test:`, `chore:`, `ci:`).
5. Include unit and integration tests covering tenant isolation, Portal/Preview behavior, and i18n/RTL where applicable.
6. Open a Pull Request describing the **what**, **why**, and **verification steps**.

## Security Issues

Never report security bugs in public issues or PRs. See [`SECURITY.md`](./SECURITY.md) for private reporting via GitHub Security Advisories.
