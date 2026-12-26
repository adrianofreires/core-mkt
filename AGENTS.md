# AGENTS.md — Core MKT Engineering & AI Agent Guide

This repository is **Core MKT** (`github.com/adrianofreires/core-mkt`), an open-source (AGPL-3.0), multi-tenant ERP for marketing agencies with a white-label Client Portal and modular architecture.

**Read this file completely before planning, editing, or generating any code.**

---

## 1. Mandatory Reading Order (Source of Truth)

Before implementing any feature, UI screen, migration, or module, inspect the relevant authoritative documents in this repository:

1. **Architecture Index & Decisions (`v1.2`):** [`docs/adr/README.md`](./docs/adr/README.md)
   - [`docs/adr/ADR_01.md`](./docs/adr/ADR_01.md) — Domain-based tenancy (`both` / `agency_only` / `portal_only`), global identity, RBAC, `Data Scope`, Client Portal transparency (**logical AND**), Portal Preview, Guest Links (`/g/*`)
   - [`docs/adr/ADR_02.md`](./docs/adr/ADR_02.md) — PostgreSQL 16+ schema isolation (`framework`, `core`, `mod_*`, `pack_*`), 26 core tables, Forced RLS (`set_config`), topological migrations, Outbox, Attachments, Notifications
   - [`docs/adr/ADR_03.md`](./docs/adr/ADR_03.md) — ERP Module SDK (`sdk/`), `module.json`, `modules.yaml`, Level 2A runtime bridge, 7 Certification Gates
   - [`docs/adr/ADR_04.md`](./docs/adr/ADR_04.md) — 3 Official Shells, 7 Declarative UI Archetypes, Extension Slots, Design System tokens, Level 2A/2B widgets, i18n (ICU) & RTL
   - [`docs/adr/ADR_05.md`](./docs/adr/ADR_05.md) — Docker multi-role topology, CI/CD, `EM-37` architectural regression suite, AGPL-3.0 + CLA governance
   - [`docs/adr/ADR_06.md`](./docs/adr/ADR_06.md) — Public API (`/api/v1/*`, OpenAPI 3.1, `Idempotency-Key`), `api_client`, Outbound Webhooks (anti-SSRF + `Data Scope`), Inbound Webhooks (`/webhooks/in/*`), Level 2B `iframe sandbox`
   - [`docs/adr/ADR_07.md`](./docs/adr/ADR_07.md) — Tenant Secrets Vault (AEAD envelope encryption), active media XSS defense, `user_sessions`/Step-Up/SSO, white-label email, quotas, PgBouncer pooling
   - [`docs/adr/ADR_08.md`](./docs/adr/ADR_08.md) — Laravel Go version and upgrade policy
   - [`docs/adr/amendments-log.md`](./docs/adr/amendments-log.md) — Amendments `EM-01` through `EM-65`
2. **Design System (`v1.0` — "Calma Operacional"):** [`docs/design-system.md`](./docs/design-system.md)
3. **Laravel Go Framework Skills:** `.agents/skills/` contains framework-specific skills for Laravel Go (`v0.5.0`). **Precedence rule:** Whenever a generic Laravel Go starter convention conflicts with Core MKT's ADRs or `docs/design-system.md` (e.g., `public` schema vs. `framework`/`core`, RLS, visual tokens, English-first naming), **Core MKT ADRs and `docs/design-system.md` always win**.

---

## 2. Current Repository State (Milestones 1 and 2 Complete)

Milestone 0 (Governance, Architecture, Bootstrap & CI) is merged and green on `main`:

