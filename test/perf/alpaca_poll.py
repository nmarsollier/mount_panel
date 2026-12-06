#!/usr/bin/env python3
"""Standalone Alpaca read-only polling workload (PERF01 validation).

Issues GET property requests against an ASCOM Alpaca telescope device at a fixed
cycle rate for a bounded interval, measures per-request monotonic latency and
classifies errors, then writes a self-describing CSV and prints a summary.

Standard library only. It is a test utility, not production instrumentation, and
it never issues movement, tracking or configuration mutation commands — only
read-only property polling.

Example:

    python3 test/perf/alpaca_poll.py --rate 5 --duration 60 --out run.csv
"""

import argparse
import csv
import json
import math
import socket
import statistics
import sys
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

# Read-only MOUNT STATE consumers (100 ms freshness) — the default set.
STATE_PROPERTIES = [
    "rightascension",
    "declination",
    "siderealtime",
    "sideofpier",
    "slewing",
    "tracking",
    "athome",
    "atpark",
]

# Read-only CONFIG_GET consumers (1000 ms freshness) — a separate experiment.
CONFIG_PROPERTIES = [
    "sitelatitude",
    "sitelongitude",
    "siteelevation",
    "guideraterightascension",
    "guideratedeclination",
]

# Read-only IsPulseGuiding consumer (50 ms freshness) — a separate experiment.
PULSE_PROPERTIES = ["ispulseguiding"]

PRESETS = {
    "state": STATE_PROPERTIES,
    "config": CONFIG_PROPERTIES,
    "pulse": PULSE_PROPERTIES,
}

# CSV columns. Run metadata is repeated on every row so the file is self-contained
# and reproducible; the per-request columns carry the measurement.
CSV_COLUMNS = [
    "start_ms", "end_ms", "base_url", "device", "client_id", "property",
    "rate_hz", "warmup_s", "duration_s", "clients", "timeout_s",
    "ts_ms", "latency_ms", "category", "error_number", "error_message",
]


def build_url(base, device, prop, client_id, txn):
    query = urllib.parse.urlencode({
        "ClientID": client_id,
        "ClientTransactionID": txn,
    })
    base = base.rstrip("/")
    return f"{base}/api/v1/telescope/{device}/{prop}?{query}"


def classify(body, ts_ms, latency_ms):
    """Classify a decoded HTTP body. Returns (category, error_number, message)."""
    try:
        obj = json.loads(body)
    except ValueError:
        return ("malformed", -1, "non-JSON response")
    if not isinstance(obj, dict):
        return ("malformed", -1, "response is not a JSON object")
    en = obj.get("ErrorNumber")
    if not isinstance(en, int) or isinstance(en, bool):
        return ("malformed", -1, "missing or non-integer ErrorNumber")
    em = obj.get("ErrorMessage", "")
    if en != 0:
        return ("alpaca", en, em)
    if "Value" not in obj:
        return ("malformed", -1, "success missing Value")
    return ("ok", 0, "")


def poll_once(base, device, prop, client_id, txn, timeout):
    """One GET. Returns (ts_ms, latency_ms, category, error_number, message).

    ts_ms is wall-clock unix ms (for SQLite audit correlation); latency_ms is
    monotonic (perf_counter). A worker never raises out of this function.
    """
    url = build_url(base, device, prop, client_id, txn)
    start_perf = time.perf_counter()
    ts_ms = int(time.time() * 1000)
    try:
        with urllib.request.urlopen(url, timeout=timeout) as resp:
            body = resp.read().decode("utf-8", "replace")
            latency_ms = (time.perf_counter() - start_perf) * 1000.0
            category, en, msg = classify(body, ts_ms, latency_ms)
            return (ts_ms, latency_ms, category, en, msg)
    except urllib.error.HTTPError as e:
        latency_ms = (time.perf_counter() - start_perf) * 1000.0
        return (ts_ms, latency_ms, "http", e.code, str(e.reason))
    except urllib.error.URLError as e:
        latency_ms = (time.perf_counter() - start_perf) * 1000.0
        return (ts_ms, latency_ms, "transport", -1, str(e.reason))
    except (socket.timeout, TimeoutError) as e:
        latency_ms = (time.perf_counter() - start_perf) * 1000.0
        return (ts_ms, latency_ms, "transport", -1, str(e))
    except OSError as e:
        latency_ms = (time.perf_counter() - start_perf) * 1000.0
        return (ts_ms, latency_ms, "transport", -1, str(e))
    except Exception as e:  # defensive: never terminate a worker
        latency_ms = (time.perf_counter() - start_perf) * 1000.0
        return (ts_ms, latency_ms, "transport", -1, str(e))


def worker(client_id, base, device, props, rate, end_perf, timeout,
           results, lock, record, txn):
    """Rate-limited poller for one client until the monotonic deadline `end_perf`.

    The deadline is checked before each request; an in-flight request completes.
    A cycle that overruns its period does not catch up (no backlog). `txn` is a
    one-element list carrying the client's monotonic transaction id across phases.
    """
    period = 1.0 / rate
    next_cycle = time.perf_counter()
    while True:
        for prop in props:
            now = time.perf_counter()
            if now >= end_perf:
                return
            txn[0] += 1
            ts_ms, latency_ms, category, en, msg = poll_once(
                base, device, prop, client_id, txn[0], timeout)
            if record:
                with lock:
                    results.append(
                        (client_id, prop, ts_ms, latency_ms, category, en, msg))
        next_cycle += period
        delay = next_cycle - time.perf_counter()
        if delay > 0:
            time.sleep(delay)
        else:
            next_cycle = time.perf_counter()


