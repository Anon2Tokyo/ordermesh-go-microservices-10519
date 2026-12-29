# OrderMesh — Go Microservices Bugfix Benchmark (ClawHunt `#19532`)

**OrderMesh** is a complete, offline-reproducible Go microservice bugfix benchmark covering 6 expert-level concurrency, timeout propagation, Saga compensation, deadlock avoidance, and transactional outbox defects across 4 live microservices (`gateway`, `order-svc`, `inventory-svc`, `outbox-relay`).

## Important Runtime & Architecture Disclosure

To guarantee **100% offline clean-room reproducibility** without Docker daemons, external module downloads, or third-party database services:
- The executable benchmark runs on **pure Go standard library (`go 1.19+`, compatible with Go `1.22+`)** with zero external `go.mod` dependencies.
- Inter-service RPC uses **HTTP/JSON carrying standard `Grpc-Timeout` and `X-Deadline-UnixNano` deadline headers** (propagated end-to-end across `gateway -> order-svc -> inventory-svc`).
- Durable state uses **atomic JSON snapshot files** matching the reference relational schema (`deploy/migrations/001_schema.sql` for PostgreSQL 16).
- `deploy/docker-compose.yml`, `deploy/migrations/001_schema.sql`, and `Dockerfile` are included as production-equivalent reference topology artifacts; the automated verifier runs the compiled Go binaries directly as real OS processes over loopback TCP.

## Repository Layout

- `01_prompt/TASK.md` — Problem statement, defect contract, and concurrency invariants.
- `01_prompt/ACCEPTANCE_RUBRIC.md` — Exact `T01`–`T14` black-box rubric.
- `02_initial_workspace/` — Starter Go 1.19+ workspace (passes smoke test, fails all 6 defect checks + concurrent idempotency).
- `03_reference_solutions/solution_a/` — Reference Solution A: canonical Mutex + lexicographic sorted lock ordering + context-aware buffered channel + idempotent release state machine + per-key idempotency lock + atomic `PENDING -> IN_FLIGHT -> SENT` outbox.
- `03_reference_solutions/solution_b/` — Reference Solution B: distinct Single-Writer Actor goroutine with per-command typed buffered result channels (lock-free serialization by construction) + synchronous cancellable HTTP handler + graceful `Close()`.
- `04_verifier/verify.py` — Pure Python stdlib black-box verifier (`T01`–`T14`, zero candidate imports, cleans up `/tmp`).
- `04_verifier/neg_samples/` — 6 targeted single-defect regression samples covering D1–D6 (`neg_1_oversell_race`, `neg_2_non_idempotent_saga`, `neg_3_duplicate_outbox`, `neg_4_goroutine_leak`, `neg_5_deadline_propagation`, `neg_6_lock_ordering_deadlock`).
- `05_evidence/VERIFICATION_MATRIX.md` — Verbatim live execution matrix logs.
- `TASK_SPEC_AND_ALIGNMENT.md`, `PROVENANCE.md`, `LICENSE`, `uniqueness_check.json`.

## Quick Run

```bash
python3 04_verifier/verify.py --workspace 02_initial_workspace                  # Expected: FAIL (starter defects + crash)
python3 04_verifier/verify.py --workspace 03_reference_solutions/solution_a     # Expected: PASS (14/14)
python3 04_verifier/verify.py --workspace 03_reference_solutions/solution_b     # Expected: PASS (14/14)
python3 04_verifier/verify.py --workspace 04_verifier/neg_samples/neg_1_oversell_race            # Expected: FAIL (13/14)
python3 04_verifier/verify.py --workspace 04_verifier/neg_samples/neg_2_non_idempotent_saga      # Expected: FAIL (13/14)
python3 04_verifier/verify.py --workspace 04_verifier/neg_samples/neg_3_duplicate_outbox         # Expected: FAIL (13/14)
python3 04_verifier/verify.py --workspace 04_verifier/neg_samples/neg_4_goroutine_leak           # Expected: FAIL (13/14)
python3 04_verifier/verify.py --workspace 04_verifier/neg_samples/neg_5_deadline_propagation     # Expected: FAIL (13/14)
python3 04_verifier/verify.py --workspace 04_verifier/neg_samples/neg_6_lock_ordering_deadlock   # Expected: FAIL (13/14)
```
