# Core MKT

Open-source, multi-tenant ERP for marketing agencies with a white-label Client Portal and modular architecture. Built with Go, PostgreSQL Row-Level Security (RLS), and React.

> **Status:** Early foundation (Milestone 0). Architecture decisions (`docs/adr/`, `v1.2`) and the Design System (`docs/design-system.md`, `v1.0`) are locked and ready for core implementation.

## Vision & Core Principles

- **Operational Calm:** Inspired by precision desktop tools—neutral achromatic surfaces, strict 4-level attention budgeting, no false urgency, and tabular data alignment.
- **Behind-the-Curtains Client Portal:** Agencies operate internally while exposing curated visibility to clients via a strict **logical AND** transparency matrix (`active module` AND `portal policy` AND `role permission` AND `client_visible` with ancestral consistency), plus passwordless **Guest Links** (`/g/*`) and read-only **Portal Preview**.
- **Defense-in-Depth Multi-Tenancy:** Domain-based tenant resolution (`both`, `agency_only`, `portal_only`), PostgreSQL 16+ forced **Row-Level Security (RLS)** via transaction-scoped `set_config(..., true)`, intra-agency `Data Scope`, and least-privilege runtime database roles (`erp_app` vs. `erp_migrator`).
- **Modular by Design (`modules.yaml`):** Domain modules and regional Country Packs compile cleanly into a single immutable binary through a strict public **ERP Module SDK** (`sdk/`), while third-party proprietary integrations connect via `/api/v1/*` (OpenAPI 3.1), scoped outbound/inbound webhooks, and sandboxed `iframe` widgets.
- **Global & Accessible:** English source i18n (ICU MessageFormat), multi-currency grouping (ISO 4217 + integer minor units), full structural RTL support with isolated LTR physical surfaces for creative media, and WCAG AA automated OKLCH white-label contrast calibration.

## Technology Stack

| Layer | Technology |
| --- | --- |
| **Backend** | Go + Laravel Go (`go.laravel.com v0.4.0`) |
| **Database** | PostgreSQL 16+ (Forced RLS, schema isolation `framework` / `core` / `mod_*` / `pack_*`) |
| **Frontend** | React + TypeScript + Inertia + Vite (`@core-mkt/ui-kit`, self-hosted Inter & JetBrains Mono, Lucide icons) |
| **Extensibility** | Go Module SDK (`sdk/`), Level 2A ESM runtime bridge (`/runtime/*.js`), Level 2B `iframe sandbox`, OpenAPI 3.1 + Webhooks |
| **Distribution** | Single multi-role Docker image (`app`, `worker`, `scheduler`, `migrate`) built from `modules.yaml` |

## Documentation

- **Architecture Decision Records (ADRs `v1.2`):** [`docs/adr/README.md`](./docs/adr/README.md)
  - [ADR-01 — Tenancy, Global Identity & Client Portal](./docs/adr/0001-tenancy-identity-and-client-portal.md)
  - [ADR-02 — Core Data Model, RLS & Migrations](./docs/adr/0002-core-data-model.md)
  - [ADR-03 — Module Contract, SDK & Docker Build (`modules.yaml`)](./docs/adr/0003-module-sdk-and-build-pipeline.md)
  - [ADR-04 — UI Architecture, Design System, Extension Slots & i18n/RTL](./docs/adr/0004-ui-architecture-design-system-and-i18n.md)
  - [ADR-05 — Docker Infrastructure, CI/CD & AGPL-3.0 Governance](./docs/adr/0005-docker-cicd-and-agpl-governance.md)
  - [ADR-06 — Public API, Webhooks & External Apps](./docs/adr/0006-public-api-webhooks-and-external-apps.md)
  - [ADR-07 — Tenant Secrets Vault, Active Media Security, White-Label Email & Operations](./docs/adr/0007-tenant-secrets-active-media-email-and-operations.md)
  - [Amendments Log (`EM-01` to `EM-37`)](./docs/adr/amendments-log.md)
- **Design System (`v1.0`):** [`docs/design-system.md`](./docs/design-system.md)

## Repository Roadmap

1. **Milestone 0 (Current):** Governance, ADRs (`v1.2`), Design System (`v1.0`), Laravel Go `v0.4.0` bootstrap, local dev stack, and CI architectural regression gates.
2. **Milestone 1 — Core Foundation:** Tenancy/domain middleware, `core` schema migrations + RLS, global identity/RBAC/Data Scope, Portal Preview, Guest Links, Secrets Vault (AEAD), and `@core-mkt/ui-kit` 3 Shells.
3. **Milestone 2 — Pilot Modules:** `creative_approvals`, `projects`, and `retainers` validating all 7 Official UI Archetypes and the Module SDK certification gates.

## Contributing & Governance

We welcome contributions aligned with our architectural invariants. Please read:

- [`CONTRIBUTING.md`](./CONTRIBUTING.md) — Development guidelines, ADR process, and CLA requirements
- [`GOVERNANCE.md`](./GOVERNANCE.md) — Decision-making, module trust tiers, and release policy
- [`CODE_OF_CONDUCT.md`](./CODE_OF_CONDUCT.md) — Community standards
- [`SECURITY.md`](./SECURITY.md) — Private vulnerability reporting

## License

Core MKT is licensed under the **GNU Affero General Public License v3.0 (AGPL-3.0)**. See [`LICENSE`](./LICENSE) and [`NOTICE`](./NOTICE) for details.

- Modifications to Core MKT and Go domain modules compiled into the binary via `modules.yaml` are subject to AGPL-3.0 compatibility.
- Independent **External Apps** communicating solely over the Public API (`/api/v1/*`), Webhooks, and sandboxed `iframe` widgets may use any license, including proprietary licenses.