- **Pinned Stack:** Go + `go.laravel.com v0.5.0`, PostgreSQL 16+ (`github.com/jackc/pgx/v5`), React + TypeScript + Inertia (`@inertiajs/react` 3.12, `@inertiajs/vite` 3.12) + Vite (`vite-plus`), Tailwind CSS.
- **Already Implemented:**
  - `sdk/` — `TenantContext`, `ActorType`, `DataScope`, `Visibility`, `IsPreview(ctx)`, `Manifest` validator, SDK interfaces (`Module`, `AttachmentAuthorizer`, `GuestResourceResolver`, `SearchProvider`, `TaxCalculator`, `InboundWebhookVerifier`, `TenantDataExporter`), deterministic `BIGINT` money helpers (`Prorate`, `Allocate`).
  - `internal/core/rls/rls.go` — `WithTenantTx` injecting all 9 transaction-scoped RLS variables via `SELECT set_config($1, $2, true)`; `WithSystemTx` for trusted Core services; `WithControlPlaneTx` for the super admin login `erp_control`.
  - `internal/core/migrator/` — Topological DAG module sorter (`requires` beats inverted timestamps; cycles rejected) + `pg_advisory_lock` runner pinned via `db.Conn(ctx)`.
  - `commands/migrate.go` — `erp:migrate`, the only command that applies the migrations of the framework, the Core, **and** the modules. It logs in with `DATABASE_MIGRATION_URL` and refuses any role that does not own the schemas.
  - `middleware/` — `SecurityHeaders` (strict CSP with a nonce), `Readiness` (`/ready`, and 503 while the database is behind), `Tenancy` (domain to agency, 404 otherwise), `RequestLog` (route pattern and `tenant_id`, never the path).
  - `commands/create_agency.go` + `internal/core/provisioning/` — `agency:create`, the operator's only way to create an agency. It needs `DATABASE_CONTROL_URL`.
  - `handlers/signin/`, `handlers/sessions/`, `middleware/session.go` + `internal/core/auth/signin.go` — sign-in per agency, sign-out, and the list of sessions (`EM-48`). Pages of the team go in the `RequireSignIn` group of `routes/web.go`, render with `page.Render`, and use `AgencyLayout`. `commands/set_password.go` — `user:password`.
  - `mails/` + `jobs/` + `handlers/passwords/`, `handlers/invitations/`, `handlers/form/` — SMTP, password recovery, and team invitations (`EM-49`). A token never goes in a path or a query: links carry it after `#`, and `useLinkToken` posts it. Security e-mails use the queue `critical-auth`. A new folder with Go code also goes in `.dockerignore`.
  - `internal/core/twofactor/` + `handlers/secondfactor/` — second factor per agency, required for roles with a dangerous permission (`EM-50`). `AuthenticateSession` returns `ErrSecondFactorPending` for whoever still owes it, and such a person is never the `Principal` of the request. A route for a sensitive action goes in a `secondfactor.RequireIdentity` group, and its screen calls it through `useIdentityCheck`. `commands/vault_key.go` — `vault:key`, for `VAULT_KEYS`, without which nothing is served.
  - `internal/core/auth/{team,roles}.go` + `handlers/team/`, `handlers/roles/` — the team and its roles (`EM-51`). Nobody gives a permission they lack, changes someone whose role holds more, or changes their own access, and only owners reach owners. Every change to memberships or roles starts with `lockTeam`, which serializes them per agency and checks the actor again: without it, two owners can remove each other. `middleware.Allow` protects the pages.
  - `internal/core/clients/` + `handlers/clients/` — clients, contacts, and who works with each client (`EM-52`). Both are `core.parties`: a client has a row in `party_roles`, and a contact has a `contact_of` row in `party_relationships`. Read and change them inside `rls.WithTenantTx`, so that the database hides what is not the person's, and answer 404 for it. Use `WithSystemTx` only to create or delete, after that check.
  - `handlers/page/sections.go` + `handlers/settings/` + `handlers/account/` + `internal/core/settings/` + `internal/core/tags/manage.go` + `resources/js/settings/` — the settings of the agency and the account of each person (`EM-65`). A page of the settings renders with `page.Settings` and `SettingsLayout`, one of the person with `AccountLayout`, and each section goes in `page.Sections`, with the permission that its route checks too. A module gets a section through `StatusEditor`, whose text `statuses_about` describes it. A form saves through `SaveBar`, which exists only while `useDraft` has changes. The brand is `core.tenants.branding`, read with `branding.Parse`: only what `DeriveAccent` calculates reaches the CSS, and `web/ui-kit/brand.ts` follows the same cases of `web/ui-kit/testdata/brand.json`. In Portuguese a role is a "função". A permission without a screen goes in `withoutScreen` of `internal/core/auth/roles.go`.
  - `internal/core/picture/` — draws again every image that someone sends, such as logos. Never keep or serve the file that came.
  - `modules.yaml` + `scripts/modules/` + `bootstrap/modules_gen.go` + `internal/core/modules/` + `handlers/modules/` — modules (`EM-56`). After changing `modules.yaml`, run `go generate ./bootstrap`. A broken module stops the application from starting. `erp:migrate` creates the module's schema, refuses a table without forced RLS or `tenant_id`, adds the restrictive policy `core_tenant_isolation` to each one, and gives new module permissions to owners only. A module is off in each agency until someone turns it on, and `Principal.Permissions` leaves out those of modules that are off, so a page of a module goes behind `middleware.RequireModule`, which answers 404. Texts come from `services.Texts(ctx)`, which has those of the modules; `i18n.Core()` has not. `tests/fixture/` has modules for tests, with `newWithModules`.
  - `sdk/resource.go` + `internal/core/modules/{resources,tx,form}.go` + `handlers/records/` + `resources/js/pages/Record{List,Form,}.tsx` + `resources/js/records/` — the screens of modules (`EM-57`). A module describes its records in an `sdk.Resource`, and the Core draws them, puts them on the menu, checks permissions, and audits: a module has no React, no routes, and no connection, only the `sdk.Tx` of the request. The policies of a module call `core.rls_in_scope(client, author, team)`, so that a data scope means the same everywhere. `rls.AsSystem` reads, inside that transaction, what the policies hide but the person may know, such as the name of a client: decide there what to reveal. Tags, codes, and the logo of a client are of the Core. A screen shows a text of a module with `moduleText`, not `t()`.
  - `sdk/{rich,checklist,document}.go` + `internal/core/paper/` + `web/ui-kit/Rich*.tsx` — rich texts, checklists, and PDF (`EM-58`). A rich text is the small HTML of `sdk.Rich`, and never what an editor writes on its own: `RichField` writes it, and `RichText` shows it. A new format goes in `sdk/rich.go`, `web/ui-kit/rich.ts`, `RichEditor.tsx`, `rich.css`, and `internal/core/paper/`. A change to a checklist is one operation, which `sdk/checklist.go` and `resources/js/records/checklists.ts` both describe.
  - `sdk/{bulk,where}.go` + `internal/core/modules/{bulk,saved}.go` + `handlers/records/bulk.go` + `resources/js/records/{RecordListing,FilterPanel,BulkDialog}.tsx` — filters, saved filters, and changes to many records (`EM-59`). A list declares its `sdk.Filter`s, its `sdk.Bulk` changes, and `Matching`, which has to choose the same records as `List`. `Bulk.Each` changes one record with the function that its own page uses, returns its name even when it refuses, and never says anything about a record that the person does not see. The check before a change runs the change and takes it back, so `Each` must not touch anything outside the transaction.
  - `sdk/board.go` + `handlers/records/board.go` + `resources/js/records/boards/` + `resources/js/pages/RecordStatuses.tsx` — Kanban, calendar, Gantt, and the statuses of each agency (`EM-60`). `Resource.Board` returns the cards of a view, with the filters of the list. A card changes through `<record>/move`, which sends what the person saw: `Save` compares it, after the lock, with `Target.Seen`, and returns `sdk.Changed`, which answers 412. The page of a record and `SetStatus` do the same, with the error `conflict` that `Conflict.tsx` shows. `useFresh` asks for the props of a page every 30 seconds: call `useHold` while the person holds something that a new answer would change. In `modules/projects`, never compare a status with a fixed list: read `statusesOf`, where only `todo` and `done` always exist, and call `takeStatus` before writing one. `sdk.Tx.WholeAgency` reaches records that the person does not see, so nothing that it reads goes to the screen.
  - `sdk/parts.go` + `handlers/records/wholes.go` + `resources/js/records/{PartsPanel,FinishDialog,IntoDialog,Offered}.tsx` + `modules/projects/parts.go` — records inside others of the same kind, such as subtasks (`EM-61`). There is one level, which the database enforces. A part keeps the project and the client of its whole, and who sees the whole sees its parts; who has only a part learns only the name of the whole, so never send its ID. The hours of a task with parts are always their sum: read `hoursField`, and count hours once in any total. Lock the whole before its parts (`lockWhole`, `lockPart`). A change that often follows another goes through `Tx.Offer`, a button that the person presses, and never happens on its own.
  - `sdk/import.go` + `internal/core/modules/imports.go` + `internal/core/directory/import.go` + `modules/projects/import.go` + `handlers/records/import.go` + `resources/js/records/import/` + `resources/js/pages/RecordImport.tsx` — bringing records from a file (`EM-62`). The browser reads the file (`read.ts`), finds what each column is (`convert.ts`), and joins the answers of the person (`prepare.ts`): the file itself never reaches the server, which checks every value again. An import is one transaction: everything or nothing. `Known`, `Save`, and `Undo` receive up to 5,000 rows, so each one does its work in a few statements, never one per row where it can be avoided, which `TestTheLargestFile` proves. After many rows, `core.count_after_import` counts the tables, because PostgreSQL plans badly until it does. A new name of a column goes in `Words` of the field, in its plain form. A new tool goes in `tools.ts` and, if only it has some column, in `MARKS` of `read.ts`.
  - `sdk/notice.go` + `internal/core/notices/` + `internal/core/modules/{events,people}.go` + `jobs/ticks.go` + `handlers/notices/` + `resources/js/notices/` + `resources/js/records/extras/` — notices, the summary of the morning, and reminders (`EM-63`). A module tells what happened with `sdk.Tx.Tell`, in the transaction of the change, and the worker delivers it. A notice never has the name of a record: `Briefs` reads it as the person who looks, so a kind of record needs it to have notices and reminders. Work that nobody asks for at the time, such as the next task of a repetition, is an `sdk.Chore`. It runs as the system with `rls.InNameOf`, in the transaction that also marks it as done, so a crash neither loses nor repeats it: keep it that way, and lock before you create. Locking a row needs its `UPDATE` policy, also for the system.
  - `sdk/repeat.go` + `modules/projects/repeats.go` + `resources/js/records/repeat.ts` — repetition of tasks and projects (`EM-63`). The rule counts from the date that it gave, not from the one that someone put off. Go and TypeScript follow the same cases of `web/ui-kit/testdata/repeat.json`.
  - `sdk/talk.go` + `internal/core/comments/` + `handlers/comments/` + `resources/js/records/comments/` + `web/ui-kit/{TalkField,TalkEditor}.tsx` — comments and mentions (`EM-64`). A kind of record has them with `sdk.Talk`, and needs `Briefs` too. The policies show a comment to nobody: `notices.Seen` first asks the module, as the person, whether they see the record, and only then the store reads or writes as the system. Never read `core.comments` without it. A mention keeps the membership, and `sdk.RichTalk` writes the name of now, so never store or trust a name that came from the browser. `sdk.Rich` turns a mention into text. When a record goes away for good, `sdk.Tx` forgets its comments with the rest.
  - `internal/core/live/` + `handlers/live/` + `resources/js/live.ts` — open pages hear of changes (`EM-63`). The server sends only the name of a module or `notices`, never data, and `useFresh` asks for the props again. `LISTEN` needs a direct connection, or the session pooling of PgBouncer. What does not go through `sdk.Tx`, such as the forms of clients, calls `live.Tell` or waits for the 30 seconds.
  - `internal/core/directory/` — the lists of clients and contacts, as resources of the Core (`module: core`), on the same screens as those of modules. Their forms and pages stay in `handlers/clients/`. A client with open work, which a module reports through `sdk.ClientWorker`, cannot be archived.
  - `modules/projects/` — projects and tasks, the first module (`EM-57`, `EM-58`, `EM-60`, `EM-61`, `EM-62`, `EM-63`, `EM-64`). Notes are private: only the author reads them, not even an owner. People of a task may change it without `projects.write`, and followers only read it. A person who does not see the project of their task learns only its name. Every change to a task starts with `lockTask`, and goes to the history with the value before and after.
  - `deploy/` + `docs/install.md` — installation on one server (`EM-53`): `deploy/core-mkt` installs, updates, backs up, and restores, and Caddy gets certificates only for domains that `middleware/certificates.go` confirms. With `--traefik-network`, `compose.traefik.yaml` and `stack.traefik.yaml` put it behind the Traefik of a Docker Swarm (`EM-54`). `deploy/stack.yaml` + `deploy/operator/core-mkt` + `docs/install-portainer.md` do the same as a stack for Portainer (`EM-55`): a change to the backup or the restore goes in both scripts. A new environment variable of the application also goes in `deploy/compose.yaml` and `deploy/stack.yaml`, and a new kind of encrypted secret in `check_vault_keys`. Each guide changes together with its version in Portuguese. `scripts/check-install.sh` proves the three ways in CI. `internal/core/version/` — the version and source link of the footer.
  - `lang/core/<locale>.json` + `internal/core/i18n/` + `middleware/locale.go` — ICU catalogs of every text (`EM-47`). Screens use `t()` and the `Intl` helpers of `web/ui-kit`; the browser loads its catalog from `/i18n/<version>/<locale>.json`. `lang/pt_BR.json` holds only the framework's own messages.
  - `Dockerfile` + `scripts/check-image.sh` — one distroless image for every role, exercised in CI.
  - `internal/core/branding/oklch.go` — Server-side OKLCH white-label contrast engine (`L >= 0.72` threshold, WCAG 2.1 AA calibration, zero-FOUC CSS variables).
  - `internal/core/runtimebridge/runtime.go` — Same-origin ESM shims (`/runtime/react.js`, `/runtime/jsx-runtime.js`, `/runtime/ui-kit.js`).
  - `web/ui-kit/tokens.css` & `web/ui-kit/runtime-host.ts` — Full "Calma Operacional" semantic token contract + `window.__ERP_HOST__` bridge.
  - `database/init/01-bootstrap.sql` & `docker-compose.yml` — Least-privilege DB roles (`erp_migrator`, `erp_app`, `erp_control`), `public` revoked, `framework`/`core` schemas, `ALTER DEFAULT PRIVILEGES`, `search_path=framework`.
  - `tests/arch/regression_test.go`, `scripts/check-boundaries.sh`, `scripts/check-design-system.sh`, `.github/workflows/ci.yml` — Automated CI gates on real PostgreSQL 16.