def pct(sorted_values, p):
    """Nearest-rank percentile."""
    if not sorted_values:
        return None
    idx = int(math.ceil(p / 100.0 * len(sorted_values))) - 1
    idx = max(0, min(idx, len(sorted_values) - 1))
    return sorted_values[idx]


def fmt_latencies(label, values):
    if not values:
        return f"  {label}: (none)"
    s = sorted(values)
    return (f"  {label}: n={len(s)} median={statistics.median(s):.3f} "
            f"p95={pct(s, 95):.3f} max={s[-1]:.3f}")


def main(argv):
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--base", default="http://localhost:11111", help="Alpaca base URL")
    ap.add_argument("--device", type=int, default=0, help="Alpaca device number")
    ap.add_argument("--properties", default=None,
                    help="comma-separated property list (overrides --preset)")
    ap.add_argument("--preset", choices=sorted(PRESETS), default="state",
                    help="property preset (default: state)")
    ap.add_argument("--rate", type=float, default=5.0,
                    help="polling cycles per second (default 5)")
    ap.add_argument("--warmup", type=float, default=10.0, help="warm-up seconds")
    ap.add_argument("--duration", type=float, default=60.0, help="measured seconds")
    ap.add_argument("--clients", type=int, default=1, help="concurrent clients")
    ap.add_argument("--timeout", type=float, default=5.0,
                    help="per-request HTTP timeout (seconds)")
    ap.add_argument("--out", default="alpaca_poll.csv", help="CSV output path")
    args = ap.parse_args(argv)

    if args.properties:
        props = [p.strip() for p in args.properties.split(",") if p.strip()]
    else:
        props = PRESETS[args.preset]
    if not props:
        ap.error("empty property set")
    for name, value in (("--rate", args.rate), ("--timeout", args.timeout)):
        if not isinstance(value, (int, float)) or not math.isfinite(value) or value <= 0:
            ap.error(f"{name} must be a finite number > 0")
    for name, value in (("--warmup", args.warmup), ("--duration", args.duration)):
        if not isinstance(value, (int, float)) or not math.isfinite(value) or value < 0:
            ap.error(f"{name} must be a finite number >= 0")
    if args.clients < 1:
        ap.error("--clients must be >= 1")

    # Per-client monotonic transaction id, shared across warm-up and measurement.
    txns = {cid: [0] for cid in range(1, args.clients + 1)}

    # Warm-up phase: same clients/rate/properties, discarded, txn preserved.
    warmup_end = time.perf_counter() + args.warmup
    warmup_threads = []
    for cid in range(1, args.clients + 1):
        t = threading.Thread(
            target=worker,
            args=(cid, args.base, args.device, props, args.rate, warmup_end,
                  args.timeout, None, None, False, txns[cid]),
            daemon=True,
        )
        warmup_threads.append(t)
        t.start()
    for t in warmup_threads:
        t.join()

    # Measurement phase.
    start_ms = int(time.time() * 1000)
    start_perf = time.perf_counter()
    measure_end = start_perf + args.duration
    results = []
    lock = threading.Lock()
    measure_threads = []
    for cid in range(1, args.clients + 1):
        t = threading.Thread(
            target=worker,
            args=(cid, args.base, args.device, props, args.rate, measure_end,
                  args.timeout, results, lock, True, txns[cid]),
            daemon=True,
        )
        measure_threads.append(t)
        t.start()
    for t in measure_threads:
        t.join()

    end_ms = int(time.time() * 1000)
    end_perf = time.perf_counter()
    duration_s = end_perf - start_perf  # monotonic measurement duration

    with open(args.out, "w", newline="") as f:
        w = csv.writer(f)
        w.writerow(CSV_COLUMNS)
        for (client_id, prop, ts_ms, latency_ms, category, en, msg) in results:
            w.writerow([
                start_ms, end_ms, args.base, args.device, client_id, prop,
                args.rate, args.warmup, args.duration, args.clients, args.timeout,
                ts_ms, round(latency_ms, 3), category, en, msg,
            ])

    ok_lat = [r[3] for r in results if r[4] == "ok"]
    fail_lat = [r[3] for r in results if r[4] != "ok"]
    ok = len(ok_lat)
    by_cat = {}
    for r in results:
        by_cat[r[4]] = by_cat.get(r[4], 0) + 1

    print("PERF01 Alpaca polling workload summary")
    print(f"  base={args.base} device={args.device} preset={args.preset} "
          f"rate={args.rate} Hz warmup={args.warmup}s duration={args.duration}s "
          f"clients={args.clients}")
    print(f"  properties={len(props)}: {','.join(props)}")
    print(f"  start_ms={start_ms} end_ms={end_ms} duration_s={duration_s:.3f} (monotonic)")
    print(f"  attempted={len(results)} attempted_rate={len(results) / max(duration_s, 1e-9):.2f}/s")
    print(f"  ok={ok} ok_rate={ok / max(duration_s, 1e-9):.2f}/s errors={by_cat}")
    print(fmt_latencies("ok_latency_ms", ok_lat))
    print(fmt_latencies("failed_latency_ms", fail_lat))
    print(f"  csv={args.out}")


if __name__ == "__main__":
    main(sys.argv[1:])
