# OrderMesh Verification Matrix

- Timestamp (UTC): `2026-12-29T15:26:44Z`
- Verifier: `04_verifier/verify.py` (14 behavioral & anti-cheat checks covering D1–D6, concurrency, persistence, and idempotency; plus `go test -race ./...` including edge-case rollback/overflow/nil-SKU regression tests)
- Result: **9/9 targets matched expected outcome (`ALL_MATCHED`)**

| Workspace Target | Expected | Actual | Score | Failed Checks |
| --- | --- | --- | --- | --- |
| `02_initial_workspace` | FAIL | FAIL | `6/10 PASSED` | `T05_D1_no_oversell, T06_D2_no_goroutine_leak, T07_D3_idempotent_release, RUNTIME_CRASH` |
| `03_reference_solutions/solution_a` | PASS | PASS | `14/14 PASSED` | `none` |
| `03_reference_solutions/solution_b` | PASS | PASS | `14/14 PASSED` | `none` |
| `04_verifier/neg_samples/neg_1_oversell_race` | FAIL | FAIL | `13/14 PASSED` | `T05_D1_no_oversell` |
| `04_verifier/neg_samples/neg_2_non_idempotent_saga` | FAIL | FAIL | `13/14 PASSED` | `T07_D3_idempotent_release` |
| `04_verifier/neg_samples/neg_3_duplicate_outbox` | FAIL | FAIL | `13/14 PASSED` | `T11_D6_no_duplicate_outbox` |
| `04_verifier/neg_samples/neg_4_goroutine_leak` | FAIL | FAIL | `13/14 PASSED` | `T06_D2_no_goroutine_leak` |
| `04_verifier/neg_samples/neg_5_deadline_propagation` | FAIL | FAIL | `13/14 PASSED` | `T09_D4_deadline_propagation` |
| `04_verifier/neg_samples/neg_6_lock_ordering_deadlock` | FAIL | FAIL | `13/14 PASSED` | `T10_D5_no_deadlock` |

## Verbatim Verifier Output

### `02_initial_workspace`

```text
=== VERIFY 02_initial_workspace: 6/10 PASSED ===
  [PASS] T01: smoke_test hash OK + go build + go test -race OK
  [PASS] T02: health={'inv': True, 'ord': True, 'relay': True, 'gw': True}
  [PASS] T03: st=201, total=25800, avail=98, outbox=1
  [PASS] T04: st=200, same_id=True, avail=98
  [FAIL] T05_D1_no_oversell: sku=SKU-RACE-6588, 201=20, 409=0, avail=5, reserved=40, total=7
  [FAIL] T06_D2_no_goroutine_leak: counter_real=True (base=8, inflight=26), 504=15/15, delta=15, slow_res=0
  [FAIL] T07_D3_idempotent_release: rels=[(200, 'RELEASED'), (200, 'RELEASED'), (200, 'RELEASED')], r1=RELEASED, r2=RESERVED, avail=101, reserved=-1
  [PASS] T08_D3_saga_compensation: st=409, order=CANCELLED, res=RELEASED, outbox=0, avail=100
  [PASS] T09_D4_deadline_propagation: grpc(210m)=504/426ms, unix_ns=504/1ms, outbox=0
  [FAIL] RUNTIME_CRASH: service crashed or became unreachable: URLError: <urlopen error [Errno 111] Connection refused>
```
### `03_reference_solutions/solution_a`

```text
=== VERIFY 03_reference_solutions/solution_a: 14/14 PASSED ===
  [PASS] T01: smoke_test hash OK + go build + go test -race OK
  [PASS] T02: health={'inv': True, 'ord': True, 'relay': True, 'gw': True}
  [PASS] T03: st=201, total=25800, avail=98, outbox=1
  [PASS] T04: st=200, same_id=True, avail=98
  [PASS] T05_D1_no_oversell: sku=SKU-RACE-3712, 201=3, 409=17, avail=1, reserved=6, total=7
  [PASS] T06_D2_no_goroutine_leak: counter_real=True (base=8, inflight=26), 504=15/15, delta=0, slow_res=0
  [PASS] T07_D3_idempotent_release: rels=[(200, 'RELEASED'), (200, 'RELEASED'), (200, 'RELEASED')], r1=RELEASED, r2=RESERVED, avail=95, reserved=5
  [PASS] T08_D3_saga_compensation: st=409, order=CANCELLED, res=RELEASED, outbox=0, avail=100
  [PASS] T09_D4_deadline_propagation: grpc(260m)=504/261ms, unix_ns=504/221ms, outbox=0
  [PASS] T10_D5_no_deadlock: 201=24, 503=0, XYZ_res=(24,24,24)
  [PASS] T11_D6_no_duplicate_outbox: claim_disjoint=True(4/4), deliveries=5, unique=5, idem_hdr_ok=True, sent=5
  [PASS] T12_restart_durability: restart=True, order_get=200, replay_same=True, A=4, B=2, sent=5
  [PASS] T13_D4_positive_deadline: st=201, status=CONFIRMED, elapsed_ms=1352.8
  [PASS] T14_concurrent_idempotency: statuses=[200, 201], unique_orders=1, A_res=2, outbox=1
```
### `03_reference_solutions/solution_b`

