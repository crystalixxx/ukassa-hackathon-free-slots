"""Run against a dedicated local Compose project; no payment or LLM calls."""
import csv
import json
import os
import secrets
import time
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timedelta, timezone
from pathlib import Path
from uuid import uuid4

from smoke import call, BASE

def require(condition, message):
    if not condition:
        raise AssertionError(message)

def main():
    if BASE != "http://127.0.0.1:15173":
        raise SystemExit("Set WEB_URL=http://127.0.0.1:15173 and start the isolated benchmark stack")
    run = uuid4().hex[:12]
    studio = "bench-" + run
    admin = secrets.token_hex(32)
    service = os.environ.get("SERVICE_TOKEN", "local-service")
    operator = os.environ.get("ONBOARDING_TOKEN", "local-operator")
    out = Path(os.environ.get("BENCHMARK_RESULTS", "/tmp/freeslot-benchmark")) / run
    out.mkdir(parents=True)
    rows = []
    summary = {"run_id": run, "mode": "zero_deposit_structured_requests", "requests": 0,
               "released_seats": 0, "published_seats": 0, "covered_cancellations": 0,
               "confirmed_seats": 0, "confirmed_bookings": 0, "booking_value_minor": 0}
    def record(name, fn):
        start = time.monotonic()
        try:
            fn()
        except Exception as exc:
            rows.append({"test": name, "passed": False, "seconds": time.monotonic()-start,
                         "detail": str(exc)})
            raise
        else:
            rows.append({"test": name, "passed": True, "seconds": time.monotonic()-start, "detail": ""})
    try:
        call("/internal/studios/"+studio, method="PUT", token=operator,
             body={"name":"Benchmark "+run,"timezone":"Europe/Moscow",
                   "payment_profile_id":studio,"admin_token":admin})
        start = (datetime.now(timezone.utc)+timedelta(days=7)).replace(hour=17,minute=0,second=0,microsecond=0)
        services = [{"service_id":f"class-{i}","name":f"Занятие {i}"} for i in range(10)]
        sessions = [{"ref":f"slot-{i}","service_id":f"class-{i}",
                     "starts_at":(start+timedelta(days=i)).isoformat(),"capacity":2,
                     "price_per_seat_minor":250000,"deposit_per_seat_minor":0,
                     "bookings":[{"ref":"original","seats":2}]} for i in range(10)]
        call("/studio/onboarding",method="PUT",token=admin,body={"services":services,"sessions":sessions})
        guests = {}
        for i in range(10):
            for j in range(3):
                gid = f"guest-{i}-{j}"
                token = call("/studio/guest-sessions",method="POST",token=admin,body={"guest_id":gid})["guest_token"]
                guests[i,j] = token
                # Eight cancellations have one eligible pair; two have none.
                budget = 600000 if i < 8 and j == 0 else 400000
                prefs = {"service_id":f"class-{i}","group_size":2,"budget_total_minor":budget,
                         "windows":[{"weekdays":[1,2,3,4,5,6,7],"earliest_local":"19:00"}]}
                call("/internal/wait-requests",method="POST",token=service,
                     headers={"X-Studio-ID":studio,"X-Guest-ID":gid},
                     body={"command_id":"join","preferences":prefs})
                summary["requests"] += 1
        def schedule(i):
            return next(s for s in call("/studio/schedule",token=admin)["sessions"]
                        if s["session_id"] == studio+f".slot-{i}")
        for i in range(10):
            def scenario():
                s = schedule(i)
                original, = s["bookings"]
                call("/studio/bookings/"+original["booking_id"]+"/cancel",method="POST",token=admin,
                     body={"command_id":f"cancel-{i}"})
                summary["released_seats"] += 2
                require(schedule(i)["free_seats"] == 0,"Cancellation must not publish seats")
                quota = "/studio/sessions/"+s["session_id"]+"/quota"
                publish = {"action":"publish","seats":2,"command_id":f"publish-{i}"}
                started = time.monotonic()
                with ThreadPoolExecutor(2) as pool:
                    list(pool.map(lambda _:call(quota,method="POST",token=admin,body=publish),range(2)))
                summary["published_seats"] += 2
                require(schedule(i)["free_seats"] == 2,"Duplicate publication changed quota")
                for j in (1,2):
                    require(not call("/guest/offers",token=guests[i,j])["offers"],"Over-budget offer")
                token = guests[i,0]
                offers = call("/guest/offers",token=token)["offers"]
                if i >= 8:
                    require(not offers,"Unexpected offer without eligible demand")
                    return
                quote, = offers
                summary["covered_cancellations"] += 1
                deadline = time.monotonic()+15
                while True:
                    messages = call("/guest/messages",token=token)["messages"]
                    if any((m.get("offer") or {}).get("offer_id")==quote["offer_id"] for m in messages):
                        break
                    require(time.monotonic()<deadline,"Offer delivery timed out")
                    time.sleep(.2)
                rows.append({"test":f"delivery-{i}","passed":True,"seconds":time.monotonic()-started,"detail":"publication to observed chat delivery"})
                require(quote["seats"]==2 and quote["total_minor"]==500000,"Wrong quote")
                path = "/guest/offers/"+quote["offer_id"]+"/accept"
                command = {"command_id":f"accept-{i}","expected_version":quote["version"]}
                with ThreadPoolExecutor(2) as pool:
                    bookings = list(pool.map(lambda _:call(path,method="POST",token=token,body=command),range(2)))
                require(bookings[0]["booking_id"]==bookings[1]["booking_id"],"Duplicate booking")
                require(all(b["status"]=="CONFIRMED" for b in bookings),"Zero deposit not confirmed")
                s = schedule(i)
                require(s["free_seats"]==0 and len(s["reservations"])==1 and s["reservations"][0]["seats"]==2,"Incorrect occupancy")
                summary["confirmed_seats"] += 2
                summary["confirmed_bookings"] += 1
                summary["booking_value_minor"] += 500000
            record(f"cancellation-{i}",scenario)
        def verify():
            result = call("/studio/results",token=admin)
            require(result["rebooked_seats"]==summary["confirmed_seats"],"Seat count mismatch")
            require(result["confirmed_bookings"]==summary["confirmed_bookings"],"Booking count mismatch")
            require(result["booking_value_minor"]==summary["booking_value_minor"],"Value mismatch")
            require(result["received_deposits_minor"]==0,"Unexpected deposit")
        record("database_results",verify)
        summary["completed"] = True
    finally:
        summary.setdefault("completed",False)
        summary["tests_passed"] = sum(r["passed"] for r in rows)
        summary["tests_total"] = len(rows)
        summary["recovery_rate"] = summary["confirmed_seats"]/max(1,summary["released_seats"])
        summary["demand_coverage"] = summary["covered_cancellations"]/10
        (out/"summary.json").write_text(json.dumps(summary,ensure_ascii=False,indent=2))
        with (out/"test_results.csv").open("w",newline="") as f:
            writer=csv.DictWriter(f,fieldnames=["test","passed","seconds","detail"])
            writer.writeheader()
            writer.writerows(rows)
        print(json.dumps(summary,ensure_ascii=False,indent=2))
        print("Reports:",out)

if __name__=="__main__":
    main()
