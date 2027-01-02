# Core MKT

Multi-tenant ERP for marketing agencies with a white-label Client Portal and modular architecture. Built with Go, PostgreSQL Row-Level Security (RLS), and React.

> **Status:** Alpha (`0.5.0-alpha`). An agency can install it on its own server, sign in with a second factor, invite the team, manage roles, register clients and contacts, and run its projects and tasks, with hours, templates, and workflows. It has daily backups and a tested restore. It also has files, the brand of each client, versions and approval of pieces, announcements, notifications in the browser, the Client Portal, contracts, from the text to the signature by a personal link, and the first part of the finances: accounts, credit cards, entries, and the profit of each month. **The Client Portal stays closed to real clients until a specialized company reviews the security, and nobody outside the project has done it yet.** The finances do not charge clients yet. Keep a copy of the backups outside the server.

## Vision & Core Principles

- **Operational Calm:** Inspired by precision desktop tools—neutral achromatic surfaces, strict 4-level attention budgeting, no false urgency, and tabular data alignment.
- **Behind-the-Curtains Client Portal:** Agencies operate internally while exposing curated visibility to clients via a strict **logical AND** transparency matrix (`active module` AND `portal policy` AND `role permission` AND `client_visible` with ancestral consistency), plus passwordless **Guest Links** (`/g/*`) and read-only **Portal Preview**.
- **Defense-in-Depth Multi-Tenancy:** Domain-based tenant resolution (`both`, `agency_only`, `portal_only`), PostgreSQL 16+ forced **Row-Level Security (RLS)** via transaction-scoped `set_config(..., true)`, intra-agency `Data Scope`, and least-privilege runtime database roles (`erp_app` vs. `erp_migrator`).
- **Modular by Design (`modules.yaml`):** Domain modules and regional Country Packs compile cleanly into a single immutable binary through a strict public **ERP Module SDK** (`sdk/`), while third-party proprietary integrations connect via `/api/v1/*` (OpenAPI 3.1), scoped outbound/inbound webhooks, and sandboxed `iframe` widgets.
- **Global & Accessible:** English source i18n (ICU MessageFormat), multi-currency grouping (ISO 4217 + integer minor units), full structural RTL support with isolated LTR physical surfaces for creative media, and WCAG AA automated OKLCH white-label contrast calibration.

## Technology Stack

| Layer | Technology |
| --- | --- |
| **Backend** | Go + Laravel Go (`go.laravel.com v0.5.0`) |
| **Database** | PostgreSQL 16+ (Forced RLS, schema isolation `framework` / `core` / `mod_*` / `pack_*`) |
| **Frontend** | React + TypeScript + Inertia + Vite (`@core-mkt/ui-kit`, self-hosted Inter & JetBrains Mono, Lucide icons) |
| **Extensibility** | Go Module SDK (`sdk/`), Level 2A ESM runtime bridge (`/runtime/*.js`), Level 2B `iframe sandbox`, OpenAPI 3.1 + Webhooks |
| **Distribution** | Single multi-role Docker image (`app`, `worker`, `scheduler`, `migrate`) built from `modules.yaml` |

## Documentation

- **Architecture Decision Records (ADRs `v1.2`):** [`docs/adr/README.md`](./docs/adr/README.md)
  - [ADR-01 — Tenancy, Global Identity & Client Portal](./docs/adr/ADR_01.md)
  - [ADR-02 — Core Data Model, RLS & Migrations](./docs/adr/ADR_02.md)
  - [ADR-03 — Module Contract, SDK & Docker Build (`modules.yaml`)](./docs/adr/ADR_03.md)
  - [ADR-04 — UI Architecture, Design System, Extension Slots & i18n/RTL](./docs/adr/ADR_04.md)
  - [ADR-05 — Docker Infrastructure, CI/CD & Governance](./docs/adr/ADR_05.md)
  - [ADR-06 — Public API, Webhooks & External Apps](./docs/adr/ADR_06.md)
  - [ADR-07 — Tenant Secrets Vault, Active Media Security, White-Label Email & Operations](./docs/adr/ADR_07.md)
  - [ADR-08 — Laravel Go Version & Upgrade Policy](./docs/adr/ADR_08.md)
  - [Amendments Log (`EM-01` to `EM-126`)](./docs/adr/amendments-log.md)
- **How to create a module:** [`docs/modules.md`](./docs/modules.md) ([em português](./docs/modules.pt-BR.md))
- **How to connect a payment service:** [`docs/gateways.md`](./docs/gateways.md) ([em português](./docs/gateways.pt-BR.md))
- **Design System (`v1.0`):** [`docs/design-system.md`](./docs/design-system.md)

## Local Development

Requires Go, Node.js 22+, and Docker.

```bash
cp .env.example .env
make stack-up                  # PostgreSQL with the least-privilege roles, Redis, a storage of files, Mailpit
go run . key:generate          # Fills APP_KEY in .env
go run . vault:key             # Prints the master key: paste it after VAULT_KEYS= in .env
make migrate                   # Applies framework and Core migrations as erp_migrator
npm ci && npm run build
go run . agency:create --name "My agency" --domain agency.localhost --owner-name "Ana" --owner-email ana@example.com
go run . user:password --domain agency.localhost --email ana@example.com   # Prints the password to sign in
go run .                       # http://agency.localhost:8000
```

Always use `erp:migrate` (`make migrate`). The framework's own `migrate` command does not know the Core tables. In production, set `DATABASE_MIGRATION_URL` only on the job that runs migrations, never on `app` or `worker`.

Each agency answers on its own domain, and any other host gets a 404, including `localhost`. `agency:create` trusts the operator about the domain, needs `DATABASE_CONTROL_URL`, and accepts `--locale`, `--timezone`, `--currency`, and `--country`.

