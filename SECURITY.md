# Security policy

NoEMR stores clinical data. Treat any vulnerability that could expose patient
data, API keys or tenant keys, or break tenant isolation, as serious.

## Reporting a vulnerability

Do not open a public issue. Report privately through GitHub:
**Security → Report a vulnerability** on this repository (private vulnerability
reporting). Include the affected component, version or commit, reproduction
steps and impact. Do not include real patient data; use synthetic data.

Expect an acknowledgement within 5 working days. Fixes are released with an
advisory once a patched version is available.

## Scope

In scope: this repository's code, migrations, prompts, ontology and container
images (Dockerfiles), in particular:
- tenant isolation (row-level security, `pkg/db.WithTenant`)
- the encryption layer (`pkg/vault`) and key handling
- authentication of the platform API and MCP server (API keys, scopes, operator tokens)
- webhook delivery (signatures, requests into private networks)
- PHI leaking into logs, caches, the message bus or error messages
- prompt injection that causes cross-patient or cross-tenant data access

Out of scope: vulnerabilities in third-party services (model providers, cloud
platforms), in clients built on the platform, and in deployments you operate;
report those to their owners.

## Supported versions

The latest release and the latest commit on `main` receive security fixes.
