"""Import actual benchmark reports into local VictoriaMetrics; no API/payment calls."""
import argparse
import csv
import hashlib
import json
import math
import statistics
from pathlib import Path
from urllib.request import Request, urlopen
from urllib.parse import urlsplit


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for name in ("business", "llm", "concurrency"):
        p.add_argument("--"+name, type=Path, required=True, help="path to summary.json")
    p.add_argument("--payment", type=Path, help="path to live payment summary.json")
    p.add_argument("--admin", type=Path, help="CSV: scenario,manual_seconds,freeslot_seconds")
    p.add_argument("--url", default="http://127.0.0.1:18429")
    p.add_argument("--dry-run", action="store_true")
    args = p.parse_args()
    u = urlsplit(args.url)
    if u.scheme != "http" or u.hostname not in ("127.0.0.1", "localhost") or u.path not in ("", "/") or u.query or u.fragment or u.username:
        p.error("Use a local VictoriaMetrics HTTP URL")
    sources = {}
    values = {}
    digest = hashlib.sha256()

    def load(name):
        path = getattr(args, name)
        raw = path.read_bytes()
        digest.update(name.encode()+raw)
        data = json.loads(raw)
        sources[name] = path.parent.name
        return data

    def add(name, value):
        if not isinstance(value, (int, float)) or not math.isfinite(value) or value < 0:
            raise ValueError("Invalid metric: "+name)
        values[name] = int(value) if isinstance(value, bool) else value

    b = load("business")
    if b["mode"] != "zero_deposit_structured_requests" or not b["completed"]:
        raise ValueError("Select a completed structured business benchmark")
    for key in ("requests", "released_seats", "published_seats", "covered_cancellations",
                "confirmed_seats", "confirmed_bookings", "tests_passed", "tests_total",
                "recovery_rate", "demand_coverage"):
        add("business_"+key, b[key])
    add("business_booking_value_rubles", b["booking_value_minor"]/100)
    delivery_file = args.business.with_name("test_results.csv")
    raw = delivery_file.read_bytes()
    digest.update(raw)
    with delivery_file.open(newline="") as f:
        delivery = [float(r["seconds"]) for r in csv.DictReader(f)
                    if r["test"].startswith("delivery-") and r["passed"].lower()=="true"]
    if delivery:
        add("business_delivery_samples", len(delivery))
        add("business_delivery_mean_seconds", statistics.mean(delivery))
        add("business_delivery_median_seconds", statistics.median(delivery))

    l = load("llm")
    if l["mode"] != "live_model_decisions_synthetic_context":
        raise ValueError("Wrong LLM report")
    for key in ("total", "passed", "api_errors", "accuracy", "mean_seconds", "median_seconds", "p95_seconds"):
        add("llm_"+key, l[key])

    c = load("concurrency")
    rows = c["results"]
    if len(rows) != c["rounds"] or sum(r["passed"] for r in rows) != c["passed"]:
        raise ValueError("Inconsistent concurrency report")
    add("race_rounds", c["rounds"])
    add("race_passed", c["passed"])
    add("race_offers", c["offers"])
    measured = [r for r in rows if "reserved_seats" in r and "manual_seats" in r and "confirmed" in r]
    add("race_occupancy_checked", len(measured))
    if measured:
        add("race_overbooked_rounds", sum(r["reserved_seats"]+r["manual_seats"]>2 for r in measured))
        add("race_multiple_winner_rounds", sum(r["confirmed"]>1 for r in measured))
    durations = [r["seconds"] for r in rows if "seconds" in r]
    if durations:
        add("race_mean_seconds", statistics.mean(durations))

    if args.payment:
        pay = load("payment")
        if pay["mode"] != "live_mcp_manual_sandbox_payment":
            raise ValueError("Wrong live payment report")
        add("payment_completed", pay["completed"])
        add("payment_checks_passed", pay["checks_passed"])
        add("payment_checks_expected", pay["checks_expected"])
        if "invoice_ready_seconds" in pay:
            add("payment_invoice_ready_seconds", pay["invoice_ready_seconds"])
        if pay["completed"]:
            for key in ("confirmed_bookings", "confirmed_seats"):
                add("payment_"+key, pay[key])
            add("payment_booking_value_rubles", pay["booking_value_minor"]/100)
            add("payment_deposit_rubles", pay["received_deposit_minor"]/100)

    if args.admin:
        raw = args.admin.read_bytes()
        digest.update(raw)
        with args.admin.open(newline="") as f:
            pairs = list(csv.DictReader(f))
        if not pairs or len({r["scenario"] for r in pairs}) != len(pairs):
            raise ValueError("Use one row per distinct paired scenario")
        manual = [float(r["manual_seconds"]) for r in pairs]
        freeslot = [float(r["freeslot_seconds"]) for r in pairs]
        if any(not math.isfinite(v) or v <= 0 for v in manual+freeslot):
            raise ValueError("All durations must be positive finite seconds")
        add("admin_pairs", len(pairs))
        add("admin_manual_mean_seconds", statistics.mean(manual))
        add("admin_freeslot_mean_seconds", statistics.mean(freeslot))
        # Signed savings can be negative: do not hide regressions.
        values["admin_savings_ratio"] = 1-sum(freeslot)/sum(manual)

    bundle = digest.hexdigest()[:16]
    lines = [f'freeslot_benchmark_info{{bundle="{bundle}"}} 1']
    lines += [f'freeslot_benchmark_{name}{{bundle="{bundle}"}} {value}'
              for name, value in sorted(values.items())]
    payload = ("\n".join(lines)+"\n").encode()
    if args.dry_run:
        print(payload.decode(), end="")
    else:
        req = Request(args.url.rstrip("/")+"/api/v1/import/prometheus", data=payload,
                      headers={"Content-Type": "text/plain"}, method="POST")
        with urlopen(req, timeout=15) as response:
            if response.status not in (200, 204):
                raise RuntimeError(f"Import HTTP {response.status}")
    print(json.dumps({"bundle":bundle,"reports":sources,"metrics":len(lines),
                      "dry_run":args.dry_run}, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
