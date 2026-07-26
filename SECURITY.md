# Security Policy

## Supported versions

This repository is a **reference / example** payment pipeline. Only the latest commit on `main` (or `master`) receives security attention.

## Reporting a vulnerability

Please **do not** open a public GitHub issue for security vulnerabilities.

Prefer one of:

1. [GitHub private security advisory](https://github.com/romanitalian/durapay/security/advisories/new) for this repository
2. Email the maintainer via the address listed on the [GitHub profile](https://github.com/romanitalian) if advisories are unavailable

Include:

- Description of the issue and impact
- Steps to reproduce (PoC if possible)
- Affected component (API, worker, admin, deploy, etc.)

You should receive an acknowledgment within a few days. We will coordinate a fix and disclosure timeline when appropriate.

## Out of scope

The following are **expected** for local/demo setups and are not vulnerabilities:

- Default credentials in `.env.example` and `deploy/k8s/overlays/local/` (for example `admin@local` / `admin`, DB user `durapay`/`durapay`)
- `AUTH_DISABLED=true` in local compose
- Mock PSP behavior and demo-only secrets in the local Kubernetes overlay

Production deployments must replace all defaults, enable real authentication, and never reuse local secrets.
