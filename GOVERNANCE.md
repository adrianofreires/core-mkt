# Project Governance

This document defines how **Core MKT** is maintained, how architectural decisions are made, and how modules are classified and released.

## 1. Roles

- **Project Lead / Benevolent Maintainer (`@adrianofreires`):** Holds final decision authority on project direction, architecture, security policy, releases, and trademark usage (`NOTICE`).
- **Maintainers:** Trusted contributors with commit/review privileges who enforce ADR compliance, security invariants, and code quality.
- **Contributors:** Anyone submitting Pull Requests, bug reports, translations, documentation, or external modules.

## 2. Architectural Decision Process (ADRs)

Core MKT is governed by Architecture Decision Records stored in [`docs/adr/`](./docs/adr/README.md).

Any structural change affecting:
- `internal/core/` or `sdk/` public contracts,
- Core database schemas (`core.*`) or RLS policies,
- The Client Portal transparency model or Guest Links,
- The Design System token contract (`docs/design-system.md`) or UI Archetypes,
- Licensing, build pipelines (`modules.yaml`), or security boundaries

**must** be proposed via a new ADR (`docs/adr/000N-<short-title>.md`) or an explicit amendment in `docs/adr/amendments-log.md` and approved before implementation PRs are merged.

## 3. Licensing & Contributor License Agreement (CLA)

- **Repository License:** proprietary (`LICENSE`, `EM-80`). The code is public to read. Earlier versions were published under the AGPL-3.0 and stay under it.
- **CLA Requirement:** All external contributors must accept the versioned **Individual CLA** (`legal/CLA-INDIVIDUAL.md`) or **Corporate CLA** (`legal/CLA-CORPORATE.md`) before a Pull Request can be merged. This lets the owner license the whole of Core MKT.
- *Note:* CLA documents are maintained in `legal/` and are subject to formal legal review prior to opening the repository to external PRs.

## 4. Module Trust Tiers

Modules listed in the Core MKT ecosystem follow four explicit trust tiers:

| Tier | Description | Level 2A Native Widgets Allowed? |
| --- | --- | --- |
| **Core** | Built-in foundation (`internal/core/`, `sdk/`, `@core-mkt/ui-kit`) | Yes |
| **Official** | First-party domain modules and Country Packs maintained under Core MKT | Yes |
| **Verified Community** | Third-party modules audited against all 7 SDK Certification Gates | Yes (audited) |
| **Community** | Unaudited third-party modules | Declarative (Level 1) only; external apps must use Level 2B (`iframe sandbox`) |

## 5. Versioning & Deprecation Policy

- Core MKT and `sdk/` follow **Semantic Versioning (SemVer)**.
- Breaking changes to public SDK contracts or `/api/v1/*` endpoints require a deprecation notice of at least one `minor` release before removal in a `major` release.
- Destructive database changes follow the **Expand & Contract** pattern across two consecutive releases (ADR-02 / ADR-05).
