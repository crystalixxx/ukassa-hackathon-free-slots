"""Exercise operator, administrator, guest, Agent and Checkout in two new studios."""
import copy
import json
import os
import secrets
import time
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timedelta, timezone
from pathlib import Path
from uuid import uuid4

from smoke import call

OPERATOR = os.environ.get("ONBOARDING_TOKEN", "local-operator")
SERVICE = os.environ.get("SERVICE_TOKEN", "local-service")
GUEST_ID = "pair"


def connect_studio(zone, price, deposit, start):
    studio = "smoke-" + uuid4().hex
    admin = secrets.token_hex(32)
    setup = {"name": "Проверка акварели", "timezone": zone,
             "payment_profile_id": studio, "admin_token": admin}
    path = "/internal/studios/" + studio
    call(path, method="PUT", token=SERVICE, body=setup, expected=403)
    call(path, method="PUT", token=OPERATOR, body={**setup, "timezone": "Invalid/Zone"}, expected=400)
    profile = call(path, method="PUT", token=OPERATOR, body=setup)
    assert profile["studio_id"] == studio and not profile["configured"] and not profile["accepts_deposits"]
    assert call(path, method="PUT", token=OPERATOR, body=setup) == profile
    call(path, method="PUT", token=OPERATOR, body={**setup, "payment_profile_id": "changed"}, expected=409)

    catalog = json.loads(Path(__file__).with_name("onboarding_catalog.json").read_text())
    session = catalog["sessions"][0]
    session.update(starts_at=start.isoformat(), price_per_seat_minor=price, deposit_per_seat_minor=deposit)
    invalid = copy.deepcopy(catalog)
    invalid["sessions"][0]["capacity"] = 1
    call("/studio/onboarding", method="PUT", token=admin, body=invalid, expected=400)
    assert call("/studio/schedule", token=admin)["sessions"] == []
    with ThreadPoolExecutor(2) as pool:
        results = list(pool.map(lambda _: call("/studio/onboarding", method="PUT", token=admin, body=catalog), range(2)))
    assert results[0] == results[1] == call("/studio/onboarding", token=admin)
    assert results[0]["configured"] and results[0]["payment_profile_id"] == studio
    invitation = call("/studio/guest-sessions", method="POST", token=admin, body={"guest_id": GUEST_ID})
    guest = invitation["guest_token"]
    actor = call("/guest/session", token=guest, headers={"X-Studio-ID": "studio-clay"})
    assert actor["studio_id"] == studio and actor["guest_id"] == GUEST_ID
    call("/guest/session", token=admin, expected=403)
    call("/studio/schedule", token=guest, expected=403)
    return studio, admin, guest, catalog


def messages(guest):
    return call("/guest/messages", token=guest)["messages"]


