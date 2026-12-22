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

Core MKT is currently in pre-`1.0` active foundation development. Security fixes apply directly to the `main` branch until the first tagged release.

## High-Priority Security Invariants

Reports involving any violation of the following invariants are treated as **Critical / P0**:

1. **Multi-tenant & RLS isolation:** any cross-tenant read/write or leakage across pooled database connections (`set_config(..., true)`).
2. **Portal Transparency Matrix:** exposing `internal_only` records, leaking child items under an `internal_only` parent, returning `403` instead of `404` for unauthorized records, or allowing mutations while `is_preview = true`.
3. **Guest Links (`/g/*`):** exposing client metadata on `GET` before human confirmation, exceeding `allowed_actions`, or bypassing optional email OTP.
4. **Active Media & CSP:** XSS execution via uploaded attachments (`.svg`, `.pdf`, `.html`) or violation of strict `script-src 'self'` CSP.
5. **Webhooks & Secrets Vault:** SSRF to internal/metadata networks, `Data Scope` bypass in webhook fan-out, or plaintext secret exposure from `core.tenant_secrets`.
