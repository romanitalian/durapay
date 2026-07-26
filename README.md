<p align="center">
  <img src="docs/logo/DURAPAY-LOGO.png" alt="Durapay — Reliable payments. Durable workflows." width="42%" />
</p>

<p align="center">
  <a href="https://github.com/romanitalian/durapay/actions/workflows/ci.yml"><img src="https://github.com/romanitalian/durapay/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
  <a href="https://go.dev/dl/"><img src="https://img.shields.io/badge/Go-1.25-00ADD8?logo=go&logoColor=white" alt="Go 1.25" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-yellow.svg" alt="License: MIT" /></a>
</p>

Example order/payment pipeline using [DBOS Transact Golang](https://github.com/dbos-inc/dbos-transact-golang):
durable workflows on PostgreSQL, NATS, OpenAPI + gRPC, full observability, Cognito JWT, EKS-ready.

> **Disclaimer:** Durapay is a **reference / example** application. It is **not** a production payment processor or PSP. Use it to learn durable payment pipelines; do not process real money with the included mock PSP.

## Why

Payment pipelines fail mid-flight: worker dies after charge, NATS blips, notify retries. Most stacks pick one of:

| Approach | Typical pain |
|----------|----------------|
| Ad-hoc queues + cron | Manual saga state, easy double-charge, hard resume |
| Temporal / Cadence / Step Functions | Extra cluster/runtime, ops surface, another datastore |
| “Just Postgres jobs” | You reinvent checkpoints, exactly-once, and recovery |

**This project** uses [DBOS Transact](https://github.com/dbos-inc/dbos-transact-golang): durable workflows as ordinary Go functions, checkpoints in **the same PostgreSQL** you already run for orders. Kill the worker mid-payment (`make chaos`) — it resumes from the last step; charge uses idempotency key `pay:{order_id}` so you do not double-bill.

On top of that it is a **production-shaped reference**, not a toy workflow demo: REST OpenAPI + gRPC, NATS events, circuit breaker, Cognito JWT, Prometheus/Loki/Tempo/Grafana, Mailhog, compose parity, and EKS/Terraform path — so you can copy the pattern into a real payment domain without bolting observability and APIs on later.

Full scenarios: [docs/payment-scenarios.md](docs/payment-scenarios.md).

## Quick start (local)

**ls first:** run `make` (or `make ls`) to list all targets before anything else. That is the default Make goal.

### Docker Compose

```bash
make ls
cp .env.example .env
make up
make migrate
make test
```

- API (via Nginx): http://localhost:18080
- Admin: http://localhost:18082 (local login `admin@local` / `admin`)
- Grafana: http://localhost:13000
- OpenAPI: http://localhost:18080/openapi.yaml
- Mailhog: http://localhost:8025

### Kubernetes (kind)

Requires an existing kind cluster and `kubectl` context (default cluster name `notify` → context `kind-notify`).

```bash
make k8s-up      # stop stack, rebuild, apply, wait, port-forward (:18081 api, :18082 admin)
make k8s-status
make k8s-down    # stops port-forward and deletes overlay
```

Optional foreground re-attach: `make k8s-pf`.

See [docs/plan.md](docs/plan.md) for architecture and decisions.  
Full payment scenarios (happy path, charge failure, chaos resume, validation): [docs/payment-scenarios.md](docs/payment-scenarios.md).

## Payment pipeline

`POST /v1/orders` persists a `pending` order and enqueues durable workflow `OrderPayment` on queue `payments`. The worker runs seven checkpointed steps through mock charge, NATS `orders.paid`, and notify fanout, ending in `completed`.

```mermaid
sequenceDiagram
  participant Client
  participant Nginx
  participant API as api
  participant PG as Postgres
  participant Worker as dbos_worker
  participant Pay as Mock_PSP
  participant NATS
  participant Alert as alerts

  Client->>Nginx: POST /v1/orders
  Nginx->>API: forward
  API->>PG: INSERT pending
  API->>PG: Enqueue OrderPayment
  API-->>Client: 202 order_id workflow_id
  Worker->>PG: ValidateOrder ReserveInventory
  Worker->>Pay: ChargePayment pay order_id
  Worker->>PG: MarkOrderPaid
  Worker->>NATS: orders.paid
  Worker->>Alert: NotifyFanout
  Worker->>PG: CompleteOrder
```

| Status | Meaning |
|--------|---------|
| `pending` | Saved; workflow starting |
| `reserved` | Inventory mock reserved |
| `paid` | Charge OK; `payment_id` set |
| `notifying` | Email / SMS / push |
| `completed` | Success |
| `failed` | Enqueue, reserve, or charge failed |

```bash
# Create (AUTH_DISABLED=true in local compose)
curl -sS -X POST http://localhost:18080/v1/orders \
  -H 'Content-Type: application/json' \
  -d '{"customer_id":"cust-1","amount_cents":2500,"email":"buyer@example.com"}'

# Poll until status is completed
curl -sS "http://localhost:18080/v1/orders/${ORDER_ID}"
```

## Durability guarantees

A **durable workflow** is a multi-step process whose progress survives crashes: each step is checkpointed in Postgres; after a restart the worker resumes from the last incomplete step (try `make chaos`).

Postgres is used twice: application data (`orders`, `payment_charges`, …) and DBOS workflow checkpoints — no separate Temporal/Cadence cluster.

| Mechanism | In this project | How |
|-----------|-----------------|-----|
| Resume after crash | yes | DBOS step checkpoints; completed steps are not re-run |
| Anti-duplication (charge) | yes | Idempotency key `pay:{order_id}` + `payment_charges` (`ON CONFLICT DO NOTHING`) |
| End-to-end exactly-once | no — **at-least-once + idempotent** | A step may run again after a crash; charge is safe because of the key |
| Automatic retry / backoff policy | no | Failed charge → order `failed`; no custom step maxAttempts/backoff |
| Manual retry | yes | Admin **Retry** on `failed` re-enqueues `OrderPayment` |
| Circuit breaker | yes | Mock PSP opens after repeated failures |

**Do it once for money** means idempotent charge, not a guarantee that the step function never executes twice. Durable means **progress is not lost**; safe money means **retries must be idempotent**.

## Screenshots

### Admin — Orders

![Admin Orders](docs/screenshots/admin-orders.png)

### Admin — Order detail

![Admin Order detail](docs/screenshots/admin-orders-pending.png)

### Admin — Feature flags

![Admin Feature flags](docs/screenshots/admin-feature-flags.png)

### Grafana

![Grafana](docs/screenshots/grafana.png)

### Mailhog

![Mailhog](docs/screenshots/mailhog.png)

### Prometheus

![Prometheus](docs/screenshots/prometheus.png)

## Make targets

Default goal is **`ls`** (`make` ≡ `make ls` ≡ `make help`) — list targets first.

| Target | Description |
|--------|-------------|
| `ls` / `help` | List available make targets (default) |
| `up` / `down` | Start/stop docker-compose stack |
| `k8s-up` / `k8s-down` | Fresh restart (down+build+load+apply+pf) / stop pf + delete overlay |
| `k8s-status` / `k8s-logs` / `k8s-pf` | Status, logs (`APP=api`), foreground port-forward |
| `test` | Unit tests |
| `test-bdd` | Godog BDD |
| `test-e2e` | End-to-end against compose |
| `migrate` | Run golang-migrate |
| `lint` | golangci-lint |
| `chaos` | Worker-kill recovery check |
| `proto` | Generate gRPC stubs |

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). By participating, you agree to the [Code of Conduct](CODE_OF_CONDUCT.md).

To report a vulnerability, follow [SECURITY.md](SECURITY.md).

## License

MIT — see [LICENSE](LICENSE).

Suggested GitHub topics: `go`, `dbos`, `postgres`, `payments`, `nats`, `observability`.