---

## 3. Non-Negotiable Engineering Invariants

CI will block merges that violate these rules. Do not bypass, relax, or work around them:

### Backend, Tenancy & Database
1. **SDK Single Gate (ADR-03):** Code in `sdk/` or `modules/` must **never** import `github.com/adrianofreires/core-mkt/internal/core/...`. Only the application layer (`bootstrap/`, `routes/`, `handlers/`, ...) uses the framework directly.
2. **Framework Baseline Pin (`EM-37` / ADR-08):** Keep `go.laravel.com v0.5.0` pinned in `go.mod`. Never upgrade the framework opportunistically inside a feature PR. `sdk/` and `internal/core/` never import the framework.
3. **RLS Context Injection (`EM-34`):** Never execute `SET LOCAL app.current_tenant_id = $1` (breaks `pgx` extended query prepared statements). Always use `rls.WithTenantTx` / `SELECT set_config($1, $2, true)`.
4. **Schema Isolation & Least Privilege (`EM-35`):**
   - Zero tables in `public`. Framework tables live in `framework`; Core tables in `core`; module tables in `mod_<slug>` or `pack_<region>`.
   - Runtime (`app`, `worker`) connects strictly as `erp_app` (`NOBYPASSRLS`, zero DDL). Migrations run exclusively as `erp_migrator` using `db.Conn(ctx)` + `pg_advisory_lock` on a direct Postgres connection.
   - Every tenant-owned table must enable `ENABLE ROW LEVEL SECURITY` **and** `FORCE ROW LEVEL SECURITY` with both `USING` and `WITH CHECK` policies.
   - Every new `core` table must declare who reads and writes it in `tests/arch/isolation_matrix_test.go` (`EM-42`). Policies are always `TO erp_app`, never `TO PUBLIC`.
   - `FORCE ROW LEVEL SECURITY` also hides rows from `erp_migrator`. A migration that copies or backfills tenant data must wrap it in `NO FORCE` / `FORCE` in the same transaction, or it silently changes nothing.
   - `rls.WithSystemTx` bypasses actor checks inside one tenant: use it only where no authenticated actor exists yet, or after the caller has authorized the action. An agency context without `DataScope` sees no client account (`EM-41`).
   - Business writes always run inside a transaction from `internal/core/rls`. Outside a transaction the framework retries once after a lost connection and may write twice (ADR-08).
