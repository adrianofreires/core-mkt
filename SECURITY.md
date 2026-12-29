# Security Policy

Security and tenant isolation are core architectural invariants of **Core MKT**. We appreciate responsible disclosure of any potential vulnerability.

## Reporting a Vulnerability

**Please do not open public GitHub Issues or Pull Requests for security vulnerabilities.**

Report vulnerabilities privately using GitHub's native **Private Vulnerability Reporting** tool:

- **Report privately:** https://github.com/adrianofreires/core-mkt/security/advisories/new

### What to Include

To help us reproduce and fix the issue quickly, please include:

- Affected component (`core`, `sdk`, `web`, API, webhook relay, or specific module).
- Clear reproduction steps or a minimal proof of concept.
- Potential impact (e.g., cross-tenant leak, RLS bypass, Portal visibility leak, Guest Link bypass, SSRF, XSS in active media, or privilege escalation).
- Environment details (commit SHA, version, PostgreSQL version, deployment mode `single_tenant` vs. `multi_tenant`).

### Response Expectations

- **Initial acknowledgment:** within 72 hours.
- **Triage & severity assessment:** within 7 days.
- **Coordinated disclosure:** we will work with you on a fix timeline and credit you in the security advisory if desired.

## Supported Versions

Core MKT is in alpha. Security fixes go to `main` and to the next release, and only the latest release is supported: there are no fixes for earlier ones.

No specialized company has reviewed the security yet. An artificial intelligence did, as part of the development, which does not replace it. Until that review, the Client Portal (`CLIENT_PORTAL`) stays closed to real clients.

## Testing Needs Permission

The [license](./LICENSE) does not let you install Core MKT, not even for a test, without written permission. Ask for it in a private report. Never test an installation that somebody uses.

## High-Priority Security Invariants

Reports involving any violation of the following invariants are treated as **Critical / P0**:

1. **Multi-tenant & RLS isolation:** any cross-tenant read/write or leakage across pooled database connections (`set_config(..., true)`).
2. **Portal Transparency Matrix:** exposing `internal_only` records, leaking child items under an `internal_only` parent, returning `403` instead of `404` for unauthorized records, or allowing mutations while `is_preview = true`.
3. **Client Portal and Guest Links (`/portal/*`, `/g/*`):** a contact who reaches anything of another client, anything internal, or anything after losing the access; exposing client metadata before human confirmation and the code; exceeding what the link allows; or changing or deleting an answer that a client gave.
4. **Active Media & CSP:** XSS execution via uploaded attachments (`.svg`, `.pdf`, `.html`) or violation of strict `script-src 'self'` CSP.
5. **Webhooks & Secrets Vault:** SSRF to internal/metadata networks, `Data Scope` bypass in webhook fan-out, or plaintext secret exposure from `core.tenant_secrets`.
6. **Vault of client accounts:** a password that leaves the server in any way other than being revealed to someone allowed, with a line in the record, or that ever comes back to the Client Portal.
7. **Files and notifications:** a file served before it is checked, or to who does not see its record, or a browser notification that says anything about what is inside.
