"""Opt-in sandbox checkout test on a fresh isolated Compose stack."""
import json
import os
import time
from pathlib import Path
from uuid import uuid4

from smoke import BASE, call


def require(condition, message):
    if not condition:
        raise AssertionError(message)


def main():
    if BASE != "http://127.0.0.1:15174" or os.environ.get("RUN_LIVE_PAYMENT_TEST") != "1":
        raise SystemExit("Use the isolated port 15174 and explicitly confirm a sandbox shop with RUN_LIVE_PAYMENT_TEST=1")
    run = uuid4().hex[:12]
    out = Path("/tmp/freeslot-live-payment") / run
    out.mkdir(parents=True)
    admin, guest = "local-studio", "local-guest"
    service = os.environ.get("SERVICE_TOKEN", "local-service")
    headers = {"X-Studio-ID": "studio-clay", "X-Guest-ID": "guest-pair"}
    rows = []
    summary = {"run_id": run, "mode": "live_mcp_manual_sandbox_payment", "completed": False}

    def passed(name, **details):
        row = {"test": name, "passed": True, **details}
        rows.append(row)
        print(json.dumps(row, ensure_ascii=False), flush=True)

    def schedule():
        return next(s for s in call("/studio/schedule", token=admin)["sessions"]
                    if s["session_id"] == "ses-fri-01")

    def results():
        return call("/studio/results", token=admin)

    try:
        s = schedule()
        require(s["published_seats"] == 0 and not s["reservations"]
                and {b["booking_id"] for b in s["bookings"]} == {"seed-1", "seed-2"},
                "Use a fresh dedicated demo database; do not retry invoice creation blindly")
        require(results()["confirmed_bookings"] == 0, "Expected a clean studio")
        offers = call("/guest/offers", token=guest)
        require(offers["accepts_deposits"] and not offers["offers"], "Payment shop unavailable or existing offer")
        call("/internal/wait-requests", method="POST", token=service, headers=headers,
             body={"command_id": run+"-join", "preferences": {
                 "service_id": "wheel", "group_size": 2, "budget_total_minor": 600000,
                 "windows": [{"weekdays": [5], "earliest_local": "19:00"}]}})
        for seed in ("seed-1", "seed-2"):
            call("/studio/bookings/"+seed+"/cancel", method="POST", token=admin,
                 body={"command_id": run+"-"+seed})
        require(schedule()["free_seats"] == 0, "Cancellation unexpectedly published seats")
        call("/studio/sessions/ses-fri-01/quota", method="POST", token=admin,
             body={"action": "publish", "seats": 2, "command_id": run+"-publish"})
        quote, = call("/guest/offers", token=guest)["offers"]
        require(quote["seats"] == 2 and quote["total_minor"] == 500000
                and quote["deposit_minor"] == 100000, "Unexpected offer terms")
        passed("offer_terms")
        path = "/guest/offers/"+quote["offer_id"]+"/accept"
        command = {"command_id": run+"-accept", "expected_version": quote["version"]}
        started = time.monotonic()
        booking = call(path, method="POST", token=guest, body=command)
        bid = booking["booking_id"]
        summary["booking_id"] = bid
        require(booking["status"] == "AWAITING_PAYMENT", "Confirmed before payment")
        s = schedule()
        require(s["free_seats"] == 0 and len(s["reservations"]) == 1
                and s["reservations"][0]["seats"] == 2
                and s["reservations"][0]["status"] == "held", "Missing hold")
        passed("hold_before_payment")

        def status():
            return call("/guest/bookings/"+bid, token=guest)

        deadline = time.monotonic()+90
        while True:
            b = status()
            inv = b.get("invoice") or {}
            require(b["status"] == "AWAITING_PAYMENT", "Unexpected booking status before payment")
            if inv.get("state") == "PENDING" and inv.get("url"):
                break
            require(inv.get("state") != "REVIEW", "Invoice requires reconciliation; do not create another")
            require(time.monotonic() < deadline, "Invoice issuance timed out; inspect existing booking")
            time.sleep(1)
        require(inv["amount_minor"] == 100000 and inv["currency"] == "RUB", "Wrong deposit")
        require(inv["url"].startswith("https://") and inv.get("invoice_id"), "Invalid invoice")
        iid = inv["invoice_id"]
        summary["invoice_id"] = iid
        summary["invoice_ready_seconds"] = time.monotonic()-started
        passed("live_invoice_created", seconds=summary["invoice_ready_seconds"])
        retry = call(path, method="POST", token=guest, body=command)
        require(retry["booking_id"] == bid and status()["invoice"]["invoice_id"] == iid, "Duplicate booking or invoice")
        passed("accept_retry_same_invoice")
        check = call("/internal/tools/check_deposit_invoice", method="POST", token=service,
                     headers=headers, body={"booking_id": bid})
        require(check["invoice_id"] == iid and check["state"] == "PENDING"
                and status()["status"] == "AWAITING_PAYMENT"
                and results()["received_deposits_minor"] == 0, "Unpaid booking was confirmed")
        passed("unpaid_not_confirmed")
        print("\nOpen this link locally ONLY with sandbox payment data (do not share the link):", flush=True)
        print(inv["url"], flush=True)
        print("Waiting for verified payment. Do not use a real card.", flush=True)
        deadline = started+14*60
        while True:
            b = status()
            if b["status"] == "CONFIRMED":
                break
            require(b["status"] == "AWAITING_PAYMENT", "Booking canceled before payment")
            require((b.get("invoice") or {}).get("state") != "REVIEW", "Payment requires reconciliation")
            require(time.monotonic() < deadline, "Payment not confirmed within test window")
            time.sleep(2)
        require(b["invoice"]["state"] == "PAID" and b["invoice"]["invoice_id"] == iid,
                "Confirmation without matching paid invoice")
        passed("verified_payment")
        s, r = schedule(), results()
        require(s["free_seats"] == 0 and len(s["reservations"]) == 1
                and s["reservations"][0]["status"] == "confirmed"
                and s["reservations"][0]["seats"] == 2, "Wrong final inventory")
        require(r["confirmed_bookings"] == 1 and r["rebooked_seats"] == 2
                and r["booking_value_minor"] == 500000 and r["received_deposits_minor"] == 100000,
                "Wrong final business totals")
        passed("final_inventory_and_business_totals")
        summary.update({"completed": True, "confirmed_bookings": 1, "confirmed_seats": 2,
                        "booking_value_minor": 500000, "received_deposit_minor": 100000})
    except Exception as exc:
        summary["error"] = str(exc)
        raise
    finally:
        summary["checks_passed"] = len(rows)
        summary["checks_expected"] = 7
        (out/"summary.json").write_text(json.dumps(summary, ensure_ascii=False, indent=2))
        (out/"checks.json").write_text(json.dumps(rows, ensure_ascii=False, indent=2))
        print(json.dumps(summary, ensure_ascii=False, indent=2), flush=True)
        print("Reports:", out, flush=True)


if __name__ == "__main__":
    main()