5. **No Cross-Module SQL Joins (ADR-02 / ADR-03):** Modules communicate via SDK service interfaces, `core.entity_links`, or `core.outbox_events`.
6. **Portal Security & Anti-Leak (ADR-01 / `EM-04` / `EM-10`):**
   - Exposure requires **logical AND**: `active module` AND `portal policy enabled` AND `role permission` (or guest `allowed_actions`) AND `visibility = 'client_visible'` (including all ancestors).
   - Unauthorized or `internal_only` records must return **`404 Not Found`** (never `403`).
   - Mutations are strictly forbidden when `is_preview = true` (middleware + RLS restrictive policy), and preview must never emit read receipts, `last_seen`, notifications, or webhooks.
   - Guest Links (`/g/*`) must never expose client metadata or consume `use_count` on `GET` (anti-unfurling neutral gate first, `POST` human confirmation to establish session).
7. **Money & IDs (ADR-02):** Use UUIDv7 for business PKs, `BIGINT` minor units + ISO 4217 currency (never `FLOAT`/`DOUBLE`), UTC `TIMESTAMPTZ` for instants, `DATE` for civil dates, and keyset (cursor) pagination.

### Frontend, Design System & Security
1. **Calma Operacional Tokens Only (`docs/design-system.md` / ADR-04):**
   - Never hardcode `#hex`, `rgb()`, `rgba()`, `hsl()`, or `oklch()` outside `web/ui-kit/tokens.css`.
   - Never use `!important` in `web/` or `modules/`.
   - Base surfaces are strictly pure neutral achromatic grays (`--surface-canvas`, `--surface-base`, `--surface-subtle`, `--surface-elevated`).
   - `--status-portal` (indigo/violet) is **exclusively** reserved for the Agency <-> Client visibility boundary and Portal Preview bar. Charts use the 8 closed `--tag-*` tokens. Only a tag has a free color, which people choose: show it with `Tag`, which keeps its text readable (`EM-65`).
   - Respect the **4-Level Attention Budget**: silence by default for normal states (`internal_only` has no badge in lists; zero red notification dots on routine sidebar counters; max 1 primary button per screen/drawer/modal).
