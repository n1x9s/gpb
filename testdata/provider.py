"""Local REST fixture. Only named example cards and exact example file hashes are accepted."""
import hashlib
import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

books = {hashlib.sha256(p.read_bytes()).hexdigest(): p.stem
         for p in (Path(__file__).parent / "calculations").glob("*.xlsx")}
scenarios = {"Обработка документов подрядчиком": "costs",
             "Сверка счетов с договорами": "invoices",
             "Помощник бухгалтера перед оплатой": "invoices"}

def compare(data):
    target = scenarios[data["initiative"]["title"]]
    result = []
    for card in data["candidates"]:
        similar = scenarios[card["title"]] == target
        reason = ("Оба учебных кейса сверяют счёт поставщика с договором перед оплатой."
                  if similar else "Один кейс сверяет реквизиты платежа, другой оценивает цену обработки документов.")
        result.append({"initiative_id": card["id"], "similar": similar, "reason": reason})
    return {"comparisons": result}

def financial(data):
    case = books[data["workbook"]["sha256"]]
    if case not in {"verified","missing","error","mixed","wrong-total"}:
        raise ValueError("unknown example")
    evidence = {"baseline":("Экономика","C3"),"attribution":("Экономика","C4"),
                "net_costs":("Экономика","C6"),"period_units":("Допущения","C8"),
                "realization":("Экономика","C7"),"arithmetic":("Экономика","A7"),
                "double_count":("Допущения","C4"),"uncertainty":("Допущения","C6"),
                "monitoring":("Допущения","C6"),"sources":("Экономика","A7"),"presentation":("Допущения","C8")}
    findings = []
    for rule in data["rules"]:
        key = rule["id"]
        sheet, cell = evidence[key]
        finding = {"rule": key, "outcome": "ok",
                   "explanation": "Тестовый ответ для известной книги. Основание приведено в указанной ячейке.",
                   "evidence":[{"sheet":sheet,"cell":cell}]}
        if key == "net_costs" and case in {"missing","mixed"}:
            cell = "C4" if case == "missing" else "C6"
            finding.update(outcome="missing", explanation="В книге не указана часть затрат.",
                           evidence=[{"sheet":"Экономика","cell":cell}],
                           next_action="Добавьте сумму и укажите источник ставки.")
        findings.append(finding)
    result = {"checks":findings,"amount":None,"components":[]}
    if case in {"verified","wrong-total"}:
        result["amount"] = {"sheet":"Экономика","cell":"B7","unit":"rub","period":"annual","kind":"forecast"}
    if case == "wrong-total":
        result["components"] = [{"sheet":"Экономика","cell":cell,"unit":"rub","operation":operation}
                                for cell,operation in [("B8","add"),("B5","subtract"),("B6","subtract")]]
    return result

class Provider(BaseHTTPRequestHandler):
    def send_json(self, status, payload):
        encoded = json.dumps(payload, ensure_ascii=False).encode()
        self.send_response(status)
        self.send_header("Content-Type","application/json")
        self.send_header("Content-Length",str(len(encoded)))
        self.end_headers()
        self.wfile.write(encoded)
    def do_GET(self):
        self.send_json(200 if self.path == "/healthz" else 404, {"fixture":True})
    def do_POST(self):
        if self.path != "/v1/chat/completions":
            return self.send_json(404, {"error":"unknown path"})
        try:
            size = int(self.headers["Content-Length"])
            if not 0 < size < 2_000_000:
                raise ValueError("request size")
            payload = json.loads(self.rfile.read(size))
            if payload["model"] != "gpb-demo-fixtures":
                raise ValueError("fixture model required")
            data = json.loads(payload["messages"][1]["content"])
            answer = compare(data) if "candidates" in data else financial(data)
        except (ValueError, KeyError, IndexError, TypeError):
            return self.send_json(422, {"error":"This demo accepts the documented fixture cards and workbooks only."})
        self.send_json(200, {"choices":[{"finish_reason":"stop",
                       "message":{"content":json.dumps(answer,ensure_ascii=False)}}]})

if __name__ == "__main__":
    ThreadingHTTPServer(("0.0.0.0",8090),Provider).serve_forever()
