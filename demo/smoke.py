"""Check a running dev stack via Vite's same-origin /api proxy."""
import json
import os
from urllib.error import HTTPError
from urllib.parse import urlencode
from urllib.request import Request, urlopen
from uuid import uuid4

BASE = os.environ.get("WEB_URL", "http://127.0.0.1:5173").rstrip("/")


def call(path, *, method="GET", token=None, body=None, expected=200, headers=None):
    headers = {"Content-Type": "application/json", **(headers or {})}
    if token:
        headers["Authorization"] = "Bearer " + token
    data = None if body is None else json.dumps(body).encode()
    request = Request(BASE + "/api" + path, data=data, method=method, headers=headers)
    try:
        result = urlopen(request, timeout=10)
    except HTTPError as exc:
        result = exc
    with result:
        if result.status != expected:
            raise RuntimeError(f"{method} {path}: {result.status}, expected {expected}")
        return json.load(result)


def main():
    spec = call("/openapi.json")
    for path, methods in spec["paths"].items():
        for method, operation in methods.items():
            if operation.get("security") == []:
                call(path.replace("{id}", "smoke"), method=method.upper(), body={}, expected=400)
                continue
            call(path.replace("{id}", "smoke"), method=method.upper(), expected=403)
    # A retry returns the same ID. Changing the payload under that ID is a conflict.
    message = {"message_id": str(uuid4()), "text": "Проверка рабочего окружения"}
    for _ in range(2):
        ack = call("/guest/messages", method="POST", token="local-guest", body=message)
        assert ack["message_id"] == message["message_id"]
    conflict = call("/guest/messages", method="POST", token="local-guest",
                    body={**message, "text": "Другой текст"}, expected=409)
    assert conflict["code"] == "command_conflict"
    cursor = ""
    found = 0
    while True:
        query = "?" + urlencode({"after": cursor}) if cursor else ""
        page = call("/guest/messages" + query, token="local-guest")
        found += sum(m["message_id"] == message["message_id"] for m in page["messages"])
        if not page["messages"]:
            assert page["next_cursor"] == cursor
            break
        assert page["next_cursor"] != cursor
        cursor = page["next_cursor"]
    assert found == 1
    assert "sessions" in call("/studio/schedule", token="local-studio")
    assert call("/studio/results", token="local-studio")["currency"] == "RUB"
    print("OK: маршрутизация, роли, история, повторы команд, расписание и отчёт")


if __name__ == "__main__":
    main()