def main():
    # Friday 17:00 UTC is 22:00 in Yekaterinburg and 20:00 in Moscow.
    now = datetime.now(timezone.utc)
    friday = (now + timedelta(days=(4 - now.weekday()) % 7 + 7)).replace(hour=17, minute=0, second=0, microsecond=0)
    studio, admin, guest, catalog = connect_studio("Asia/Yekaterinburg", 180000, 0, friday)
    other, other_admin, other_guest, _ = connect_studio("Europe/Moscow", 250000, 40000, friday)
    actor = {"X-Studio-ID": studio, "X-Guest-ID": GUEST_ID}
    prefs = {"service_id": "watercolor", "group_size": 2, "budget_total_minor": 500000,
             "windows": [{"weekdays": [5], "earliest_local": "21:00"}]}
    call("/internal/wait-requests", method="POST", token=SERVICE, headers=actor,
         body={"command_id": "join", "preferences": prefs,
               "guest_name": "Мария Ивановна Соколова", "guest_phone": "8 (900) 000-00-00"})
    def waitlist():
        return call("/studio/waitlist", token=admin)["requests"]
    row, = waitlist()
    assert row["guest_name"] == "Мария Ивановна Соколова" and row["guest_phone"] == "+79000000000"
    assert row["guest_id"] == GUEST_ID and row["preferences"] == prefs and row["status"] == "waiting"
    assert call("/studio/waitlist", token=other_admin)["requests"] == []
    call("/studio/waitlist", token=guest, expected=403)
    ctx = call("/internal/guest-context", token=SERVICE, headers=actor)
    assert ctx["timezone"] == "Asia/Yekaterinburg" and ctx["services"] == catalog["services"]
    session, = call("/studio/schedule", token=admin)["sessions"]
    other_session, = call("/studio/schedule", token=other_admin)["sessions"]
    assert session["session_id"] != other_session["session_id"] and session["free_seats"] == 0
    for index, booking in enumerate(session["bookings"]):
        path = "/studio/bookings/" + booking["booking_id"] + "/cancel"
        command = {"command_id": "cancel-" + str(index)}
        call(path, method="POST", token=other_admin, body=command, expected=404)
        call(path, method="POST", token=admin, body=command)
        if index == 0:
            assert not call("/internal/guest-context", token=SERVICE, headers=actor)["offers"]
    quota = "/studio/sessions/" + session["session_id"] + "/quota"
    assert not call("/guest/offers", token=guest)["offers"]
    publish = {"action": "publish", "seats": 2, "command_id": "publish"}
    call(quota, method="POST", token=other_admin, body=publish, expected=404)
    call(quota, method="POST", token=guest, body=publish, expected=403)
    for _ in range(2):
        call(quota, method="POST", token=admin, body=publish)
    call("/studio/onboarding", method="PUT", token=admin, body=catalog)
    assert call("/studio/schedule", token=admin)["sessions"][0]["free_seats"] == 2
    changed = copy.deepcopy(catalog)
    changed["sessions"][0]["price_per_seat_minor"] += 1
    call("/studio/onboarding", method="PUT", token=admin, body=changed, expected=409)

    until = time.monotonic() + 10
    while not messages(guest) and time.monotonic() < until:
        time.sleep(0.1)
    card, = messages(guest)
    quote = card["offer"]
    assert waitlist()[0]["status"] == "offered"
    assert call("/guest/offers", token=guest)["offers"] == [quote]
    assert call("/guest/offers", token=other_guest)["offers"] == []
    assert quote["session_id"] == session["session_id"] and quote["total_minor"] == 360000 and quote["deposit_minor"] == 0
    assert messages(other_guest) == []
    call("/guest/messages", method="POST", token=guest, body={"message_id": "check", "text": "/offers"})
    assert messages(guest)[-1]["offer"] == quote
    other_invite = call("/studio/guest-sessions", method="POST", token=admin, body={"guest_id": "another"})
    assert messages(other_invite["guest_token"]) == []
    path = "/guest/offers/" + quote["offer_id"] + "/accept"
    command = {"command_id": "accept", "expected_version": quote["version"]}
    call(path, method="POST", token=other_guest, headers=actor, body=command, expected=404)
    booking = call(path, method="POST", token=guest, body=command)
    assert booking["status"] == "CONFIRMED"
    reserved_session, = call("/studio/schedule", token=admin)["sessions"]
    assert reserved_session["free_seats"] == 0 and reserved_session["bookings"] == []
    assert reserved_session["reservations"] == [{"booking_id": booking["booking_id"], "guest_id": GUEST_ID,
                                                  "seats": 2, "status": "confirmed", "total_minor": 360000, "deposit_minor": 0}]
    confirmed, = waitlist()
    assert confirmed["status"] == "confirmed" and call("/guest/offers", token=guest)["offers"] == []
    assert confirmed["guest_name"] == row["guest_name"] and confirmed["guest_phone"] == row["guest_phone"]
    call("/guest/bookings/" + booking["booking_id"], token=other_guest, expected=404)
    assert call("/guest/bookings/" + booking["booking_id"], token=guest) == booking
    assert call("/studio/schedule", token=other_admin)["sessions"] == [other_session]
    assert call("/studio/onboarding", token=other_admin)["payment_profile_id"] == other
    other_actor = {"X-Studio-ID": other, "X-Guest-ID": GUEST_ID}
    paid_prefs = {**prefs, "windows": [{"weekdays": [5], "earliest_local": "19:00"}]}
    call("/internal/wait-requests", method="POST", token=SERVICE, headers=other_actor,
         body={"command_id": "join", "preferences": paid_prefs})
    for original in other_session["bookings"]:
        call("/studio/bookings/" + original["booking_id"] + "/cancel", method="POST", token=other_admin,
             body={"command_id": "cancel-" + original["booking_id"]})
    call("/studio/sessions/" + other_session["session_id"] + "/quota", method="POST",
         token=other_admin, body=publish)
    assert call("/guest/offers", token=other_guest) == {"offers": [], "accepts_deposits": False}
    assert call("/studio/waitlist", token=other_admin)["requests"][0]["status"] == "waiting"
    paid_session, = call("/studio/schedule", token=other_admin)["sessions"]
    assert paid_session["free_seats"] == 2 and paid_session["reservations"] == [] and messages(other_guest) == []
    # Calendar editor changes the free quota by a delta with a snapshot precondition.
    quota_path = "/studio/sessions/" + other_session["session_id"] + "/quota"
    def current():
        return call("/studio/schedule", token=other_admin)["sessions"][0]
    manual = {"action": "book", "seats": 1, "guest_name": "Calendar guest", "command_id": "calendar-manual"}
    created = call(quota_path, method="POST", token=other_admin, body=manual)
    assert call(quota_path, method="POST", token=other_admin, body=manual) == created
    assert current()["free_seats"] == 1
    call(quota_path, method="POST", token=other_admin,
         body={"action": "withdraw", "seats": 1, "expected_free_seats": 2, "command_id": "calendar-stale"}, expected=409)
    call(quota_path, method="POST", token=other_admin,
         body={"action": "withdraw", "seats": 2, "expected_free_seats": 1, "command_id": "calendar-too-many"}, expected=409)
    assert current()["free_seats"] == 1
    withdraw = {"action": "withdraw", "seats": 1, "expected_free_seats": 1, "command_id": "calendar-withdraw"}
    call(quota_path, method="POST", token=other_admin, body=withdraw)
    call(quota_path, method="POST", token=other_admin, body=withdraw)
    assert current()["free_seats"] == 0
    assert current()["bookings"] == [{"booking_id": created["booking_id"], "guest_name": "Calendar guest", "seats": 1}]
    restore = {"action": "publish", "seats": 1, "expected_free_seats": 0, "command_id": "calendar-restore"}
    call(quota_path, method="POST", token=other_admin, body=restore)
    assert current()["free_seats"] == 1 and current()["bookings"][0]["booking_id"] == created["booking_id"]
    call("/studio/bookings/" + created["booking_id"] + "/cancel", method="POST", token=other_admin,
         body={"command_id": "calendar-cancel"})
    assert current()["bookings"] == [] and current()["free_seats"] == 2
    print("OK: calendar quota precondition, manual booking, idempotency, persistence and cancellation")
    print("OK: два кабинета и чата, импорт, отмена, очередь без магазина и подтверждение без предоплаты")


if __name__ == "__main__":
    main()
