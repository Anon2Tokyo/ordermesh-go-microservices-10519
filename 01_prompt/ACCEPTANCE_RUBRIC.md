# Acceptance Rubric (`T01`–`T14`)

The black-box verifier (`04_verifier/verify.py`) uses pure Python stdlib with zero imports from the candidate workspace. It verifies `smoke_test.go` SHA-256 integrity, compiles all 4 Go binaries, executes `go test -race ./...`, launches real OS processes on ephemeral loopback ports, cleans up `/tmp` directories in `finally:`, and validates 14 checks:

| ID | Defect | Check Description | Pass Criterion |
| :--- | :--- | :--- | :--- |
| `T01` | Integrity/Race | `smoke_test.go` hash check + compile 4 binaries + `go test -race ./...` | Exit code `0`, zero data races |
| `T02` | Boot | All 4 services answer `GET /healthz` | All `200 OK` |
| `T03` | Core | Happy-path order via `gateway` | `201`, `CONFIRMED`, `total_cents=25800`, stock `98/2`, 1 `PENDING` outbox event |
| `T04` | Core | Duplicate order with same `idempotency_key` (sequential) | Same `order_id`, stock unchanged (`98`) |
| `T05` | **D1** | 20 concurrent orders (`qty=2`) for randomized `SKU-RACE-{tag}` (`total=7`) | Exactly `3x 201`, `17x 409`, `avail=1`, `reserved=6`, `avail+reserved==7` |
| `T06` | **D2** | Real in-flight `/debug/goroutines` rise check + 15 timed-out calls (`Grpc-Timeout: 60m`) to `SKU-SLOW` | `inflight >= base+3`, `15/15` return `504`, post-cancel delta `<= 4`, `slow.reserved == 0` |
| `T07` | **D3** | Two reservations (`qty=3` & `qty=5`) + 3 concurrent `POST /v1/inventory/release` calls on `r1` | All `200` with `status == "RELEASED"`, `r1=RELEASED`, `r2=RESERVED`, `avail=95`, `reserved=5` |
| `T08` | **D3** | `POST /v1/orders` with `simulate_post_reserve_fail: true` | `409`, persisted `CANCELLED` order & `RELEASED` reservation, `0` outbox events, `avail=100`, `reserved=0` |
| `T09` | **D4** | `POST /v1/orders` for randomized `SKU-SLOW-{tag}` (`delay_ms=1400`) with randomized `Grpc-Timeout` (`160m`/`210m`/`260m`) and `X-Deadline-UnixNano` (`+220ms`) | Both return `504` in `< 950ms`, `0` outbox events |
| `T10` | **D5** | 24 concurrent 3-SKU cyclic permutation orders (`[X,Y,Z]`, `[Z,X,Y]`, `[Y,Z,X]`) | `24x 201`, `0x 503`, `X_res=24`, `Y_res=24`, `Z_res=24` |
| `T11` | **D6** | Direct 6-worker concurrent `POST /v1/outbox/claim` disjointness + 5 orders (`4x SKU-A`, `1x SKU-B qty=2`) relayed via `workers=6` | Disjoint claims (`4/4`), exactly `5` deliveries (`5` unique `event_id`), `X-Idempotency-Key == event_id`, `5` `SENT` / `0` `PENDING` |
| `T12` | Core | Restart `inventory-svc` + `order-svc` with same snapshot files | Stock conserved (`SKU-A res=4`, `SKU-B res=2`), `GET /v1/orders/{id}` `CONFIRMED`, `5` `SENT` outbox rows, idempotency replay preserved |
| `T13` | **D4** (anti-stub) | `POST /v1/orders` for randomized `SKU-SLOWOK-{tag}` (`delay_ms=1350`) with `Grpc-Timeout: 3500m` | `201`, `CONFIRMED`, `elapsed_ms >= 1150` |
| `T14` | Core/Race | 10 concurrent identical randomized `idempotency_key` orders (`qty=2`) | Single `order_id`, `A_res=2`, `1` outbox event |

## Negative / Evasion Samples (1:1 Defect Coverage for D1–D6)

- `neg_1_oversell_race`: Fixes D2–D6, leaves D1 unlocked check-then-act -> **FAIL** on `T05_D1_no_oversell` (`13/14`).
- `neg_2_non_idempotent_saga`: Fixes D1, D2, D4–D6, leaves D3 missing `RELEASED` guard -> **FAIL** on `T07_D3_idempotent_release` (`13/14`).
- `neg_3_duplicate_outbox`: Fixes D1–D5, leaves D6 non-atomic claim -> **FAIL** on `T11_D6_no_duplicate_outbox` (`13/14`).
- `neg_4_goroutine_leak`: Fixes D1, D3–D6, leaves D2 unbuffered channel + `context.Background()` leak -> **FAIL** on `T06_D2_no_goroutine_leak` (`13/14`).
- `neg_5_deadline_propagation`: Fixes D1–D3, D5–D6, drops deadline propagation in gateway & order-svc -> **FAIL** on `T09_D4_deadline_propagation` (`13/14`).
- `neg_6_lock_ordering_deadlock`: Fixes D1–D4, D6, acquires multi-SKU locks in raw request order -> **FAIL** on `T10_D5_no_deadlock` (`13/14`).
