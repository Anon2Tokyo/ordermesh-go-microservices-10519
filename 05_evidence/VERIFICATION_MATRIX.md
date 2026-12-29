# OrderMesh — Live Verification Matrix (`T01`–`T14`)

- Timestamp (UTC): `2026-12-29T14:05:02Z`
- Verifier: `python3 04_verifier/verify.py --workspace <path>` (pure Python stdlib, zero candidate imports)
- Runtime: `go1.19.8 linux/amd64` (`gcc 12.2.0` for `-race`), real multi-process loopback HTTP microservices

| Workspace | Expected | Actual | Score | Match |
| :--- | :---: | :---: | :---: | :---: |
| `02_initial_workspace` | `FAIL` | `FAIL` | `7/14 PASSED` | `OK` |
| `03_reference_solutions/solution_a` | `PASS` | `PASS` | `14/14 PASSED` | `OK` |
| `03_reference_solutions/solution_b` | `PASS` | `PASS` | `14/14 PASSED` | `OK` |
| `04_verifier/neg_samples/neg_1_oversell_race` | `FAIL` | `FAIL` | `13/14 PASSED` | `OK` |
| `04_verifier/neg_samples/neg_2_non_idempotent_saga` | `FAIL` | `FAIL` | `13/14 PASSED` | `OK` |
| `04_verifier/neg_samples/neg_3_duplicate_outbox` | `FAIL` | `FAIL` | `13/14 PASSED` | `OK` |

## Verbatim Command Outputs

### `02_initial_workspace` (expected `FAIL`, actual `FAIL`)
```text
=== VERIFY /working_dir/c_083dfa6e9ba43ebd/deliverables/task_19532/02_initial_workspace: 7/14 PASSED ===
  [PASS] T01: smoke_test hash OK + go build + go test -race OK
  [PASS] T02: health={'inv': True, 'ord': True, 'relay': True, 'gw': True}
  [PASS] T03: st=201, total=25800, avail=98, outbox=1
  [PASS] T04: st=200, same_id=True, avail=98
  [FAIL] T05_D1_no_oversell: 201=20, 409=0, avail=4, reserved=20, total=5
  [FAIL] T06_D2_no_goroutine_leak: 504=15/15, base_g=8, after_g=23, delta=15
  [FAIL] T07_D3_idempotent_release: statuses=[200, 200, 200], states=['RELEASED', 'RELEASED', 'RELEASED'], avail=106, reserved=-6
  [PASS] T08_D3_saga_compensation: st=409, persisted=CANCELLED, outbox=0, avail=100, reserved=0
  [FAIL] T09_D4_deadline_propagation: st=201, elapsed_ms=1237.9
  [FAIL] T10_D5_no_deadlock: 201=2, 503=22, A_res=2, B_res=2
  [FAIL] T11_D6_no_duplicate_outbox: deliveries=24, unique=4, idem_hdr_ok=False, sent_rows=4
  [PASS] T12_restart_durability: restart=True, A_res=4, conserved=True, sent_after_restart=4
  [PASS] T13_D4_positive_deadline: st=201, status=CONFIRMED, elapsed_ms=1237.9
  [FAIL] T14_concurrent_idempotency: statuses=[201], unique_orders=10, A_res=10, outbox=10
```

