# Contributing to Durapay

Thanks for helping improve this reference payment pipeline.

## Before you start

- Read the [README](README.md) and [docs/payment-scenarios.md](docs/payment-scenarios.md).
- Follow the [Code of Conduct](CODE_OF_CONDUCT.md).
- For security issues, use [SECURITY.md](SECURITY.md) instead of a public issue.

## Development setup

**ls first:** run `make` or `make ls` to list targets (default Make goal).

```bash
make ls
cp .env.example .env
make up
make migrate
make test
make test-bdd
```

Optional:

```bash
make lint
make test-e2e   # stack must be up
```

See `make ls` for the full target list.

## Workflow

1. Fork the repository and create a branch from `main` (or `master`).
2. Prefer branch names like `feature/...`, `fix/...`, or `docs/...`.
3. Keep changes focused; match existing Go style and package layout.
4. Add or update tests for behavior changes.
5. Run `make test` and `make test-bdd` before opening a PR.
6. Open a pull request using the template; describe **why** and how you verified.

## Guidelines

- Do not commit `.env`, binaries under `bin/`, Terraform state, or real credentials.
- Local/demo defaults stay demo-only; do not harden them into “production secrets” inside example overlays.
- Errors from storage/repos should propagate to handlers; keep logging JSON-oriented as in the rest of the project.
- Prefer clear, small PRs over large unrelated refactors.

## Questions

Use GitHub Discussions or Issues (bug / feature templates) for non-security questions.