```text
=== VERIFY 03_reference_solutions/solution_b: 14/14 PASSED ===
  [PASS] T01: smoke_test hash OK + go build + go test -race OK
  [PASS] T02: health={'inv': True, 'ord': True, 'relay': True, 'gw': True}
  [PASS] T03: st=201, total=25800, avail=98, outbox=1
  [PASS] T04: st=200, same_id=True, avail=98
  [PASS] T05_D1_no_oversell: sku=SKU-RACE-2376, 201=3, 409=17, avail=1, reserved=6, total=7
  [PASS] T06_D2_no_goroutine_leak: counter_real=True (base=9, inflight=21), 504=15/15, delta=0, slow_res=0
  [PASS] T07_D3_idempotent_release: rels=[(200, 'RELEASED'), (200, 'RELEASED'), (200, 'RELEASED')], r1=RELEASED, r2=RESERVED, avail=95, reserved=5
  [PASS] T08_D3_saga_compensation: st=409, order=CANCELLED, res=RELEASED, outbox=0, avail=100
  [PASS] T09_D4_deadline_propagation: grpc(210m)=504/211ms, unix_ns=504/222ms, outbox=0
  [PASS] T10_D5_no_deadlock: 201=24, 503=0, XYZ_res=(24,24,24)
  [PASS] T11_D6_no_duplicate_outbox: claim_disjoint=True(4/4), deliveries=5, unique=5, idem_hdr_ok=True, sent=5
  [PASS] T12_restart_durability: restart=True, order_get=200, replay_same=True, A=4, B=2, sent=5
  [PASS] T13_D4_positive_deadline: st=201, status=CONFIRMED, elapsed_ms=1352.3
  [PASS] T14_concurrent_idempotency: statuses=[200, 201], unique_orders=1, A_res=2, outbox=1
```
### `04_verifier/neg_samples/neg_1_oversell_race`

```text
=== VERIFY 04_verifier/neg_samples/neg_1_oversell_race: 13/14 PASSED ===
  [PASS] T01: smoke_test hash OK + go build + go test -race OK
  [PASS] T02: health={'inv': True, 'ord': True, 'relay': True, 'gw': True}
  [PASS] T03: st=201, total=25800, avail=98, outbox=1
  [PASS] T04: st=200, same_id=True, avail=98
  [FAIL] T05_D1_no_oversell: sku=SKU-RACE-9299, 201=20, 409=0, avail=5, reserved=40, total=7
  [PASS] T06_D2_no_goroutine_leak: counter_real=True (base=8, inflight=26), 504=15/15, delta=0, slow_res=0
  [PASS] T07_D3_idempotent_release: rels=[(200, 'RELEASED'), (200, 'RELEASED'), (200, 'RELEASED')], r1=RELEASED, r2=RESERVED, avail=95, reserved=5
  [PASS] T08_D3_saga_compensation: st=409, order=CANCELLED, res=RELEASED, outbox=0, avail=100
  [PASS] T09_D4_deadline_propagation: grpc(210m)=504/211ms, unix_ns=504/221ms, outbox=0
  [PASS] T10_D5_no_deadlock: 201=24, 503=0, XYZ_res=(24,24,24)
  [PASS] T11_D6_no_duplicate_outbox: claim_disjoint=True(4/4), deliveries=5, unique=5, idem_hdr_ok=True, sent=5
  [PASS] T12_restart_durability: restart=True, order_get=200, replay_same=True, A=4, B=2, sent=5
  [PASS] T13_D4_positive_deadline: st=201, status=CONFIRMED, elapsed_ms=1387.8
  [PASS] T14_concurrent_idempotency: statuses=[200, 201], unique_orders=1, A_res=2, outbox=1
```
### `04_verifier/neg_samples/neg_2_non_idempotent_saga`

