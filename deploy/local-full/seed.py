"""Populate the local demo via a private, short-lived API in a one-off container."""
import base64
import io
import json
import os
import secrets
import subprocess
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid

import openpyxl


def workbook():
    book = openpyxl.Workbook()
    sheet = book.active
    sheet.title = "Расчёт"
    for row, (name, value, unit) in enumerate([
        ("Объём операций", 1500, "шт"),
        ("Время обработки", 12, "мин"),
        ("Время после автоматизации", 5, "мин"),
        ("Стоимость часа", 450, "руб."),
        ("Дополнительные расходы", 0, "руб."),
    ]):
        for col, cell in enumerate((name, value, unit), 1):
            sheet.cell(1 + row * 2, col, cell)
    sheet.column_dimensions["A"].width = 38
    stream = io.BytesIO()
    book.save(stream)
    return stream.getvalue()


def request(user, path, data=None):
    token = base64.b64encode(f"{user}:{password}".encode()).decode()
    headers = {"Authorization": f"Basic {token}", "Idempotency-Key": uuid.uuid4().hex}
    if isinstance(data, bytes):
        boundary = uuid.uuid4().hex
        headers["Content-Type"] = f"multipart/form-data; boundary={boundary}"
        data = (f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="demo.xlsx"\r\n'
                'Content-Type: application/vnd.openxmlformats-officedocument.spreadsheetml.sheet\r\n\r\n'
                ).encode() + data + f"\r\n--{boundary}--\r\n".encode()
    elif data is not None:
        headers["Content-Type"] = "application/json"
        data = json.dumps(data).encode()
    url = "http://127.0.0.1:8080/api/v1/" + path
    with urllib.request.urlopen(urllib.request.Request(url, data, headers), timeout=12) as res:
        return json.load(res)


def await_status(user, task, expected):
    for _ in range(90):
        status = request(user, "tasks/" + task)["processing_status"]
        if status in expected:
            return status
        if status not in ("queued", "running"):
            raise RuntimeError(status)
        time.sleep(1)
    raise TimeoutError(task)


def example(author, reviewer, title):
    key = urllib.parse.urlencode({"q": title, "participation": "author"})
    matches = request(author, "initiatives?" + key)["items"]
    card = next((item for item in matches if item["title"] == title), None)
    if card is None:
        card = request(author, "initiatives", {
            "title": title, "department": "Документооборот", "stage": "pilot",
            "description": "Учебный пример. Сокращение времени обработки документов с 12 до 5 минут.",
            "reviewer_id": reviewer,
        })
    route = "initiatives/" + card["id"]
    if reviewer == "demo":
        card = request(author, route)
        if card["reviewer_id"] != reviewer:
            raise RuntimeError(f"{title}: изменён валидатор, данные оставлены без изменений")
        # A file is already in history during publication, even before
        # current_task_id is assigned. Resume it instead of uploading again.
        versions = request(author, route + "/history")["versions"]
        if versions:
            latest = versions[0]
            if latest["filename"] != "demo.xlsx" or not latest["tasks"]:
                raise RuntimeError(f"{title}: проверьте историю перед повтором")
            task = latest["tasks"][0]["task_id"]
            version = latest["version_id"]
        else:
            upload = request(author, route + "/uploads", workbook())
            task, version = upload["task_id"], upload["version_id"]
        status = await_status(author, task, {
            "waiting_clarification", "manual_reviewed", "waiting_manual_review",
        })
        if status != "waiting_clarification":
            print(title, status)
            return
        if versions and request(author, "tasks/" + task + "/precheck").get("context"):
            raise RuntimeError(f"{title}: уже есть уточнения, проверьте карточку")
        source = {"confirmed": True, "provenance": "Учебный расчёт demo.xlsx"}
        run = request(author, "file-versions/" + version + "/precheck-runs", {
            "previous_task_id": task,
            "expected_revision": request(author, route)["revision"],
            "context": {
                "initiative": dict(source, initiative_id=card["id"], name=title),
                "areas": [dict(source, sheet="Расчёт", range="A1:C9")],
            },
        })
        await_status(author, run["task_id"], {"waiting_manual_review"})
    print("Готово:", title)


if __name__ == "__main__":
    password = secrets.token_urlsafe(32)
    accounts = ",".join(f"{name}:reviewer:{password}" for name in ("demo", "anna", "ivan"))
    api = subprocess.Popen(["registry", "api"], env=dict(os.environ, APP_USERS=accounts))
    try:
        for _ in range(60):
            if api.poll() is not None:
                raise RuntimeError("API exited")
            try:
                request("demo", "me")
                break
            except urllib.error.URLError:
                time.sleep(0.5)
        else:
            raise TimeoutError("API startup")
        example("demo", "anna", "Распознавание входящих договоров")
        example("anna", "demo", "Автоматизация сверки счетов")
        example("ivan", "demo", "Проверка заявлений клиентов")
        if os.getenv("GPB_BROWSER_SAMPLE") == "1":
            example("anna", "demo", "Учебная проверка " + uuid.uuid4().hex[:8])
    finally:
        api.terminate()
        api.wait(timeout=10)
