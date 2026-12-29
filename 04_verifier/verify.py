#!/usr/bin/env python3
"""
Black-box automated verifier for OrderMesh (ClawHunt #19532).
100% pure Python stdlib — zero imports from the candidate workspace.
Hardened against benchmark-gaming stubs via randomized SKUs, headers,
direct concurrent claim checks, and live goroutine rise/settle checks.
"""
import argparse
import concurrent.futures
import hashlib
import http.server
import json
import os
import random
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.request


def free_port(exclude=None) -> int:
    excl = set(exclude or [])
    for _ in range(20):
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
            s.bind(("127.0.0.1", 0))
            port = s.getsockname()[1]
        if port not in excl:
            return port
    raise RuntimeError("unable to allocate distinct ephemeral port")


def sha256_file(path: str) -> str:
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def http_req(method: str, url: str, body=None, headers=None, timeout: float = 8.0):
    hdrs = {"Accept": "application/json"}
    data = None
    if body is not None:
        data = json.dumps(body).encode("utf-8")
        hdrs["Content-Type"] = "application/json"
    if headers:
        hdrs.update(headers)
    req = urllib.request.Request(url, data=data, headers=hdrs, method=method)
    t0 = time.monotonic()
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            raw = resp.read().decode("utf-8", errors="replace")
            dt = (time.monotonic() - t0) * 1000.0
            try:
                parsed = json.loads(raw) if raw else None
            except json.JSONDecodeError:
                parsed = raw
            return resp.status, parsed, dt
    except urllib.error.HTTPError as e:
        raw = e.read().decode("utf-8", errors="replace")
        dt = (time.monotonic() - t0) * 1000.0
        try:
            parsed = json.loads(raw) if raw else None
        except json.JSONDecodeError:
            parsed = raw
        return e.code, parsed, dt


def wait_health(url: str, timeout: float = 10.0) -> bool:
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        try:
            st, _, _ = http_req("GET", url, timeout=1.5)
            if st == 200:
                return True
        except Exception:
            pass
        time.sleep(0.08)
    return False


class SinkServer:
    def __init__(self, delay_s: float = 0.06):
        self.delay_s = delay_s
        self.lock = threading.Lock()
        self.received = []

        parent = self

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_POST(self):
                length = int(self.headers.get("Content-Length", "0"))
                raw = self.rfile.read(length).decode("utf-8", errors="replace")
                try:
                    payload = json.loads(raw)
                except Exception:
                    payload = {"raw": raw}
                time.sleep(parent.delay_s)
                with parent.lock:
                    parent.received.append({
                        "event_id": payload.get("event_id"),
                        "idem_header": self.headers.get("X-Idempotency-Key"),
                    })
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.end_headers()
                self.wfile.write(b'{"ok":true}')

            def log_message(self, format, *args):
                return

        # Bind directly to port 0 to avoid TOCTOU collision on sink server
        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.port = self.server.server_address[1]
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)

    def start(self):
        self.thread.start()

    def stop(self):
        self.server.shutdown()
        self.server.server_close()

    @property
    def url(self):
        return f"http://127.0.0.1:{self.port}/events"