2. **Icons & Fonts:** Use **Lucide** (`stroke-width: 1.5`) and self-hosted **Inter** + **JetBrains Mono** (`tabular-nums` on all tables, money, dates, counters).
3. **Structural RTL + Physical Surface (`EM-08`):** Always use logical CSS/Tailwind properties (`ms-*`, `me-*`, `ps-*`, `pe-*`, `start-*`, `end-*`, `text-start`, `text-end`). Physical classes (`ml-*`, `mr-*`, `left-*`, `right-*`, `text-left`, `text-right`, `border-l-*`, `border-r-*`) are blocked by CI unless explicitly isolated inside `.rtl-physical-surface` (`dir="ltr"`) for creative media, coordinate pins, money, sequential codes, OTP inputs, and time-series chart axes.
4. **Strict CSP & Level 2A Runtime (`EM-36`):** Never add inline `<script type="importmap">` or `'unsafe-inline'`. Keep `build.rollupOptions.external: [/^\/vendor\//]` in `vite.config.ts` and serve shared runtime via `/runtime/*.js` backed by `window.__ERP_HOST__`.
5. **English-First Codebase & i18n:** All Go/TS identifiers, comments, commits (Conventional Commits), PRs, and source translation keys (`en`, ICU MessageFormat, `<module>.<area>.<key>`) must be in **English**. Regional translations (e.g., `pt-BR`) belong strictly in `lang/` i18n files. A new text goes into **every** `lang/core/*.json` and reaches the screen through `t()`; CI rejects fixed text and missing translations.

