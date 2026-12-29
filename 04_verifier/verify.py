#!/usr/bin/env python3
"""
Black-box automated verifier for OrderMesh (ClawHunt #19532).
100% pure Python stdlib — zero imports from the candidate workspace.
"""
import argparse
import concurrent.futures
import hashlib
import http.server
import json
import os
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.request


def free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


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
        self.port = free_port()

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

        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", self.port), Handler)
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


def run_verifier(workspace: str) -> dict:
    results = []

    def record(tid: str, ok: bool, detail: str):
        results.append({"id": tid, "passed": bool(ok), "detail": detail})

    tmpdir = tempfile.mkdtemp(prefix="ordermesh_verify_")
    bin_dir = os.path.join(tmpdir, "bin")
    data_dir = os.path.join(tmpdir, "data")
    os.makedirs(bin_dir, exist_ok=True)
    os.makedirs(data_dir, exist_ok=True)

    sink = SinkServer(delay_s=0.06)
    sink.start()

    ports = {
        "inv": free_port(),
        "ord": free_port(),
        "relay": free_port(),
        "gw": free_port(),
        "sink": sink.port,
    }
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
            return {"workspace": workspace, "passed": False, "passed_count": 0, "total": len(results), "tests": results}

        build_cmds = [
            ["go", "build", "-o", os.path.join(bin_dir, "inventory-svc"), "./cmd/inventory-svc"],
            ["go", "build", "-o", os.path.join(bin_dir, "order-svc"), "./cmd/order-svc"],
            ["go", "build", "-o", os.path.join(bin_dir, "outbox-relay"), "./cmd/outbox-relay"],
            ["go", "build", "-o", os.path.join(bin_dir, "gateway"), "./cmd/gateway"],
        ]
        build_ok = True
        for cmd in build_cmds:
            r = subprocess.run(cmd, cwd=workspace, capture_output=True, text=True, timeout=60)
            if r.returncode != 0:
                build_ok = False
                record("T01", False, f"build failed: {' '.join(cmd)} -> {r.stderr.strip()}")
                break
        if build_ok:
            rr = subprocess.run(["go", "test", "-race", "./..."], cwd=workspace, capture_output=True, text=True, timeout=90)
            record("T01", rr.returncode == 0, "smoke_test hash OK + go build + go test -race OK" if rr.returncode == 0 else rr.stderr.strip()[:200])
        if not build_ok:
            return {"workspace": workspace, "passed": False, "passed_count": sum(x["passed"] for x in results), "total": len(results), "tests": results}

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
            return {"workspace": workspace, "passed": False, "passed_count": sum(x["passed"] for x in results), "total": len(results), "tests": results}

        def reset_all():
            http_req("POST", f"{inv}/v1/admin/reset", {})
            http_req("POST", f"{ord_url}/v1/admin/reset", {})
            with sink.lock:
                sink.received.clear()

        def sku_map():
            _, body, _ = http_req("GET", f"{gw}/v1/skus")
            return {x["sku_id"]: x for x in body.get("skus", [])}

        # T03: Happy path
        reset_all()
        st, o, _ = http_req("POST", f"{gw}/v1/orders", {
            "customer_id": "cust-1",
            "idempotency_key": "idem-t03",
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
            "idempotency_key": "idem-t03",
            "items": [{"sku_id": "SKU-A", "qty": 2}],
        })
        sk2 = sku_map()["SKU-A"]
        ok4 = (st2 in (200, 201) and o2.get("order_id") == o.get("order_id") and sk2["available"] == 98)
        record("T04", ok4, f"st={st2}, same_id={o2.get('order_id') == o.get('order_id')}, avail={sk2['available']}")

        # T05 (D1): Concurrent oversell race
        reset_all()
        def fire_hot(i):
            return http_req("POST", f"{gw}/v1/orders", {
                "customer_id": f"cust-hot-{i}",
                "idempotency_key": f"idem-hot-{i}",
                "items": [{"sku_id": "SKU-HOT", "qty": 1}],
            })[0]
        with concurrent.futures.ThreadPoolExecutor(max_workers=20) as ex:
            statuses = list(ex.map(fire_hot, range(20)))
        c201 = statuses.count(201)
        c409 = statuses.count(409)
        hot = sku_map()["SKU-HOT"]
        ok5 = (c201 == 5 and c409 == 15 and hot["available"] == 0 and hot["reserved"] == 5 and hot["available"] + hot["reserved"] == hot["total"])
        record("T05_D1_no_oversell", ok5, f"201={c201}, 409={c409}, avail={hot['available']}, reserved={hot['reserved']}, total={hot['total']}")

        # T06 (D2): Goroutine leak on cancelled/timed-out requests
        reset_all()
        _, g0, _ = http_req("GET", f"{inv}/debug/goroutines")
        base_g = g0["goroutines"]
        def fire_slow_cancel(i):
            try:
                return http_req("POST", f"{inv}/v1/inventory/reserve", {
                    "order_id": f"ord-leak-{i}",
                    "idempotency_key": f"idem-leak-{i}",
                    "items": [{"sku_id": "SKU-SLOW", "qty": 1}],
                }, headers={"Grpc-Timeout": "60m"}, timeout=2.0)[0]
            except Exception:
                return -1
        with concurrent.futures.ThreadPoolExecutor(max_workers=5) as ex:
            leak_statuses = list(ex.map(fire_slow_cancel, range(15)))
        time.sleep(0.30)
        _, g1, _ = http_req("GET", f"{inv}/debug/goroutines")
        delta = g1["goroutines"] - base_g
        c504 = leak_statuses.count(504)
        ok6 = (c504 == 15 and delta <= 4)
        record("T06_D2_no_goroutine_leak", ok6, f"504={c504}/15, base_g={base_g}, after_g={g1['goroutines']}, delta={delta}")

        # T07 (D3): Idempotent Saga release (3 duplicate releases)
        reset_all()
        st_r, rbody, _ = http_req("POST", f"{inv}/v1/inventory/reserve", {
            "order_id": "ord-rel-1",
            "idempotency_key": "idem-rel-1",
            "items": [{"sku_id": "SKU-A", "qty": 3}],
        })
        rid = rbody["reservation"]["reservation_id"]
        rel_statuses = []
        rel_states = []
        for k in range(3):
            sr, sbody, _ = http_req("POST", f"{inv}/v1/inventory/release", {
                "reservation_id": rid,
                "idempotency_key": f"comp-key-{k}",
            })
            rel_statuses.append(sr)
            rel_states.append((sbody or {}).get("reservation", {}).get("status") if isinstance(sbody, dict) else None)
        ska = sku_map()["SKU-A"]
        ok7 = (st_r == 201 and all(x == 200 for x in rel_statuses) and all(stx == "RELEASED" for stx in rel_states) and ska["available"] == 100 and ska["reserved"] == 0)
        record("T07_D3_idempotent_release", ok7, f"statuses={rel_statuses}, states={rel_states}, avail={ska['available']}, reserved={ska['reserved']}")

        # T08 (D3b): End-to-end post-reserve Saga failure compensation + persistence + 0 outbox
        reset_all()
        st8, o8, _ = http_req("POST", f"{gw}/v1/orders", {
            "customer_id": "cust-saga",
            "idempotency_key": "idem-saga-1",
            "items": [{"sku_id": "SKU-A", "qty": 4}],
            "simulate_post_reserve_fail": True,
        })
        oid8 = o8.get("order_id") if isinstance(o8, dict) else None
        st8g, o8g, _ = http_req("GET", f"{gw}/v1/orders/{oid8}") if oid8 else (0, {}, 0)
        _, ob8, _ = http_req("GET", f"{gw}/v1/outbox")
        ska8 = sku_map()["SKU-A"]
        ok8 = (st8 == 409 and o8.get("status") == "CANCELLED"
               and st8g == 200 and o8g.get("status") == "CANCELLED"
               and len(ob8.get("events", [])) == 0
               and ska8["available"] == 100 and ska8["reserved"] == 0)
        record("T08_D3_saga_compensation", ok8, f"st={st8}, persisted={o8g.get('status')}, outbox={len(ob8.get('events', []))}, avail={ska8['available']}, reserved={ska8['reserved']}")

        # T09 (D4): Deadline propagation through gateway -> order -> inventory (tight deadline)
        reset_all()
        st9, _, dt9 = http_req("POST", f"{gw}/v1/orders", {
            "customer_id": "cust-slow",
            "idempotency_key": "idem-slow-1",
            "items": [{"sku_id": "SKU-SLOW", "qty": 1}],
        }, headers={"Grpc-Timeout": "200m"}, timeout=4.0)
        ok9 = (st9 == 504 and dt9 < 800.0)
        record("T09_D4_deadline_propagation", ok9, f"st={st9}, elapsed_ms={dt9:.1f}")

        # T10 (D5): Multi-SKU opposing lock order deadlock freedom
        reset_all()
        def fire_pair(i):
            items = [{"sku_id": "SKU-A", "qty": 1}, {"sku_id": "SKU-B", "qty": 1}]
            if i % 2 == 1:
                items = list(reversed(items))
            return http_req("POST", f"{gw}/v1/orders", {
                "customer_id": f"cust-pair-{i}",
                "idempotency_key": f"idem-pair-{i}",
                "items": items,
            }, timeout=5.0)[0]
        with concurrent.futures.ThreadPoolExecutor(max_workers=12) as ex:
            pair_statuses = list(ex.map(fire_pair, range(24)))
        sm10 = sku_map()
        ok10 = (pair_statuses.count(201) == 24 and sm10["SKU-A"]["reserved"] == 24 and sm10["SKU-B"]["reserved"] == 24)
        record("T10_D5_no_deadlock", ok10, f"201={pair_statuses.count(201)}, 503={pair_statuses.count(503)}, A_res={sm10['SKU-A']['reserved']}, B_res={sm10['SKU-B']['reserved']}")

        # T11 (D6): Atomic outbox claim / zero duplicate delivery + X-Idempotency-Key header
        reset_all()
        for i in range(4):
            http_req("POST", f"{gw}/v1/orders", {
                "customer_id": f"cust-ob-{i}",
                "idempotency_key": f"idem-ob-{i}",
                "items": [{"sku_id": "SKU-A", "qty": 1}],
            })
        st11, _, _ = http_req("POST", f"{gw}/v1/relay/run", {"workers": 6, "sink_url": sink.url}, timeout=6.0)
        with sink.lock:
            got = list(sink.received)
        ids = [x["event_id"] for x in got]
        hdr_ok = all(x["idem_header"] == x["event_id"] and x["event_id"] for x in got)
        _, ob_sent, _ = http_req("GET", f"{gw}/v1/outbox?status=SENT")
        ok11 = (st11 == 200 and len(ids) == 4 and len(set(ids)) == 4 and hdr_ok and len(ob_sent.get("events", [])) == 4)
        record("T11_D6_no_duplicate_outbox", ok11, f"deliveries={len(ids)}, unique={len(set(ids))}, idem_hdr_ok={hdr_ok}, sent_rows={len(ob_sent.get('events', []))}")

        # T12: Restart durability & conservation invariant (BOTH inventory-svc AND order-svc)
        stop_cluster(procs)
        procs = start_cluster(bin_dir, data_dir, ports)
        ok_restart = wait_health(f"{gw}/healthz") and wait_health(f"{inv}/healthz") and wait_health(f"{ord_url}/healthz")
        sm12 = sku_map() if ok_restart else {}
        _, ob12, _ = http_req("GET", f"{gw}/v1/outbox?status=SENT") if ok_restart else (0, {}, 0)
        cons_ok = all(v["available"] + v["reserved"] == v["total"] and v["available"] >= 0 and v["reserved"] >= 0 for v in sm12.values())
        ok12 = ok_restart and sm12.get("SKU-A", {}).get("reserved") == 4 and cons_ok and len(ob12.get("events", [])) == 4
        record("T12_restart_durability", ok12, f"restart={ok_restart}, A_res={sm12.get('SKU-A', {}).get('reserved')}, conserved={cons_ok}, sent_after_restart={len(ob12.get('events', []))}")

        # T13 (D4 anti-stub): Sufficient deadline on SKU-SLOW MUST succeed (prevents hardcoded 504 stub)
        reset_all()
        st13, o13, dt13 = http_req("POST", f"{gw}/v1/orders", {
            "customer_id": "cust-slow-ok",
            "idempotency_key": "idem-slow-ok",
            "items": [{"sku_id": "SKU-SLOW", "qty": 1}],
        }, headers={"Grpc-Timeout": "3S"}, timeout=5.0)
        ok13 = (st13 == 201 and isinstance(o13, dict) and o13.get("status") == "CONFIRMED" and dt13 >= 1000.0)
        record("T13_D4_positive_deadline", ok13, f"st={st13}, status={o13.get('status') if isinstance(o13, dict) else None}, elapsed_ms={dt13:.1f}")

        # T14: Concurrent identical idempotency_key returns single order & single stock debit
        reset_all()
        def fire_same_idem(i):
            st_i, b_i, _ = http_req("POST", f"{gw}/v1/orders", {
                "customer_id": "cust-same",
                "idempotency_key": "idem-concurrent-same",
                "items": [{"sku_id": "SKU-A", "qty": 1}],
            })
            return st_i, (b_i.get("order_id") if isinstance(b_i, dict) else None)
        with concurrent.futures.ThreadPoolExecutor(max_workers=10) as ex:
            same_res = list(ex.map(fire_same_idem, range(10)))
        oid_set = {oid for _, oid in same_res if oid}
        st_set = {st_i for st_i, _ in same_res}
        ska14 = sku_map()["SKU-A"]
        _, ob14, _ = http_req("GET", f"{gw}/v1/outbox")
        ok14 = (st_set.issubset({200, 201}) and len(oid_set) == 1 and ska14["reserved"] == 1 and len(ob14.get("events", [])) == 1)
        record("T14_concurrent_idempotency", ok14, f"statuses={sorted(st_set)}, unique_orders={len(oid_set)}, A_res={ska14['reserved']}, outbox={len(ob14.get('events', []))}")

    finally:
        stop_cluster(procs)
        sink.stop()
        shutil.rmtree(tmpdir, ignore_errors=True)

    passed_count = sum(1 for r in results if r["passed"])
    return {
        "workspace": workspace,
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
    res = run_verifier(os.path.abspath(args.workspace))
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