`GET /up` tells that the process is alive. `GET /ready` tells that it can serve: until the database has every migration of the binary, all other requests get a 503. Behind a reverse proxy, set `TRUSTED_PROXIES`.

### E-mail

Password recovery and invitations need e-mail and a running worker (`queue:work`, which `npm run dev` also starts). With `MAIL_MAILER=log`, the links appear in the worker's log, which only works in local development. To read them in Mailpit at `http://127.0.0.1:8025`, set `MAIL_MAILER=smtp`. In production, fill in the `MAIL_*` variables with any SMTP provider and check them with `mail:test --to you@example.com`. Without a service, the screens say that the installation does not send e-mails.

### Second factor

Owners, and everyone whose role holds a dangerous permission, set up an authenticator app the first time they sign in. It is optional for the rest of the team. Each agency has its own, as with the password. Someone who lost the app signs in with a recovery code. Someone who lost both asks whoever manages the team, who removes it on the Team page. When nobody can, such as for the only owner, use `user:reset-two-factor --domain <domain> --email <e-mail>` on the server. Both go to the audit trail.

### Team and roles

A new agency has three roles: owner, administrator, and team member. The agency can change the last two and create others. Nobody can give a permission they do not have, or change their own access, and only owners can change owners, so an agency always keeps one.

`VAULT_KEYS` encrypts these secrets in the database. If it is lost, everyone needs that command, so keep a copy outside the server, and never next to a backup of the database. To change the key, put the new one first, keep the old ones after a comma, and run `vault:rotate`, which moves every secret to the new key and can stop and start again. The installation guide has each step.

### Docker image

`docker build -t core-mkt .` builds one image for every role. It runs as an unprivileged user and works with a read-only file system. The command picks the role: `serve` (default), `queue:work`, `schedule:work`, `erp:migrate --force`, `agency:create`, `agency:portal-domain`, `user:password`, `user:reset-two-factor`, `vault:key`, `vault:check`, or `mail:test`. To install it on a real server, with HTTPS and backups, follow [`docs/install.md`](./docs/install.md) ([em português](./docs/install.pt-BR.md)). If the server already has Portainer and Traefik, follow [`docs/install-portainer.md`](./docs/install-portainer.md) ([em português](./docs/install-portainer.pt-BR.md)). [`docs/backups.md`](./docs/backups.md) ([em português](./docs/backups.pt-BR.md)) says how to keep the keys, test a backup, and recover.

## Repository Roadmap

1. **Milestone 0 (done):** Governance, ADRs, Design System, framework bootstrap, and CI architectural gates.
2. **Milestone 1 (done):** Core schema with forced RLS, domain tenancy, RBAC and Data Scope, Portal Preview, Guest Links, Secrets Vault, and the 3 Shells, as tested libraries.
3. **Milestone 2 (done), `0.1.0-alpha`:** The running application: single migration command, team login with second factor, invitations, clients and contacts, English and Portuguese, and installation with Docker, HTTPS, and backup.
4. **Milestone 3 (done), `0.2.0-alpha`:** Domain modules on the ERP Module SDK, and the first one: projects and tasks, with subtasks, stages, boards, import from other tools, comments, notices, hours, templates, and workflows. Every module passes seven certification gates.
5. **Milestone 4A, `0.3.0-alpha`:** What every next module will use: custom fields, automations that come ready, templates of e-mails, search, holidays, dark theme, the pages of clients and of the team in tabs, the module Brazil, and a role of its own in the database for each module. The vault of accounts of clients is written and comes off: an artificial intelligence reviewed its security, no specialized company did, and whoever answers for the server decides to turn it on. The milestone closes after the agency uses it for two weeks.
6. **Milestone 4B, `0.4.0-alpha`:** Files, the brand of each client, versions with comments on the image, approval by the client in the portal or by a link, projects and tasks in the portal, passwords that the client sends, announcements, and notifications in the browser. The milestone closes after a specialized company reviews the security, what it finds of critical or high is fixed, and real clients approve pieces for a month.
7. **Milestone 5A, `0.5.0-alpha`:** The companies of the agency, a catalog of services, and contracts: text with templates and PDF, adjustment, addendum, renewal, and end, projects and pieces from what was agreed, signature by a personal link or registered by hand, and contracts in the portal. The module Brazil searches the price indices. Signing by a link starts off in each agency. The milestone closes after the agency has every active contract in the system, one real contract signed in each way, and a lawyer reviews both ways and the phrase that people accept.
8. **Next:** finance.

## Contributing & Governance

Contributions from outside need an agreement with the owner first. Please read:

- [`CONTRIBUTING.md`](./CONTRIBUTING.md) — Development guidelines, ADR process, and CLA requirements
- [`GOVERNANCE.md`](./GOVERNANCE.md) — Decision-making, module trust tiers, and release policy
- [`CODE_OF_CONDUCT.md`](./CODE_OF_CONDUCT.md) — Community standards
- [`SECURITY.md`](./SECURITY.md) — Private vulnerability reporting

## License

**Core MKT is proprietary. The code is public to read, and it is not open source.** [`LICENSE`](./LICENSE) has the terms, and [`NOTICE`](./NOTICE) the parts made by others.

- **You may** read the code, link to it, report problems, and fork it inside GitHub, as its terms allow.
- **You may not** install, run, copy, change, distribute, or sell it, or offer it as a service, without written permission.
- **Earlier versions**, such as the releases `0.1.0-alpha` and `0.2.0-alpha`, were published under the AGPL-3.0 and stay under it.
- Independent **External Apps** that only use the Public API (`/api/v1/*`), Webhooks, and sandboxed `iframe` widgets may have any license.