---

## 4. Milestone 1 Roadmap (Core Foundation, Complete)

Implement Milestone 1 in clean, independently testable vertical slices:

- **M1.1 — Core Schema Migrations & RLS Foundation:** Implement initial `core.*` tables (`tenants`, `tenant_domains`, `tenant_modules`, `users`, `roles`, `permissions`, `role_permissions`, `memberships`, `parties`, `portal_policy_definitions`, `portal_policy_values`, `audit_logs`, `outbox_events`, `user_sessions`) via `internal/core/migrator` with forced RLS and PostgreSQL 16 isolation tests.
- **M1.2 — Domain Tenancy & Request Context Middleware:** Host resolution (`both`, `agency_only`, `portal_only`), anti-spoofing `404`, out-of-scope route blocking, reserved routes, and `TenantContext` + `WithTenantTx` wiring.
- **M1.3 — Identity, RBAC, `Data Scope` & Portal Preview:** Auth + `core.user_sessions` revocation, logical-AND Portal Transparency enforcement, `core.handoff_tokens` cross-domain preview bridge, and read-only enforcement (`is_preview = true`).
- **M1.4 — Secrets Vault (AEAD) & Guest Links (`/g/*`):** Envelope encryption in `core.tenant_secrets` (with `(tenant_id, namespace, secret_key)` AAD), write-only config contract, and `core.guest_links` anti-unfurling + optional OTP flow.
- **M1.5 — 3 Official Shells & SSR White-Label (`@core-mkt/ui-kit`):** Wire `web/ui-kit/tokens.css`, `registerErpHostRuntime`, SSR OKLCH CSS injection in `resources/views/app.html` (zero FOUC), and build the **Agency Shell**, **Client Portal Shell** (with multi-brand confirmation & Portal Preview bar), and **Guest View Shell** replacing the starter `Welcome.tsx`. (Expand `scripts/check-design-system.sh` to cover `resources/js/` once starter pages are replaced.)

---

## 5. Mandatory Verification Before Committing

Run these checks locally before proposing or finalizing any commit:

```bash
make lint                                                  # Boundaries + Design System/RTL + go vet
go test -race -v -count=1 ./sdk/... ./internal/core/... ./handlers/... ./jobs/... ./mails/... ./middleware/... ./scripts/...  # Unit tests with race detector
make test-feature                                          # Application tests as erp_app on throwaway databases
go test -race -v -count=1 ./tests/arch/...                 # Full EM-37 suite (run `make test-arch` when Postgres 16 is up)
npm run types:check                                        # TypeScript
npm run i18n:check                                         # No fixed text on the screens
npm test                                                   # Frontend unit tests
npm run build                                              # Frontend bundle & /vendor/ externalization check
```

Keep commits small, atomic, and formatted with [Conventional Commits](https://www.conventionalcommits.org/) (`feat:`, `fix:`, `docs:`, `refactor:`, `test:`, `chore:`, `ci:`).