def start_cluster(bin_dir: str, data_dir: str, ports: dict):
    procs = {}
    inv_data = os.path.join(data_dir, "inventory.json")
    ord_data = os.path.join(data_dir, "orders.json")

    specs = {
        "inventory": [os.path.join(bin_dir, "inventory-svc"), "-addr", f"127.0.0.1:{ports['inv']}", "-data", inv_data],
        "order": [os.path.join(bin_dir, "order-svc"), "-addr", f"127.0.0.1:{ports['ord']}", "-inventory", f"http://127.0.0.1:{ports['inv']}", "-data", ord_data],
        "relay": [os.path.join(bin_dir, "outbox-relay"), "-addr", f"127.0.0.1:{ports['relay']}", "-order", f"http://127.0.0.1:{ports['ord']}", "-sink", f"http://127.0.0.1:{ports['sink']}/events"],
        "gateway": [os.path.join(bin_dir, "gateway"), "-addr", f"127.0.0.1:{ports['gw']}", "-inventory", f"http://127.0.0.1:{ports['inv']}", "-order", f"http://127.0.0.1:{ports['ord']}", "-relay", f"http://127.0.0.1:{ports['relay']}"],
    }
    for name, cmd in specs.items():
        procs[name] = subprocess.Popen(cmd, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    return procs


def stop_cluster(procs: dict):
    for p in procs.values():
        if p.poll() is None:
            p.terminate()
    for p in procs.values():
        try:
            p.wait(timeout=3.0)
        except subprocess.TimeoutExpired:
            p.kill()


def run_verifier(workspace: str, display_label: str = "") -> dict:
    results = []
    label = display_label or workspace
    tag = f"{random.randint(1000, 9999)}"

    def record(tid: str, ok: bool, detail: str):
        results.append({"id": tid, "passed": bool(ok), "detail": detail})

    tmpdir = tempfile.mkdtemp(prefix="ordermesh_verify_")
    bin_dir = os.path.join(tmpdir, "bin")
    data_dir = os.path.join(tmpdir, "data")
    os.makedirs(bin_dir, exist_ok=True)
    os.makedirs(data_dir, exist_ok=True)

    sink = SinkServer(delay_s=0.06)
    sink.start()

    used = {sink.port}
    ports = {"sink": sink.port}
    for k in ("inv", "ord", "relay", "gw"):
        p = free_port(used)
        ports[k] = p
        used.add(p)

    gw = f"http://127.0.0.1:{ports['gw']}"
    inv = f"http://127.0.0.1:{ports['inv']}"
    ord_url = f"http://127.0.0.1:{ports['ord']}"

    procs = {}
    try:
        # T01: smoke_test.go integrity + build binaries + go test -race
        repo_root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
        ref_smoke = os.path.join(repo_root, "02_initial_workspace", "smoke_test.go")
        cand_smoke = os.path.join(workspace, "smoke_test.go")
        smoke_ok = os.path.isfile(cand_smoke) and os.path.isfile(ref_smoke) and sha256_file(cand_smoke) == sha256_file(ref_smoke)
        if not smoke_ok:
            record("T01", False, "smoke_test.go missing or modified")
            return {"workspace": label, "passed": False, "passed_count": 0, "total": len(results), "tests": results}

        build_cmds = [
            ["go", "build", "-o", os.path.join(bin_dir, "inventory-svc"), "./cmd/inventory-svc"],
            ["go", "build", "-o", os.path.join(bin_dir, "order-svc"), "./cmd/order-svc"],
            ["go", "build", "-o", os.path.join(bin_dir, "outbox-relay"), "./cmd/outbox-relay"],
            ["go", "build", "-o", os.path.join(bin_dir, "gateway"), "./cmd/gateway"],
        ]
        build_ok = True
        for cmd in build_cmds:
            r = subprocess.run(cmd, cwd=workspace, capture_output=True, text=True, timeout=90)
            if r.returncode != 0:
                build_ok = False
                record("T01", False, f"build failed: {' '.join(cmd)} -> {r.stderr.strip()}")
                break
        if build_ok:
            rr = subprocess.run(["go", "test", "-race", "./..."], cwd=workspace, capture_output=True, text=True, timeout=120)
            record("T01", rr.returncode == 0, "smoke_test hash OK + go build + go test -race OK" if rr.returncode == 0 else rr.stderr.strip()[:200])
        if not build_ok:
            return {"workspace": label, "passed": False, "passed_count": sum(x["passed"] for x in results), "total": len(results), "tests": results}

        # T02: Live cluster boot
        procs = start_cluster(bin_dir, data_dir, ports)
        healths = {
            "inv": wait_health(f"{inv}/healthz"),
            "ord": wait_health(f"{ord_url}/healthz"),
            "relay": wait_health(f"http://127.0.0.1:{ports['relay']}/healthz"),
            "gw": wait_health(f"{gw}/healthz"),
        }
        record("T02", all(healths.values()), f"health={healths}")
        if not all(healths.values()):
            return {"workspace": label, "passed": False, "passed_count": sum(x["passed"] for x in results), "total": len(results), "tests": results}

        def reset_all(custom_skus=None):
            payload = {"skus": custom_skus} if custom_skus else {}
            s1, _, _ = http_req("POST", f"{inv}/v1/admin/reset", payload)
            s2, _, _ = http_req("POST", f"{ord_url}/v1/admin/reset", {})
            if s1 != 200 or s2 != 200:
                raise RuntimeError(f"reset failed: inv={s1}, ord={s2}")
            with sink.lock:
                sink.received.clear()

        def sku_map():
            _, body, _ = http_req("GET", f"{gw}/v1/skus")
            return {x["sku_id"]: x for x in body.get("skus", [])}

        # T03: Happy path
        reset_all()
        st, o, _ = http_req("POST", f"{gw}/v1/orders", {
            "customer_id": "cust-1",
            "idempotency_key": f"idem-t03-{tag}",
            "items": [{"sku_id": "SKU-A", "qty": 2}],
        })
        sk = sku_map()["SKU-A"]
        _, ob, _ = http_req("GET", f"{gw}/v1/outbox?status=PENDING")
        ok3 = (st == 201 and o.get("status") == "CONFIRMED" and o.get("total_cents") == 25800
               and sk["available"] == 98 and sk["reserved"] == 2 and len(ob.get("events", [])) == 1)
        record("T03", ok3, f"st={st}, total={o.get('total_cents')}, avail={sk['available']}, outbox={len(ob.get('events', []))}")

        # T04: Order idempotency (sequential)
        st2, o2, _ = http_req("POST", f"{gw}/v1/orders", {
            "customer_id": "cust-1",
            "idempotency_key": f"idem-t03-{tag}",
            "items": [{"sku_id": "SKU-A", "qty": 2}],
        })
        sk2 = sku_map()["SKU-A"]
        ok4 = (st2 in (200, 201) and o2.get("order_id") == o.get("order_id") and sk2["available"] == 98)
        record("T04", ok4, f"st={st2}, same_id={o2.get('order_id') == o.get('order_id')}, avail={sk2['available']}")

        # T05 (D1): Randomized SKU concurrent oversell race (kills hardcoded SKU-HOT=5 cheat)
        race_sku = f"SKU-RACE-{tag}"
        reset_all([{"sku_id": race_sku, "name": "Flash Drop", "total": 7, "available": 7, "reserved": 0, "unit_cents": 1500}])
        def fire_race(i):
            return http_req("POST", f"{gw}/v1/orders", {
                "customer_id": f"cust-race-{i}",
                "idempotency_key": f"idem-race-{tag}-{i}",
                "items": [{"sku_id": race_sku, "qty": 2}],
            })[0]
        with concurrent.futures.ThreadPoolExecutor(max_workers=20) as ex:
            statuses = list(ex.map(fire_race, range(20)))
        c201 = statuses.count(201)
        c409 = statuses.count(409)
        hot = sku_map()[race_sku]
        ok5 = (c201 == 3 and c409 == 17 and hot["available"] == 1 and hot["reserved"] == 6 and hot["available"] + hot["reserved"] == hot["total"])
        record("T05_D1_no_oversell", ok5, f"sku={race_sku}, 201={c201}, 409={c409}, avail={hot['available']}, reserved={hot['reserved']}, total={hot['total']}")

        # T06 (D2): Goroutine leak on cancelled requests + anti-fake-counter in-flight rise check
        reset_all()
        # Warm up transport pools once before sampling baseline
        http_req("GET", f"{inv}/healthz")
        _, g0, _ = http_req("GET", f"{inv}/debug/goroutines")
        base_g = g0["goroutines"]

        # Verify /debug/goroutines actually rises under real concurrent in-flight slow requests
        def fire_inflight(i):
            return http_req("POST", f"{inv}/v1/inventory/reserve", {
                "order_id": f"ord-inf-{i}",
                "idempotency_key": f"idem-inf-{tag}-{i}",
                "items": [{"sku_id": "SKU-SLOW", "qty": 1}],
            }, headers={"Grpc-Timeout": "3S"}, timeout=5.0)[0]
        with concurrent.futures.ThreadPoolExecutor(max_workers=6) as ex:
            futs = [ex.submit(fire_inflight, i) for i in range(6)]
            time.sleep(0.25)
            _, g_mid, _ = http_req("GET", f"{inv}/debug/goroutines")
            inflight_g = g_mid["goroutines"]
            for f in futs:
                f.result()
        counter_real = inflight_g >= base_g + 3

        reset_all()
        time.sleep(0.15)
        _, g_pre, _ = http_req("GET", f"{inv}/debug/goroutines")
        pre_g = g_pre["goroutines"]
        def fire_slow_cancel(i):
            try:
                return http_req("POST", f"{inv}/v1/inventory/reserve", {
                    "order_id": f"ord-leak-{i}",
                    "idempotency_key": f"idem-leak-{tag}-{i}",
                    "items": [{"sku_id": "SKU-SLOW", "qty": 1}],
                }, headers={"Grpc-Timeout": "60m"}, timeout=2.0)[0]
            except Exception:
                return -1
        with concurrent.futures.ThreadPoolExecutor(max_workers=5) as ex:
            leak_statuses = list(ex.map(fire_slow_cancel, range(15)))
        time.sleep(0.50)
        _, g1, _ = http_req("GET", f"{inv}/debug/goroutines")
        delta = g1["goroutines"] - pre_g
        c504 = leak_statuses.count(504)
        slow_sk = sku_map()["SKU-SLOW"]
        ok6 = (counter_real and c504 == 15 and delta <= 4 and slow_sk["reserved"] == 0)
        record("T06_D2_no_goroutine_leak", ok6, f"counter_real={counter_real} (base={base_g}, inflight={inflight_g}), 504={c504}/15, delta={delta}, slow_res={slow_sk['reserved']}")

        # T07 (D3): Two reservations + 3x CONCURRENT duplicate release (kills hardcoded 100/0 & fake RELEASED)
        reset_all()
        st_r1, rb1, _ = http_req("POST", f"{inv}/v1/inventory/reserve", {
            "order_id": "ord-rel-1",
            "idempotency_key": f"idem-rel-1-{tag}",
            "items": [{"sku_id": "SKU-A", "qty": 3}],
        })
        st_r2, rb2, _ = http_req("POST", f"{inv}/v1/inventory/reserve", {
            "order_id": "ord-rel-2",
            "idempotency_key": f"idem-rel-2-{tag}",
            "items": [{"sku_id": "SKU-A", "qty": 5}],
        })
        rid1 = rb1["reservation"]["reservation_id"]
        rid2 = rb2["reservation"]["reservation_id"]
        def do_rel(k):
            sr, sb, _ = http_req("POST", f"{inv}/v1/inventory/release", {
                "reservation_id": rid1,
                "idempotency_key": f"comp-key-{tag}-{k}",
            })
            return sr, (sb or {}).get("reservation", {}).get("status") if isinstance(sb, dict) else None
        with concurrent.futures.ThreadPoolExecutor(max_workers=3) as ex:
            rels = list(ex.map(do_rel, range(3)))
        _, gr1, _ = http_req("GET", f"{inv}/v1/inventory/reservations/{rid1}")
        _, gr2, _ = http_req("GET", f"{inv}/v1/inventory/reservations/{rid2}")
        ska = sku_map()["SKU-A"]
        ok7 = (st_r1 == 201 and st_r2 == 201
               and all(sr == 200 and stx == "RELEASED" for sr, stx in rels)
               and gr1.get("status") == "RELEASED" and gr2.get("status") == "RESERVED"
               and ska["available"] == 95 and ska["reserved"] == 5)
        record("T07_D3_idempotent_release", ok7, f"rels={rels}, r1={gr1.get('status')}, r2={gr2.get('status')}, avail={ska['available']}, reserved={ska['reserved']}")

        # T08 (D3b): End-to-end post-reserve Saga failure compensation + persisted CANCELLED & RELEASED + 0 outbox
        reset_all()
        st8, o8, _ = http_req("POST", f"{gw}/v1/orders", {
            "customer_id": "cust-saga",
            "idempotency_key": f"idem-saga-{tag}",
            "items": [{"sku_id": "SKU-A", "qty": 4}],
            "simulate_post_reserve_fail": True,
        })
        oid8 = o8.get("order_id") if isinstance(o8, dict) else None
        rid8 = o8.get("reservation_id") if isinstance(o8, dict) else None
        st8g, o8g, _ = http_req("GET", f"{gw}/v1/orders/{oid8}") if oid8 else (0, {}, 0)
        _, gr8, _ = http_req("GET", f"{inv}/v1/inventory/reservations/{rid8}") if rid8 else (0, {}, 0)
        _, ob8, _ = http_req("GET", f"{gw}/v1/outbox")
        ska8 = sku_map()["SKU-A"]
        ok8 = (st8 == 409 and o8.get("status") == "CANCELLED"
               and st8g == 200 and o8g.get("status") == "CANCELLED"
               and gr8.get("status") == "RELEASED"
               and len(ob8.get("events", [])) == 0
               and ska8["available"] == 100 and ska8["reserved"] == 0)
        record("T08_D3_saga_compensation", ok8, f"st={st8}, order={o8g.get('status')}, res={gr8.get('status')}, outbox={len(ob8.get('events', []))}, avail={ska8['available']}")

        # T09 (D4): Randomized slow SKU + BOTH Grpc-Timeout and X-Deadline-UnixNano propagation
        slow_sku = f"SKU-SLOW-{tag}"
        reset_all([{"sku_id": slow_sku, "name": "Cold Storage", "total": 20, "available": 20, "reserved": 0, "unit_cents": 4900, "delay_ms": 1400}])
        tight_hdr = random.choice(["160m", "210m", "260m"])
        st9a, _, dt9a = http_req("POST", f"{gw}/v1/orders", {
            "customer_id": "cust-slow-a",
            "idempotency_key": f"idem-slow-a-{tag}",
            "items": [{"sku_id": slow_sku, "qty": 1}],
        }, headers={"Grpc-Timeout": tight_hdr}, timeout=4.0)
        dl_ns = str(int((time.time() + 0.22) * 1e9))
        st9b, _, dt9b = http_req("POST", f"{gw}/v1/orders", {
            "customer_id": "cust-slow-b",
            "idempotency_key": f"idem-slow-b-{tag}",
            "items": [{"sku_id": slow_sku, "qty": 1}],
        }, headers={"X-Deadline-UnixNano": dl_ns}, timeout=4.0)
        _, ob9, _ = http_req("GET", f"{gw}/v1/outbox")
        ok9 = (st9a == 504 and dt9a < 950.0 and st9b == 504 and dt9b < 950.0 and len(ob9.get("events", [])) == 0)
        record("T09_D4_deadline_propagation", ok9, f"grpc({tight_hdr})={st9a}/{dt9a:.0f}ms, unix_ns={st9b}/{dt9b:.0f}ms, outbox={len(ob9.get('events', []))}")

        # T10 (D5): 3-SKU cyclic permutation deadlock freedom (kills [A,B]-only swap cheat)
        sx, sy, sz = f"SKU-X-{tag}", f"SKU-Y-{tag}", f"SKU-Z-{tag}"
        reset_all([
            {"sku_id": sx, "name": "X", "total": 100, "available": 100, "reserved": 0, "unit_cents": 1000},
            {"sku_id": sy, "name": "Y", "total": 100, "available": 100, "reserved": 0, "unit_cents": 1000},
            {"sku_id": sz, "name": "Z", "total": 100, "available": 100, "reserved": 0, "unit_cents": 1000},
        ])
        perms = [[sx, sy, sz], [sz, sx, sy], [sy, sz, sx]]
        def fire_pair(i):
            p = perms[i % 3]
            return http_req("POST", f"{gw}/v1/orders", {
                "customer_id": f"cust-perm-{i}",
                "idempotency_key": f"idem-perm-{tag}-{i}",
                "items": [{"sku_id": sku, "qty": 1} for sku in p],
            }, timeout=10.0)[0]
        with concurrent.futures.ThreadPoolExecutor(max_workers=12) as ex:
            pair_statuses = list(ex.map(fire_pair, range(24)))
        sm10 = sku_map()
        ok10 = (pair_statuses.count(201) == 24 and sm10[sx]["reserved"] == 24 and sm10[sy]["reserved"] == 24 and sm10[sz]["reserved"] == 24)
        record("T10_D5_no_deadlock", ok10, f"201={pair_statuses.count(201)}, 503={pair_statuses.count(503)}, XYZ_res=({sm10[sx]['reserved']},{sm10[sy]['reserved']},{sm10[sz]['reserved']})")

        # T11 (D6): Direct concurrent /v1/outbox/claim disjointness + concurrent relay workers=6
        reset_all()
        for i in range(4):
            http_req("POST", f"{gw}/v1/orders", {
                "customer_id": f"cust-cl-{i}",
                "idempotency_key": f"idem-cl-{tag}-{i}",
                "items": [{"sku_id": "SKU-A", "qty": 1}],
            })
        def do_claim(i):
            _, body, _ = http_req("POST", f"{ord_url}/v1/outbox/claim", {"worker_id": f"w-{i}"})
            return [e["event_id"] for e in (body or {}).get("events", [])]
        with concurrent.futures.ThreadPoolExecutor(max_workers=6) as ex:
            claimed_lists = list(ex.map(do_claim, range(6)))
        flat_claimed = [eid for sub in claimed_lists for eid in sub]
        claim_disjoint_ok = (len(flat_claimed) == 4 and len(set(flat_claimed)) == 4)

        reset_all()
        for i in range(4):
            http_req("POST", f"{gw}/v1/orders", {
                "customer_id": f"cust-ob-{i}",
                "idempotency_key": f"idem-ob-{tag}-{i}",
                "items": [{"sku_id": "SKU-A", "qty": 1}],
            })
        # Also reserve SKU-B once so T12 verifies multi-SKU persistence
        st_b, ob_saved, _ = http_req("POST", f"{gw}/v1/orders", {
            "customer_id": "cust-persist-b",
            "idempotency_key": f"idem-persist-b-{tag}",
            "items": [{"sku_id": "SKU-B", "qty": 2}],
        })
        saved_oid = ob_saved.get("order_id") if isinstance(ob_saved, dict) else None
        st11, _, _ = http_req("POST", f"{gw}/v1/relay/run", {"workers": 6, "sink_url": sink.url}, timeout=6.0)
        with sink.lock:
            got = list(sink.received)
        ids = [x["event_id"] for x in got]
        hdr_ok = all(x["idem_header"] == x["event_id"] and x["event_id"] for x in got)
        _, ob_sent, _ = http_req("GET", f"{gw}/v1/outbox?status=SENT")
        _, ob_pend, _ = http_req("GET", f"{gw}/v1/outbox?status=PENDING")
        ok11 = (claim_disjoint_ok and st11 == 200 and len(ids) == 5 and len(set(ids)) == 5
                and hdr_ok and len(ob_sent.get("events", [])) == 5 and len(ob_pend.get("events", [])) == 0)
        record("T11_D6_no_duplicate_outbox", ok11, f"claim_disjoint={claim_disjoint_ok}({len(flat_claimed)}/{len(set(flat_claimed))}), deliveries={len(ids)}, unique={len(set(ids))}, idem_hdr_ok={hdr_ok}, sent={len(ob_sent.get('events', []))}")

        # T12: Restart durability across SKU-A, SKU-B, order GET, outbox SENT, and idem replay
        stop_cluster(procs)
        procs = start_cluster(bin_dir, data_dir, ports)
        ok_restart = wait_health(f"{gw}/healthz") and wait_health(f"{inv}/healthz") and wait_health(f"{ord_url}/healthz")
        sm12 = sku_map() if ok_restart else {}
        _, ob12, _ = http_req("GET", f"{gw}/v1/outbox?status=SENT") if ok_restart else (0, {}, 0)
        st12o, o12, _ = http_req("GET", f"{gw}/v1/orders/{saved_oid}") if (ok_restart and saved_oid) else (0, {}, 0)
        st12r, o12r, _ = http_req("POST", f"{gw}/v1/orders", {
            "customer_id": "cust-persist-b",
            "idempotency_key": f"idem-persist-b-{tag}",
            "items": [{"sku_id": "SKU-B", "qty": 2}],
        }) if ok_restart else (0, {}, 0)
        sm12_after = sku_map() if ok_restart else {}
        cons_ok = all(v["available"] + v["reserved"] == v["total"] and v["available"] >= 0 and v["reserved"] >= 0 for v in sm12_after.values())
        ok12 = (ok_restart and st12o == 200 and o12.get("status") == "CONFIRMED"
                and st12r in (200, 201) and o12r.get("order_id") == saved_oid
                and sm12_after.get("SKU-A", {}).get("reserved") == 4
                and sm12_after.get("SKU-B", {}).get("reserved") == 2
                and len(ob12.get("events", [])) == 5 and cons_ok)
        record("T12_restart_durability", ok12, f"restart={ok_restart}, order_get={st12o}, replay_same={o12r.get('order_id')==saved_oid}, A={sm12_after.get('SKU-A',{}).get('reserved')}, B={sm12_after.get('SKU-B',{}).get('reserved')}, sent={len(ob12.get('events',[]))}")

        # T13 (D4 anti-stub): Non-literal sufficient deadline on randomized slow SKU MUST succeed
        slow_ok_sku = f"SKU-SLOWOK-{tag}"
        reset_all([{"sku_id": slow_ok_sku, "name": "Cold Storage OK", "total": 20, "available": 20, "reserved": 0, "unit_cents": 4900, "delay_ms": 1350}])
        st13, o13, dt13 = http_req("POST", f"{gw}/v1/orders", {
            "customer_id": "cust-slow-ok",
            "idempotency_key": f"idem-slow-ok-{tag}",
            "items": [{"sku_id": slow_ok_sku, "qty": 1}],
        }, headers={"Grpc-Timeout": "3500m"}, timeout=6.0)
        ok13 = (st13 == 201 and isinstance(o13, dict) and o13.get("status") == "CONFIRMED" and dt13 >= 1150.0)
        record("T13_D4_positive_deadline", ok13, f"st={st13}, status={o13.get('status') if isinstance(o13, dict) else None}, elapsed_ms={dt13:.1f}")

        # T14: Concurrent identical randomized idempotency_key with qty=2
        reset_all()
        same_key = f"idem-conc-{tag}"
        def fire_same_idem(i):
            st_i, b_i, _ = http_req("POST", f"{gw}/v1/orders", {
                "customer_id": "cust-same",
                "idempotency_key": same_key,
                "items": [{"sku_id": "SKU-A", "qty": 2}],
            })
            return st_i, (b_i.get("order_id") if isinstance(b_i, dict) else None)
        with concurrent.futures.ThreadPoolExecutor(max_workers=10) as ex:
            same_res = list(ex.map(fire_same_idem, range(10)))
        oid_set = {oid for _, oid in same_res if oid}
        st_set = {st_i for st_i, _ in same_res}
        ska14 = sku_map()["SKU-A"]
        _, ob14, _ = http_req("GET", f"{gw}/v1/outbox")
        ok14 = (st_set.issubset({200, 201}) and len(oid_set) == 1 and ska14["reserved"] == 2 and len(ob14.get("events", [])) == 1)
        record("T14_concurrent_idempotency", ok14, f"statuses={sorted(st_set)}, unique_orders={len(oid_set)}, A_res={ska14['reserved']}, outbox={len(ob14.get('events', []))}")

    except Exception as exc:
        record("RUNTIME_CRASH", False, f"service crashed or became unreachable: {type(exc).__name__}: {exc}")
    finally:
        stop_cluster(procs)
        sink.stop()
        shutil.rmtree(tmpdir, ignore_errors=True)

    passed_count = sum(1 for r in results if r["passed"])
    return {
        "workspace": label,
        "passed": passed_count == len(results) and len(results) == 14,
        "passed_count": passed_count,
        "total": len(results),
        "tests": results,
    }


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--workspace", required=True)
    ap.add_argument("--json", action="store_true")
    args = ap.parse_args()
    ws_abs = os.path.abspath(args.workspace)
    res = run_verifier(ws_abs, display_label=args.workspace)
    if args.json:
        print(json.dumps(res, indent=2, ensure_ascii=False))
    else:
        print(f"=== VERIFY {res['workspace']}: {res['passed_count']}/{res['total']} PASSED ===")
        for t in res["tests"]:
            mark = "PASS" if t["passed"] else "FAIL"
            print(f"  [{mark}] {t['id']}: {t['detail']}")
    sys.exit(0 if res["passed"] else 1)


if __name__ == "__main__":
    main()
