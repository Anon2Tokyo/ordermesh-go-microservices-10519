# OrderMesh — Distributed Order & Inventory Reservation Bugfix Challenge

You are tasked with fixing **6 concurrency, resilience, and consistency defects** in **OrderMesh**, a multi-service Go microservice system (`gateway`, `order-svc`, `inventory-svc`, `outbox-relay`).

## Architecture & Runtime

- Pure Go standard library (`go 1.19+`, zero external module dependencies — compiles and runs completely offline without Docker or external database daemons).
- Four standalone microservice binaries under `cmd/`:
  - `gateway` (`:8080`): HTTP ingress router forwarding `/v1/skus`, `/v1/inventory/*`, `/v1/orders*`, `/v1/outbox*`, and `/v1/relay/*`.
  - `inventory-svc` (`:8081`): SKU stock ledger, reservation/release endpoints, `/debug/goroutines` runtime metric, and atomic JSON snapshot persistence.
  - `order-svc` (`:8082`): Order creation Saga orchestrator, idempotency lookup, transactional outbox storage, and `/v1/outbox/{claim,ack}` endpoints.
  - `outbox-relay` (`:8083`): Concurrent worker relay delivering `PENDING` outbox events to a configurable HTTP notification sink.
- Reference production topology and PostgreSQL 16 schema are provided under `deploy/` (`docker-compose.yml`, `migrations/001_schema.sql`) plus a multi-stage `Dockerfile`.

## Baseline Check

```bash
go build ./...
go test -v ./...
```

The starter workspace compiles cleanly and passes `TestSmokeSingleOrderReserve`, but fails under concurrent load, timeouts, retries, and multi-SKU contention.

## Required Defect Fixes (6 Defects)

1. **D1 — Concurrent Overselling Race (`inventory-svc` / `internal/store`)**
   - Under concurrent `POST /v1/orders` or `POST /v1/inventory/reserve` requests targeting limited inventory (e.g., `SKU-HOT` with `total=5`), only valid available stock may be reserved. Excess requests must return HTTP `409 Conflict` (`insufficient_stock`). Invariant: `available >= 0`, `reserved >= 0`, `available + reserved == total`.
2. **D2 — Goroutine Leak on Context Cancellation (`inventory-svc` / `internal/inventory` & `internal/store`)**
   - When requests time out or are cancelled (e.g., `Grpc-Timeout: 60m` against `SKU-SLOW` with `delay_ms=1200`), requests must return HTTP `504` and worker goroutines must terminate promptly rather than blocking on unbuffered channels or ignoring `ctx.Done()`. After 15 timed-out requests, `/debug/goroutines` count delta must stay `<= 4`.
3. **D3 — Non-Idempotent Saga Compensation (`inventory-svc` / `internal/store`)**
   - Calling `POST /v1/inventory/release` multiple times for the same `reservation_id` (even with different compensation `idempotency_key` values) must only release the reserved quantity **once**, returning HTTP `200` with `reservation.status == "RELEASED"` on every call. End-to-end post-reserve failure (`simulate_post_reserve_fail: true`) must compensate stock, persist order status `CANCELLED`, and emit `0` outbox events.
4. **D4 — RPC Deadline / Timeout Propagation Failure (`gateway`, `order-svc`, `internal/rpc`)**
   - Incoming `Grpc-Timeout` (e.g., `200m`, `3S`) or `X-Deadline-UnixNano` headers must propagate across `gateway -> order-svc -> inventory-svc` via request `context.Context` and headers. A request against `SKU-SLOW` (`delay_ms=1200`) with `Grpc-Timeout: 200m` must return HTTP `504 Gateway Timeout` well before `800ms`, while a sufficient deadline (`Grpc-Timeout: 3S`) must succeed with `201 Created` (`CONFIRMED`) in `>= 1000ms`.
5. **D5 — Multi-SKU Lock-Ordering Deadlock (`internal/store`)**
   - Concurrent multi-SKU orders specifying the same SKUs in opposing orders (e.g., `[SKU-A, SKU-B]` vs `[SKU-B, SKU-A]`) must not deadlock or return `503 deadlock_detected`. All valid opposing orders must succeed (`201 Created`).
6. **D6 — Outbox Duplicate Event Delivery (`order-svc` / `internal/order`, `internal/store`, `internal/outbox`)**
   - `POST /v1/outbox/claim` must atomically transition `PENDING` events to `IN_FLIGHT` so concurrent relay workers cannot claim the same event simultaneously. When `POST /v1/relay/run` executes with multiple workers (`workers: 6`), each `PENDING` event must be delivered **exactly once** to the notification sink with header `X-Idempotency-Key: <event_id>` and acknowledged to `SENT`.

## Rules & Concurrency Invariants

- Preserve all existing public HTTP routes (including `/v1/admin/reset`), JSON request/response field names, and snapshot persistence invariants across restarts for both `inventory-svc` and `order-svc`.
- Concurrent `POST /v1/orders` requests sharing the same `idempotency_key` must produce exactly one order ID, one stock debit, and one outbox event.
- Do not modify `smoke_test.go`.
- Your solution must compile cleanly with `go build ./...` and pass `go test -race ./...` with zero data races.