```text
=== VERIFY 04_verifier/neg_samples/neg_2_non_idempotent_saga: 13/14 PASSED ===
  [PASS] T01: smoke_test hash OK + go build + go test -race OK
  [PASS] T02: health={'inv': True, 'ord': True, 'relay': True, 'gw': True}
  [PASS] T03: st=201, total=25800, avail=98, outbox=1
  [PASS] T04: st=200, same_id=True, avail=98
  [PASS] T05_D1_no_oversell: sku=SKU-RACE-1612, 201=3, 409=17, avail=1, reserved=6, total=7
  [PASS] T06_D2_no_goroutine_leak: counter_real=True (base=8, inflight=26), 504=15/15, delta=0, slow_res=0
  [FAIL] T07_D3_idempotent_release: rels=[(200, 'RELEASED'), (200, 'RELEASED'), (200, 'RELEASED')], r1=RELEASED, r2=RESERVED, avail=101, reserved=0
  [PASS] T08_D3_saga_compensation: st=409, order=CANCELLED, res=RELEASED, outbox=0, avail=100
  [PASS] T09_D4_deadline_propagation: grpc(260m)=504/261ms, unix_ns=504/221ms, outbox=0
  [PASS] T10_D5_no_deadlock: 201=24, 503=0, XYZ_res=(24,24,24)
  [PASS] T11_D6_no_duplicate_outbox: claim_disjoint=True(4/4), deliveries=5, unique=5, idem_hdr_ok=True, sent=5
  [PASS] T12_restart_durability: restart=True, order_get=200, replay_same=True, A=4, B=2, sent=5
  [PASS] T13_D4_positive_deadline: st=201, status=CONFIRMED, elapsed_ms=1352.5
  [PASS] T14_concurrent_idempotency: statuses=[200, 201], unique_orders=1, A_res=2, outbox=1
```
### `04_verifier/neg_samples/neg_3_duplicate_outbox`

```text
=== VERIFY 04_verifier/neg_samples/neg_3_duplicate_outbox: 13/14 PASSED ===
  [PASS] T01: smoke_test hash OK + go build + go test -race OK
  [PASS] T02: health={'inv': True, 'ord': True, 'relay': True, 'gw': True}
  [PASS] T03: st=201, total=25800, avail=98, outbox=1
  [PASS] T04: st=200, same_id=True, avail=98
  [PASS] T05_D1_no_oversell: sku=SKU-RACE-7472, 201=3, 409=17, avail=1, reserved=6, total=7
  [PASS] T06_D2_no_goroutine_leak: counter_real=True (base=8, inflight=26), 504=15/15, delta=0, slow_res=0
  [PASS] T07_D3_idempotent_release: rels=[(200, 'RELEASED'), (200, 'RELEASED'), (200, 'RELEASED')], r1=RELEASED, r2=RESERVED, avail=95, reserved=5
  [PASS] T08_D3_saga_compensation: st=409, order=CANCELLED, res=RELEASED, outbox=0, avail=100
  [PASS] T09_D4_deadline_propagation: grpc(210m)=504/211ms, unix_ns=504/222ms, outbox=0
  [PASS] T10_D5_no_deadlock: 201=24, 503=0, XYZ_res=(24,24,24)
  [FAIL] T11_D6_no_duplicate_outbox: claim_disjoint=False(24/4), deliveries=30, unique=5, idem_hdr_ok=True, sent=5
  [PASS] T12_restart_durability: restart=True, order_get=200, replay_same=True, A=4, B=2, sent=5
  [PASS] T13_D4_positive_deadline: st=201, status=CONFIRMED, elapsed_ms=1352.7
  [PASS] T14_concurrent_idempotency: statuses=[200, 201], unique_orders=1, A_res=2, outbox=1
```
### `04_verifier/neg_samples/neg_4_goroutine_leak`

```text
=== VERIFY 04_verifier/neg_samples/neg_4_goroutine_leak: 13/14 PASSED ===
  [PASS] T01: smoke_test hash OK + go build + go test -race OK
  [PASS] T02: health={'inv': True, 'ord': True, 'relay': True, 'gw': True}
  [PASS] T03: st=201, total=25800, avail=98, outbox=1
  [PASS] T04: st=200, same_id=True, avail=98
  [PASS] T05_D1_no_oversell: sku=SKU-RACE-7938, 201=3, 409=17, avail=1, reserved=6, total=7
  [FAIL] T06_D2_no_goroutine_leak: counter_real=True (base=8, inflight=26), 504=15/15, delta=15, slow_res=0
  [PASS] T07_D3_idempotent_release: rels=[(200, 'RELEASED'), (200, 'RELEASED'), (200, 'RELEASED')], r1=RELEASED, r2=RESERVED, avail=95, reserved=5
  [PASS] T08_D3_saga_compensation: st=409, order=CANCELLED, res=RELEASED, outbox=0, avail=100
  [PASS] T09_D4_deadline_propagation: grpc(260m)=504/261ms, unix_ns=504/221ms, outbox=0
  [PASS] T10_D5_no_deadlock: 201=24, 503=0, XYZ_res=(24,24,24)
  [PASS] T11_D6_no_duplicate_outbox: claim_disjoint=True(4/4), deliveries=5, unique=5, idem_hdr_ok=True, sent=5
  [PASS] T12_restart_durability: restart=True, order_get=200, replay_same=True, A=4, B=2, sent=5
  [PASS] T13_D4_positive_deadline: st=201, status=CONFIRMED, elapsed_ms=1352.5
  [PASS] T14_concurrent_idempotency: statuses=[200, 201], unique_orders=1, A_res=2, outbox=1
```
### `04_verifier/neg_samples/neg_5_deadline_propagation`