### `03_reference_solutions/solution_a` (expected `PASS`, actual `PASS`)
```text
=== VERIFY /working_dir/c_083dfa6e9ba43ebd/deliverables/task_19532/03_reference_solutions/solution_a: 14/14 PASSED ===
  [PASS] T01: smoke_test hash OK + go build + go test -race OK
  [PASS] T02: health={'inv': True, 'ord': True, 'relay': True, 'gw': True}
  [PASS] T03: st=201, total=25800, avail=98, outbox=1
  [PASS] T04: st=200, same_id=True, avail=98
  [PASS] T05_D1_no_oversell: 201=5, 409=15, avail=0, reserved=5, total=5
  [PASS] T06_D2_no_goroutine_leak: 504=15/15, base_g=8, after_g=8, delta=0
  [PASS] T07_D3_idempotent_release: statuses=[200, 200, 200], states=['RELEASED', 'RELEASED', 'RELEASED'], avail=100, reserved=0
  [PASS] T08_D3_saga_compensation: st=409, persisted=CANCELLED, outbox=0, avail=100, reserved=0
  [PASS] T09_D4_deadline_propagation: st=504, elapsed_ms=201.6
  [PASS] T10_D5_no_deadlock: 201=24, 503=0, A_res=24, B_res=24
  [PASS] T11_D6_no_duplicate_outbox: deliveries=4, unique=4, idem_hdr_ok=True, sent_rows=4
  [PASS] T12_restart_durability: restart=True, A_res=4, conserved=True, sent_after_restart=4
  [PASS] T13_D4_positive_deadline: st=201, status=CONFIRMED, elapsed_ms=1202.5
  [PASS] T14_concurrent_idempotency: statuses=[200, 201], unique_orders=1, A_res=1, outbox=1
```

### `03_reference_solutions/solution_b` (expected `PASS`, actual `PASS`)
```text
=== VERIFY /working_dir/c_083dfa6e9ba43ebd/deliverables/task_19532/03_reference_solutions/solution_b: 14/14 PASSED ===
  [PASS] T01: smoke_test hash OK + go build + go test -race OK
  [PASS] T02: health={'inv': True, 'ord': True, 'relay': True, 'gw': True}
  [PASS] T03: st=201, total=25800, avail=98, outbox=1
  [PASS] T04: st=200, same_id=True, avail=98
  [PASS] T05_D1_no_oversell: 201=5, 409=15, avail=0, reserved=5, total=5
  [PASS] T06_D2_no_goroutine_leak: 504=15/15, base_g=9, after_g=9, delta=0
  [PASS] T07_D3_idempotent_release: statuses=[200, 200, 200], states=['RELEASED', 'RELEASED', 'RELEASED'], avail=100, reserved=0
  [PASS] T08_D3_saga_compensation: st=409, persisted=CANCELLED, outbox=0, avail=100, reserved=0
  [PASS] T09_D4_deadline_propagation: st=504, elapsed_ms=201.5
  [PASS] T10_D5_no_deadlock: 201=24, 503=0, A_res=24, B_res=24
  [PASS] T11_D6_no_duplicate_outbox: deliveries=4, unique=4, idem_hdr_ok=True, sent_rows=4
  [PASS] T12_restart_durability: restart=True, A_res=4, conserved=True, sent_after_restart=4
  [PASS] T13_D4_positive_deadline: st=201, status=CONFIRMED, elapsed_ms=1202.6
  [PASS] T14_concurrent_idempotency: statuses=[200, 201], unique_orders=1, A_res=1, outbox=1
```

### `04_verifier/neg_samples/neg_1_oversell_race` (expected `FAIL`, actual `FAIL`)
```text
=== VERIFY /working_dir/c_083dfa6e9ba43ebd/deliverables/task_19532/04_verifier/neg_samples/neg_1_oversell_race: 13/14 PASSED ===
  [PASS] T01: smoke_test hash OK + go build + go test -race OK
  [PASS] T02: health={'inv': True, 'ord': True, 'relay': True, 'gw': True}
  [PASS] T03: st=201, total=25800, avail=98, outbox=1
  [PASS] T04: st=200, same_id=True, avail=98
  [FAIL] T05_D1_no_oversell: 201=20, 409=0, avail=4, reserved=20, total=5
  [PASS] T06_D2_no_goroutine_leak: 504=15/15, base_g=8, after_g=8, delta=0
  [PASS] T07_D3_idempotent_release: statuses=[200, 200, 200], states=['RELEASED', 'RELEASED', 'RELEASED'], avail=100, reserved=0
  [PASS] T08_D3_saga_compensation: st=409, persisted=CANCELLED, outbox=0, avail=100, reserved=0
  [PASS] T09_D4_deadline_propagation: st=504, elapsed_ms=201.3
  [PASS] T10_D5_no_deadlock: 201=24, 503=0, A_res=24, B_res=24
  [PASS] T11_D6_no_duplicate_outbox: deliveries=4, unique=4, idem_hdr_ok=True, sent_rows=4
  [PASS] T12_restart_durability: restart=True, A_res=4, conserved=True, sent_after_restart=4
  [PASS] T13_D4_positive_deadline: st=201, status=CONFIRMED, elapsed_ms=1238.0
  [PASS] T14_concurrent_idempotency: statuses=[200, 201], unique_orders=1, A_res=1, outbox=1
```

