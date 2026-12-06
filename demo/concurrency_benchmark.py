import json
import secrets
import time
from concurrent.futures import ThreadPoolExecutor
from threading import Barrier
from datetime import datetime, timedelta, timezone
from pathlib import Path
from uuid import uuid4
from smoke import call, BASE

def main():
    if BASE != "http://127.0.0.1:15173":
        raise SystemExit("Use isolated benchmark stack")
    run = uuid4().hex[:12]
    studio = "race-" + run
    admin = secrets.token_hex(32)
    out = Path("/tmp/freeslot-concurrency") / run
    out.mkdir(parents=True)
    rows = []
    call("/internal/studios/"+studio, method="PUT", token="local-operator",
         body={"name":"Race "+run,"timezone":"Europe/Moscow","payment_profile_id":studio,"admin_token":admin})
    start = (datetime.now(timezone.utc)+timedelta(days=7)).replace(hour=17,minute=0,second=0,microsecond=0)
    call("/studio/onboarding",method="PUT",token=admin,body={
        "services":[{"service_id":f"class-{i}","name":f"Class {i}"} for i in range(10)],
        "sessions":[{"ref":f"slot-{i}","service_id":f"class-{i}","starts_at":(start+timedelta(days=i)).isoformat(),
        "capacity":2,"price_per_seat_minor":250000,"deposit_per_seat_minor":0,
        "bookings":[{"ref":"original","seats":2}]} for i in range(10)]})
    def schedule(i):
        return next(s for s in call("/studio/schedule",token=admin)["sessions"] if s["session_id"]==studio+f".slot-{i}")
    for i in range(10):
        row={"round":i+1,"passed":False}
        try:
            tokens=[]
            for j in range(5):
                gid=f"guest-{i}-{j}"
                tokens.append(call("/studio/guest-sessions",method="POST",token=admin,body={"guest_id":gid})["guest_token"])
                call("/internal/wait-requests",method="POST",token="local-service",headers={"X-Studio-ID":studio,"X-Guest-ID":gid},
                     body={"command_id":"join","preferences":{"service_id":f"class-{i}","group_size":2,"budget_total_minor":600000,
                     "windows":[{"weekdays":[1,2,3,4,5,6,7],"earliest_local":"19:00"}]}})
            s=schedule(i)
            call("/studio/bookings/"+s["bookings"][0]["booking_id"]+"/cancel",method="POST",token=admin,body={"command_id":f"cancel-{i}"})
            call("/studio/sessions/"+s["session_id"]+"/quota",method="POST",token=admin,body={"action":"publish","seats":2,"command_id":f"publish-{i}"})
            offers=[(token,q) for token in tokens for q in call("/guest/offers",token=token)["offers"]]
            row["offers"]=len(offers)
            assert len(offers)==1, "Expected queue to allocate exactly one offer"
            token,q=offers[0]
            barrier=Barrier(2)
            def attempt(kind):
                barrier.wait(timeout=10)
                try:
                    if kind=="guest":
                        result=call("/guest/offers/"+q["offer_id"]+"/accept",method="POST",token=token,
                                    body={"command_id":str(uuid4()),"expected_version":q["version"]})
                        return {"kind":kind,"status":result["status"]}
                    call("/studio/sessions/"+s["session_id"]+"/quota",method="POST",token=admin,
                         body={"action":"book","seats":2,"command_id":str(uuid4()),"guest_name":"Manual guest"})
                    return {"kind":kind,"status":"manual_success"}
                except RuntimeError as e:
                    return {"kind":kind,"status":"rejected","detail":str(e)}
            began=time.monotonic()
            with ThreadPoolExecutor(2) as pool:
                results=list(pool.map(attempt,["guest","manual"]))
            row["seconds"]=time.monotonic()-began
            row["results"]=results
            winners=[r for r in results if r["status"] in ("CONFIRMED","manual_success")]
            row["confirmed"]=len(winners)
            current=schedule(i)
            row["reserved_seats"]=sum(r["seats"] for r in current["reservations"])
            row["manual_seats"]=sum(b["seats"] for b in current["bookings"])
            assert len(winners)==1 and row["reserved_seats"]+row["manual_seats"]==2 and current["free_seats"]==0, "Incorrect occupancy or winner count"
            assert all(r["status"] in ("CONFIRMED","manual_success") or (r["status"]=="rejected" and (": 409," in r["detail"] or ": 404," in r["detail"])) for r in results), "Unexpected response"
            row["passed"]=True
        except Exception as e:
            row["error"]=str(e)
        rows.append(row)
        print(json.dumps(row,ensure_ascii=False),flush=True)
    summary={"run_id":run,"rounds":len(rows),"passed":sum(r["passed"] for r in rows),"offers":sum(r.get("offers",0) for r in rows),"results":rows}
    (out/"summary.json").write_text(json.dumps(summary,indent=2,ensure_ascii=False))
    print("Reports:",out)
    if summary["passed"]!=10: raise SystemExit(1)

if __name__=="__main__":
    main()