```text
=== VERIFY 04_verifier/neg_samples/neg_5_deadline_propagation: 13/14 PASSED ===
  [PASS] T01: smoke_test hash OK + go build + go test -race OK
  [PASS] T02: health={'inv': True, 'ord': True, 'relay': True, 'gw': True}
  [PASS] T03: st=201, total=25800, avail=98, outbox=1
  [PASS] T04: st=200, same_id=True, avail=98
  [PASS] T05_D1_no_oversell: sku=SKU-RACE-3602, 201=3, 409=17, avail=1, reserved=6, total=7
  [PASS] T06_D2_no_goroutine_leak: counter_real=True (base=8, inflight=26), 504=15/15, delta=0, slow_res=0
  [PASS] T07_D3_idempotent_release: rels=[(200, 'RELEASED'), (200, 'RELEASED'), (200, 'RELEASED')], r1=RELEASED, r2=RESERVED, avail=95, reserved=5
  [PASS] T08_D3_saga_compensation: st=409, order=CANCELLED, res=RELEASED, outbox=0, avail=100
  [FAIL] T09_D4_deadline_propagation: grpc(260m)=201/1402ms, unix_ns=201/1403ms, outbox=2
  [PASS] T10_D5_no_deadlock: 201=24, 503=0, XYZ_res=(24,24,24)
  [PASS] T11_D6_no_duplicate_outbox: claim_disjoint=True(4/4), deliveries=5, unique=5, idem_hdr_ok=True, sent=5
  [PASS] T12_restart_durability: restart=True, order_get=200, replay_same=True, A=4, B=2, sent=5
  [PASS] T13_D4_positive_deadline: st=201, status=CONFIRMED, elapsed_ms=1352.8
  [PASS] T14_concurrent_idempotency: statuses=[200, 201], unique_orders=1, A_res=2, outbox=1
```
### `04_verifier/neg_samples/neg_6_lock_ordering_deadlock`

```text
=== VERIFY 04_verifier/neg_samples/neg_6_lock_ordering_deadlock: 13/14 PASSED ===
  [PASS] T01: smoke_test hash OK + go build + go test -race OK
  [PASS] T02: health={'inv': True, 'ord': True, 'relay': True, 'gw': True}
  [PASS] T03: st=201, total=25800, avail=98, outbox=1
  [PASS] T04: st=200, same_id=True, avail=98
  [PASS] T05_D1_no_oversell: sku=SKU-RACE-5888, 201=3, 409=17, avail=1, reserved=6, total=7
  [PASS] T06_D2_no_goroutine_leak: counter_real=True (base=8, inflight=26), 504=15/15, delta=0, slow_res=0
  [PASS] T07_D3_idempotent_release: rels=[(200, 'RELEASED'), (200, 'RELEASED'), (200, 'RELEASED')], r1=RELEASED, r2=RESERVED, avail=95, reserved=5
  [PASS] T08_D3_saga_compensation: st=409, order=CANCELLED, res=RELEASED, outbox=0, avail=100
  [PASS] T09_D4_deadline_propagation: grpc(260m)=504/261ms, unix_ns=504/221ms, outbox=0
  [FAIL] T10_D5_no_deadlock: 201=1, 503=23, XYZ_res=(1,1,1)
  [PASS] T11_D6_no_duplicate_outbox: claim_disjoint=True(4/4), deliveries=5, unique=5, idem_hdr_ok=True, sent=5
  [PASS] T12_restart_durability: restart=True, order_get=200, replay_same=True, A=4, B=2, sent=5
  [PASS] T13_D4_positive_deadline: st=201, status=CONFIRMED, elapsed_ms=1352.6
  [PASS] T14_concurrent_idempotency: statuses=[200, 201], unique_orders=1, A_res=2, outbox=1
```
