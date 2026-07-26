# Payment scenarios

Durable **order → payment → notify** pipeline powered by [DBOS Transact Golang](https://github.com/dbos-inc/dbos-transact-golang).

This document describes the flows that exist in the codebase today. There is **no** refund, cancel, authorize, or capture API.

## Overview

| Component | Role |
|-----------|------|
| Client | REST (via Nginx) or gRPC |
| `api` | Persist order, enqueue DBOS workflow |
| `worker` | Run durable steps on queue `payments` |
| Postgres | App tables + DBOS checkpoints |
| Mock PSP | `MockProvider.Charge` with idempotency key `pay:{order_id}` |
| NATS | Publish `orders.paid` |
| Alerts | Email (Mailhog), SMS/push stubs |

```mermaid
flowchart LR
  Client --> Nginx --> API
  API --> PG[(Postgres)]
  API -->|Enqueue OrderPayment| DBOS
  DBOS --> Worker
  Worker --> PG
  Worker --> Pay[Mock_PSP]
  Worker --> NATS
  Worker --> Alert[email_sms_push]
```

**Durable steps** (queue `payments`, workflow `OrderPayment`):

1. `ValidateOrder`
2. `ReserveInventory`
3. `ChargePayment`
4. `MarkOrderPaid`
5. `PublishNATS` (`orders.paid`)
6. `NotifyFanout`
7. `CompleteOrder`

Local compose uses `WORKFLOW_STARTER=client`: API enqueues; worker executes. Queue `notifications` is registered but unused.

## Status machine

```mermaid
stateDiagram-v2
  [*] --> pending
  pending --> reserved: ReserveInventory
  reserved --> paid: ChargePayment_then_MarkOrderPaid
  paid --> notifying: NotifyFanout
  notifying --> completed: CompleteOrder
  pending --> failed: enqueue_fail
  reserved --> failed: reserve_or_charge_fail
```

| Status | Meaning |
|--------|---------|
| `pending` | Order saved; workflow enqueued / starting |
| `reserved` | Inventory mock reserved |
| `paid` | Charge succeeded; `payment_id` set |
| `notifying` | Fanout email / SMS / push in progress |
| `completed` | Terminal success |
| `failed` | Terminal failure (enqueue, reserve, or charge) |

## Scenario A: Happy path

Create an order, wait for the worker to finish all steps, poll until `completed`.

```mermaid
sequenceDiagram
  participant Client
  participant Nginx
  participant API as api
  participant PG as Postgres
  participant Worker as dbos_worker
  participant Pay as Mock_PSP
  participant NATS
  participant Alert as alert_adapters

  Client->>Nginx: POST /v1/orders
  Nginx->>API: forward request
  API->>PG: INSERT order status pending
  API->>PG: Enqueue OrderPayment on payments
  API-->>Client: 202 order_id workflow_id status pending

  Worker->>PG: checkpoint ValidateOrder
  Worker->>PG: status reserved
  Worker->>Pay: Charge idempotency pay order_id
  Pay-->>Worker: payment_id
  Worker->>PG: status paid payment_id
  Worker->>NATS: publish orders.paid
  Worker->>PG: status notifying
  Worker->>Alert: email sms push
  Worker->>PG: status completed

  Client->>Nginx: GET /v1/orders/{id}
  Nginx->>API: forward
  API->>PG: SELECT order
  API-->>Client: 200 status completed
```

### Try it (local)

With `AUTH_DISABLED=true` (default in compose):

```bash
curl -sS -X POST http://localhost:18080/v1/orders \
  -H 'Content-Type: application/json' \
  -d '{
    "customer_id": "cust-1",
    "amount_cents": 2500,
    "currency": "USD",
    "email": "buyer@example.com",
    "phone": "+15551212",
    "device_token": "tok-1"
  }'
```

Example response (`202 Accepted`):

```json
{
  "order_id": "…",
  "workflow_id": "…",
  "status": "pending"
}
```

Poll:

```bash
curl -sS "http://localhost:18080/v1/orders/${ORDER_ID}"
```

### Expected artifacts

| Artifact | Expectation |
|----------|-------------|
| Order status | `pending` → `reserved` → `paid` → `notifying` → `completed` |
| `payment_charges` | Row with idempotency key `pay:{order_id}`, status `succeeded` |
| NATS | Event on `orders.paid`: `{order_id, payment_id, status:"paid"}` |
| Notifications | email + sms + push (email visible in Mailhog :8025) |

Covered by BDD (`test/bdd/features/order_payment.feature`) and e2e (`make test-e2e`).

## Scenario B: Charge failure

When the mock PSP fails (or the circuit breaker is open), `ChargePayment` errors and the order is set to `failed`.

```mermaid
sequenceDiagram
  participant Worker as dbos_worker
  participant PG as Postgres
  participant Pay as Mock_PSP

  Worker->>PG: ValidateOrder ok
  Worker->>PG: status reserved
  Worker->>Pay: Charge
  Pay-->>Worker: error or circuit open
  Worker->>PG: status failed
  Note over Worker: workflow returns error
```

| Cause | Behavior |
|-------|----------|
| Mock `SetFailNext` / charge error | Order → `failed`; metric label `charge_failed` (sync path) |
| Circuit breaker open | Charge returns `payment circuit open`; same `failed` path |

Steps after charge (`MarkOrderPaid`, NATS, notify, complete) do **not** run.

## Scenario C: Chaos resume (worker kill)

DBOS checkpoints each step in Postgres. Killing the worker mid-flight and restarting resumes from the last incomplete step. Charge uses idempotency key `pay:{order_id}` so a resumed `ChargePayment` does not double-charge.

```mermaid
sequenceDiagram
  participant Client
  participant API as api
  participant PG as Postgres
  participant Worker as dbos_worker
  participant Pay as Mock_PSP

  Client->>API: POST /v1/orders
  API->>PG: order pending + enqueue
  API-->>Client: 202

  Worker->>PG: checkpoint some steps
  Note over Worker: docker compose kill worker
  Worker--xWorker: process killed

  Note over Worker: compose up -d worker
  Worker->>PG: resume from last checkpoint
  Worker->>Pay: Charge with same pay order_id key
  Pay-->>Worker: existing or new success once
  Worker->>PG: status completed
  Client->>API: GET order
  API-->>Client: status completed
```

Run:

```bash
make chaos
```

Script: [`scripts/chaos_worker_kill.sh`](../scripts/chaos_worker_kill.sh) — create order → kill worker → restart → poll until `completed` (60s).

## Scenario D: Bad request vs workflow validate

Two different failure layers:

```mermaid
sequenceDiagram
  participant Client
  participant API as api
  participant PG as Postgres
  participant Worker as dbos_worker

  alt HTTP validation fail
    Client->>API: POST missing email or amount_cents less_or_eq 0
    API-->>Client: 400 Bad Request
    Note over PG: no order row
  else Enqueue fail after insert
    Client->>API: POST valid body
    API->>PG: INSERT pending
    API--xAPI: enqueue error
    API->>PG: status failed
    API-->>Client: error
  else Workflow ValidateOrder fail
    Note over Worker: amount_cents less_or_eq 0 or empty email in DB
    Worker->>PG: ValidateOrder error
    Note over Worker: status not forced to failed
  end
```

| Layer | Trigger | Client sees | Order status |
|-------|---------|-------------|--------------|
| HTTP / gRPC handler | Invalid create RQ | `400` / `InvalidArgument` | No order |
| Service enqueue | DBOS enqueue error | Error response | `failed` |
| Step `ValidateOrder` | `amount_cents <= 0` or empty email | Async (poll) | Unchanged (not set to `failed`) |

HTTP create requires `customer_id`, `amount_cents`, `email` (OpenAPI).

## API cheat sheet

Base URL (Nginx): `http://localhost:18080`  
Auth: Bearer JWT, or `AUTH_DISABLED=true` (local compose).

### REST

| Method | Path | Success |
|--------|------|---------|
| `POST` | `/v1/orders` | `202` CreateOrderRS |
| `GET` | `/v1/orders/{id}` | `200` OrderRS |

**CreateOrderRQ**

```json
{
  "customer_id": "string",
  "amount_cents": 2500,
  "currency": "USD",
  "email": "a@b.c",
  "phone": "+1…",
  "device_token": "…"
}
```

**CreateOrderRS:** `order_id`, `workflow_id`, `status`  
**OrderRS:** `id`, `customer_id`, `amount_cents`, `currency`, `status`, `email`, `workflow_id`, `payment_id`, `created_at`, `updated_at`

Spec: [`api/openapi/openapi.yaml`](../api/openapi/openapi.yaml)

### gRPC

Service `order.v1.OrderService` (port `:9090` on api; not via Nginx by default):

- `CreateOrder(CreateOrderRQ) → CreateOrderRS`
- `GetOrder(GetOrderRQ) → GetOrderRS`

Proto: [`api/proto/order/v1/order.proto`](../api/proto/order/v1/order.proto)

## Observability

| Signal | Where |
|--------|-------|
| Email | Mailhog http://localhost:8025 |
| Dashboards | Grafana http://localhost:13000 |
| Metrics | Prometheus; app metrics include `durapay_workflow_runs_total`, `durapay_payment_charges_total` |
| Traces / logs | Tempo + Loki via Grafana |

## Related

- Architecture decisions: [plan.md](plan.md)
- BDD: `test/bdd/features/order_payment.feature`
- Chaos: `make chaos`
