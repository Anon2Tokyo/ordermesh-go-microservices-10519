# Acceptance Rubric (`T01`–`T14`)

The black-box verifier (`04_verifier/verify.py`) uses pure Python stdlib with zero imports from the candidate workspace. It verifies `smoke_test.go` SHA-256 integrity, compiles all 4 Go binaries, executes `go test -race ./...`, launches real OS processes on ephemeral loopback ports, cleans up `/tmp` directories in `finally:`, and validates 14 checks:

| ID | Defect | Check Description | Pass Criterion |
| :--- | :--- | :--- | :--- |
| `T01` | Integrity/Race | `smoke_test.go` hash check + compile 4 binaries + `go test -race ./...` | Exit code `0`, zero data races |
| `T02` | Boot | All 4 services answer `GET /healthz` | All `200 OK` |
| `T03` | Core | Happy-path order via `gateway` | `201`, `CONFIRMED`, `total_cents=25800`, stock `98/2`, 1 `PENDING` outbox event |
| `T04` | Core | Duplicate order with same `idempotency_key` (sequential) | Same `order_id`, stock unchanged (`98`) |
| `T05` | **D1** | 20 concurrent orders for `SKU-HOT` (`total=5`) | Exactly `5x 201`, `15x 409`, `avail=0`, `reserved=5` |
| `T06` | **D2** | 15 timed-out calls (`Grpc-Timeout: 60m`) to `SKU-SLOW` | `15/15` return `504`, `/debug/goroutines` delta `<= 4` |
| `T07` | **D3** | 3 duplicate `POST /v1/inventory/release` calls | All `200` with `status == "RELEASED"`, `avail=100`, `reserved=0` |
| `T08` | **D3** | `POST /v1/orders` with `simulate_post_reserve_fail: true` | `409`, persisted `CANCELLED`, `0` outbox events, `avail=100`, `reserved=0` |
| `T09` | **D4** | `POST /v1/orders` for `SKU-SLOW` with `Grpc-Timeout: 200m` | `504` returned in `< 800ms` |
| `T10` | **D5** | 24 concurrent opposing `[A,B]` vs `[B,A]` orders | `24x 201`, `0x 503`, `A_res=24`, `B_res=24` |
| `T11` | **D6** | 4 orders + `POST /v1/relay/run` with `workers=6` | Exactly `4` deliveries (`4` unique `event_id`), `X-Idempotency-Key == event_id`, `4` `SENT` rows |
| `T12` | Core | Restart `inventory-svc` + `order-svc` with same snapshot files | Stock conserved (`A_res=4`), `4` `SENT` outbox rows persisted |
| `T13` | **D4** (anti-stub) | `POST /v1/orders` for `SKU-SLOW` with `Grpc-Timeout: 3S` | `201`, `CONFIRMED`, `elapsed_ms >= 1000` |
| `T14` | Core/Race | 10 concurrent identical `idempotency_key` orders | Single `order_id`, `A_res=1`, `1` outbox event |

## Negative / Evasion Samples

- `neg_1_oversell_race`: Fixes D2–D6, leaves D1 unlocked check-then-act -> **FAIL** on `T05` (`13/14`).
- `neg_2_non_idempotent_saga`: Fixes D1, D2, D4–D6, leaves D3 missing `RELEASED` guard -> **FAIL** on `T07` (`13/14`).
- `neg_3_duplicate_outbox`: Fixes D1–D5, leaves D6 non-atomic claim -> **FAIL** on `T11` (`13/14`).
