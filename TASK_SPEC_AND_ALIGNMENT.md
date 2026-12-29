# Task Spec & Acceptance Alignment (`ClawHunt #19532`)

- **Order**: `#19532` (ref `#10519`) — `B5 Bugfix · Go Microservices · Expert`
- **Topic**: `OrderMesh` — Distributed Order & Inventory Reservation Go Microservices (6 Expert Concurrency & Consistency Defects)
- **Uniqueness**: Completely distinct language (Go), domain (order/inventory Saga + outbox), architecture (4-service loopback HTTP cluster), and defect set from all other orders; verified via SHA-256 fingerprints in `uniqueness_check.json`.

## 1-to-1 Acceptance Criteria Alignment

| Criterion | Requirement | Delivered Artifact / Proof |
| :--- | :--- | :--- |
| **AC-1** | Complete spec + starter workspace + reference solutions + verifier | `01_prompt/{TASK,ACCEPTANCE_RUBRIC}.md`, `02_initial_workspace/`, `03_reference_solutions/{solution_a,solution_b}/`, `04_verifier/verify.py` |
| **AC-2** | Independent boot & stable reproduction | Zero external Go/Python dependencies; compiles & runs offline on `go1.19.8 linux/amd64` + `Python 3.11+` stdlib on ephemeral loopback ports |
| **AC-3** | Independent black-box verifier covering function, regression, concurrency & timeout SLA | `04_verifier/verify.py` (`T01`–`T14`, zero candidate imports, SHA-256 smoke-test integrity guard, real in-flight `/debug/goroutines` rise + leak delta, latency SLA `< 950ms` & `>= 1150ms` anti-stub check) |
| **AC-4** | Incomplete/evasion fails; diverse valid solutions pass | `02_initial_workspace`: `FAIL` (`6/10` + `RUNTIME_CRASH` under concurrent defects); `neg_1..6` (1 per defect D1–D6): all `13/14 FAIL`; `solution_a` (Mutex + sorted lock order): `14/14 PASS`; `solution_b` (Single-Writer Actor channel): `14/14 PASS` |
| **AC-5** | Provenance & licensing covering AI training/evaluation | `LICENSE` (MIT + explicit AI training/fine-tuning/eval/benchmarking grant) & `PROVENANCE.md` (zero PII, zero third-party code) |

## 6 Winning-Bid Defect Commitments Alignment

| Defect | Promised Issue | Isolated Negative Sample Evidence (`05_evidence/VERIFICATION_MATRIX.md`) | Verifier Test |
| :--- | :--- | :--- | :--- |
| **D1** | Concurrent overselling race | `neg_1_oversell_race` (`13/14 FAIL`): `201=20, 409=0, avail=5, reserved=40, total=7` (starter also fails D1) | `T05_D1_no_oversell` |
| **D2** | Context cancellation goroutine leak | `neg_4_goroutine_leak` (`13/14 FAIL`): `counter_real=True (base=8, inflight=26), 504=15/15, delta=15` (starter also fails D2) | `T06_D2_no_goroutine_leak` |
| **D3** | Non-idempotent Saga compensation | `neg_2_non_idempotent_saga` (`13/14 FAIL`): `avail=101, reserved=0` on 3x concurrent release (starter also fails D3: `avail=101, reserved=-1`) | `T07_D3_idempotent_release`, `T08_D3_saga_compensation` |
| **D4** | RPC deadline / timeout propagation failure | `neg_5_deadline_propagation` (`13/14 FAIL`): `grpc=201/1402ms, unix_ns=201/1403ms, outbox=2` | `T09_D4_deadline_propagation`, `T13_D4_positive_deadline` |
| **D5** | Multi-SKU lock-ordering deadlock | `neg_6_lock_ordering_deadlock` (`13/14 FAIL`): `201=1..2, 503=22..23` on 3-SKU cyclic permutation orders | `T10_D5_no_deadlock` |
| **D6** | Outbox duplicate event delivery | `neg_3_duplicate_outbox` (`13/14 FAIL`): `claim_disjoint=False(24/4), deliveries=30, unique=5` under 6 concurrent workers | `T11_D6_no_duplicate_outbox` |
| **+T14** | Concurrent identical `idempotency_key` | Verified single `order_id`, single debit (`A_res=2`), single outbox event | `T14_concurrent_idempotency` |

## Architecture Adaptation Note (vs. Winning Bid Summary)

The winning bid briefly referenced `Go 1.22 + gRPC/HTTP + PostgreSQL 16 + Redis 7`. To ensure **deterministic, zero-network, zero-Docker offline execution** on standard evaluator containers (including Go `1.19.8` environments without Docker or Postgres/Redis daemons), the executable runtime implements pure Go `1.19+` stdlib HTTP/JSON with standard `Grpc-Timeout` / `X-Deadline-UnixNano` deadline propagation and atomic JSON snapshot durability. Reference `Dockerfile`, `deploy/docker-compose.yml`, and `deploy/migrations/001_schema.sql` (PostgreSQL 16) are included alongside the executable cluster.
