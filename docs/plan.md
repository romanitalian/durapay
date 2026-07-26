# Durapay: Order/Payment Pipeline Example

## Goal

Scaffold a production-shaped **example** app demonstrating [dbos-transact-golang](https://github.com/dbos-inc/dbos-transact-golang) durable workflows for an **order → payment → notify** pipeline, cloud-first on **AWS (EKS + RDS + ALB)**, with local **docker-compose** parity.

## Locked decisions

| Area | Choice |
|------|--------|
| Domain | Order / payment pipeline |
| Messaging | NATS (`nuts` = NATS) |
| Cloud | EKS + RDS Postgres + ALB |
| Auth | JWT / OIDC via Cognito |
| IaC | Terraform (EKS, RDS, ALB, IAM, Secrets Manager) |
| CI/CD | GitHub Actions |
| Secrets | AWS Secrets Manager + External Secrets Operator |
| Migrations | **golang-migrate** |
| Logs | **Loki** (+ Grafana); CloudWatch as AWS fallback export |
| Metrics | Prometheus + OpenTelemetry |
| Tracing | **Tempo** (Grafana stack); X-Ray optional later |
| Feature flags | Interface + no-op/local stub (optional provider later) |
| HTTP gateway | Nginx |
| APIs | REST OpenAPI + gRPC |

## Domain workflow (DBOS)

```mermaid
sequenceDiagram
  participant Client
  participant Nginx
  participant API as api_service
  participant DBOS as dbos_worker
  participant PG as Postgres_RDS
  participant NATS
  participant Pay as payment_provider_mock
  participant Alert as alert_adapters

  Client->>Nginx: POST /v1/orders
  Nginx->>API: JWT validated
  API->>PG: persist order
  API->>DBOS: RunWorkflow OrderPayment
  DBOS->>PG: checkpoint steps
  DBOS->>Pay: charge (step)
  DBOS->>NATS: publish OrderPaid
  DBOS->>Alert: email_sms_push steps
  API-->>Client: 202 + workflow_id
```

**Durable steps (exactly-once / resume-on-crash):**
1. `ValidateOrder`
2. `ReserveInventory` (mock)
3. `ChargePayment` (mock PSP; idempotent key = `pay:{order_id}`)
4. `MarkOrderPaid`
5. `PublishNATS` (`orders.paid`)
6. `NotifyFanout` — email / SMS / push (adapters; local = Mailhog/SNS-mock/log)
7. `CompleteOrder`

Queues: `payments`, `notifications` via `dbos.RegisterQueue`.

Scenario details and sequence diagrams: [payment-scenarios.md](payment-scenarios.md).

## Repo layout

```
cmd/api/              # REST + gRPC entry
cmd/worker/           # DBOS Launch + queue consumers
internal/
  domain/             # order, payment entities
  workflow/           # DBOS workflows/steps
  handler/            # HTTP + gRPC (errors handled here)
  repo/               # Postgres repos (errors bubble up)
  nats/               # pub/sub
  alert/              # email, sms, push adapters
  auth/               # Cognito JWT middleware (authMW)
  ratelimit/
  circuitbreaker/
  featureflag/
  telemetry/          # OTel metrics/traces, JSON logs
api/openapi/          # OpenAPI 3 spec (source of truth)
api/proto/            # gRPC protobufs
migrations/           # golang-migrate SQL
deploy/
  docker/             # Dockerfiles
  compose/            # local docker-compose
  k8s/                # manifests / kustomize
  terraform/          # EKS, RDS, ALB, IAM, secrets
  nginx/
monitoring/           # Grafana dashboards, Prometheus rules, Loki/Tempo, alerts
docs/plan.md
Makefile
.github/workflows/
```

## Go conventions (project MUST)

- No `panic` in app code; no `reflect` / `runtime` / generics / `%w`
- Use `any` not `interface{}`
- Suffixes: `RQ` / `RS` / `MW`
- JSON structured logging
- Repo errors bubble; handlers map to HTTP/gRPC status
- String building via `strings.Builder` (simple log lines: `fmt.Sprintf`)
- Unit tests: DB mocked

## Local stack (docker-compose)

Services: `api`, `worker`, `postgres`, `nats`, `nginx`, `prometheus`, `loki`, `tempo`, `grafana`, `mailhog` (email), mock SMS/push stubs.

`Makefile` targets: `up`, `down`, `test`, `test-bdd`, `test-e2e`, `migrate`, `lint`, `openapi`, `proto`, `chaos`.

## AWS / k8s

- Terraform: VPC, EKS, RDS Postgres, ALB Ingress, IAM IRSA, Secrets Manager, Cognito user pool
- External Secrets → k8s secrets (DB URL, Cognito, NATS creds)
- Deployments: `api`, `worker`; Nginx Ingress; probes `/healthz`, `/readyz`
- HPA optional later

## Observability & alerts

- OTel SDK → Prometheus metrics + Tempo traces
- Grafana: app + DBOS workflow dashboards
- Alertmanager / Grafana alerts → email, SMS (SNS), push (stub/FCM adapter)
- Chaos: kill worker mid-payment; assert DBOS resume + no double-charge (idempotency)

## Testing strategy

| Layer | Tool |
|-------|------|
| Unit (TDD) | `testing` + mocks for repo/PSP/NATS |
| BDD | Godog (Gherkin): place order → paid → notified |
| e2e | Compose + HTTP/gRPC against real Postgres/NATS |
| Chaos | Scripted worker kill + workflow recovery assert |

## Auth & resilience

- Cognito JWT validation MW on REST/gRPC
- Rate limit (token bucket) + circuit breaker around payment step / outbound HTTP
- Feature flag interface (default: all on)

## CI/CD (GitHub Actions)

- `lint` → `unit` → `bdd` → build images → (optional) compose e2e
- On `main`: push ECR, terraform plan/apply (manual approve for apply)

## Implementation phases

1. **Docs + skeleton** — `docs/plan.md`, module, Makefile, compose, migrations
2. **Core domain + DBOS workflow** — order/payment, worker, TDD
3. **APIs** — OpenAPI REST + gRPC, Nginx, auth MW
4. **NATS + alerts** — publish + notification steps
5. **Observability** — OTel, Prometheus, Loki, Tempo, Grafana, alerts
6. **Resilience** — rate limit, circuit breaker, probes, chaos tests
7. **BDD + e2e** — Godog + compose e2e
8. **AWS** — Terraform + k8s manifests + External Secrets + GH Actions

## Out of scope (v1)

- Real PSP / real FCM production keys
- Multi-region / DR
- X-Ray (Tempo first)
- Full feature-flag SaaS integration