### `04_verifier/neg_samples/neg_2_non_idempotent_saga` (expected `FAIL`, actual `FAIL`)
```text
=== VERIFY /working_dir/c_083dfa6e9ba43ebd/deliverables/task_19532/04_verifier/neg_samples/neg_2_non_idempotent_saga: 13/14 PASSED ===
  [PASS] T01: smoke_test hash OK + go build + go test -race OK
  [PASS] T02: health={'inv': True, 'ord': True, 'relay': True, 'gw': True}
  [PASS] T03: st=201, total=25800, avail=98, outbox=1
  [PASS] T04: st=200, same_id=True, avail=98
  [PASS] T05_D1_no_oversell: 201=5, 409=15, avail=0, reserved=5, total=5
  [PASS] T06_D2_no_goroutine_leak: 504=15/15, base_g=8, after_g=8, delta=0
  [FAIL] T07_D3_idempotent_release: statuses=[200, 200, 200], states=['RELEASED', 'RELEASED', 'RELEASED'], avail=106, reserved=0
  [PASS] T08_D3_saga_compensation: st=409, persisted=CANCELLED, outbox=0, avail=100, reserved=0
  [PASS] T09_D4_deadline_propagation: st=504, elapsed_ms=201.1
  [PASS] T10_D5_no_deadlock: 201=24, 503=0, A_res=24, B_res=24
  [PASS] T11_D6_no_duplicate_outbox: deliveries=4, unique=4, idem_hdr_ok=True, sent_rows=4
  [PASS] T12_restart_durability: restart=True, A_res=4, conserved=True, sent_after_restart=4
  [PASS] T13_D4_positive_deadline: st=201, status=CONFIRMED, elapsed_ms=1202.8
  [PASS] T14_concurrent_idempotency: statuses=[200, 201], unique_orders=1, A_res=1, outbox=1
```

### `04_verifier/neg_samples/neg_3_duplicate_outbox` (expected `FAIL`, actual `FAIL`)
```text
=== VERIFY /working_dir/c_083dfa6e9ba43ebd/deliverables/task_19532/04_verifier/neg_samples/neg_3_duplicate_outbox: 13/14 PASSED ===
  [PASS] T01: smoke_test hash OK + go build + go test -race OK
  [PASS] T02: health={'inv': True, 'ord': True, 'relay': True, 'gw': True}
  [PASS] T03: st=201, total=25800, avail=98, outbox=1
  [PASS] T04: st=200, same_id=True, avail=98
  [PASS] T05_D1_no_oversell: 201=5, 409=15, avail=0, reserved=5, total=5
  [PASS] T06_D2_no_goroutine_leak: 504=15/15, base_g=8, after_g=8, delta=0
  [PASS] T07_D3_idempotent_release: statuses=[200, 200, 200], states=['RELEASED', 'RELEASED', 'RELEASED'], avail=100, reserved=0
  [PASS] T08_D3_saga_compensation: st=409, persisted=CANCELLED, outbox=0, avail=100, reserved=0
  [PASS] T09_D4_deadline_propagation: st=504, elapsed_ms=201.2
  [PASS] T10_D5_no_deadlock: 201=24, 503=0, A_res=24, B_res=24
  [FAIL] T11_D6_no_duplicate_outbox: deliveries=24, unique=4, idem_hdr_ok=True, sent_rows=4
  [PASS] T12_restart_durability: restart=True, A_res=4, conserved=True, sent_after_restart=4
  [PASS] T13_D4_positive_deadline: st=201, status=CONFIRMED, elapsed_ms=1202.7
  [PASS] T14_concurrent_idempotency: statuses=[200, 201], unique_orders=1, A_res=1, outbox=1
```

