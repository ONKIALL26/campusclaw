"""Exercise the deployed demo through its real HTTP entry point."""
import argparse
from getpass import getpass
import json
import os
import time
from urllib.error import HTTPError
from urllib.parse import urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


opener = build_opener(NoRedirect())


class API:
    def __init__(self, base, username=None, password="CampusDemo26!"):
        self.base = base
        self.token = None
        if username:
            user = self.call("/login", "POST", {
                "username": username, "password": password
            })
            self.token = user["token"]

    def call(self, path, method="GET", body=None, code=200, raw=False):
        headers = {"X-CampusClaw-Client": "cli"}
        if self.token:
            headers["Authorization"] = "Bearer " + self.token
        data = None
        if body is not None:
            headers["Content-Type"] = "application/json"
            data = json.dumps(body, ensure_ascii=False).encode()
        request = Request(self.base + "/api" + path, data=data, headers=headers, method=method)
        try:
            response = opener.open(request, timeout=90 if path == "/ask" else 40)
        except HTTPError as error:
            response = error
        with response:
            result = response.read().decode()
            assert response.code == code, (method, path, response.code, result)
            return result if raw else json.loads(result)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--url", default="http://127.0.0.1:8080")
    parser.add_argument("--read-only", action="store_true")
    parser.add_argument("--expect-vector", action="store_true")
    parser.add_argument("--hosted", action="store_true", help="verify the HTTPS deployment with its dedicated acceptance accounts")
    args = parser.parse_args()
    args.url = args.url.rstrip("/")
    base = urlsplit(args.url)
    if args.hosted and (base.scheme != "https" or not base.hostname or base.username or base.path or base.query or base.fragment):
        parser.error("--hosted needs a direct HTTPS origin")

    def login(name, secret):
        if not args.hosted:
            return API(args.url, name)
        username = "acceptance-" + name
        return API(args.url, username, os.environ.get(secret) or getpass(username + " password: "))

    anon = API(args.url)
    anon.call("/notes", code=401)
    student = login("student", "ACCEPTANCE_STUDENT_PASSWORD")
    other = login("student-b", "ACCEPTANCE_B_STUDENT_PASSWORD")
    teacher = login("teacher", "ACCEPTANCE_TEACHER_PASSWORD")
    assert any(n["id"] == "power-rule" for n in student.call("/notes"))
    other.call("/notes/power-rule", code=404)
    assert teacher.call("/audit"), "missing audit events"
    print("PASS 登录、班级隔离与审计（未登录 401，B 班读取 A 班讲义 404）")
    if args.read_only:
        assignments = student.call("/assignments")
        assert any(a.get("submission", {}).get("state") == "succeeded" for a in assignments)
        assert any(n["title"].startswith("验收讲义") for n in student.call("/notes"))
        print("PASS 重启后保留任务和讲义")
        return

    stamp = str(time.time_ns())[-8:]
    title = "验收讲义 " + stamp
    note = teacher.call("/notes", "POST", {
        "title": title,
        "content": "幂函数的求导要让指数减一，并将原指数作为新系数。逐项处理可检测常见错误。"
    }, 201)
    if args.expect_vector or args.hosted:
        assert note["index"] == "indexed", note
    assert student.call("/notes/" + note["id"])["title"] == title
    other.call("/notes/" + note["id"], code=404)
    student.call("/notes", "POST", {}, 403)
    found = student.call("/search?q=%E5%B9%82%E5%87%BD%E6%95%B0")
    assert found and all(x["note_id"] != "class-b-paper" for x in found)
    print("PASS 教师发布、学生检索、本班原文及教师接口权限")

    tools = teacher.call("/mcp/tools")
    assert {tool["name"] for tool in tools} == {"knowledge_hint", "my_review_summary"}
    settings = teacher.call("/assistant")
    settings["mcp_enabled"] = True
    settings["tools"] = ["knowledge_hint", "my_review_summary"]
    teacher.call("/assistant", "PUT", settings)
    answer = student.call("/ask", "POST", {"question":"幂函数怎么求导？","skill":"guide","review_id":""}, raw=True)
    messages = [json.loads(line) for line in answer.splitlines()]
    assert messages[0]["sources"] and messages[0]["tool"] and messages[-1]["type"] == "done"
    if args.hosted:
        assert messages[0]["mode"] == "model" and any(m["type"] == "delta" and m["text"] for m in messages)
    print("PASS 两项 MCP 工具发现、启用绑定和真实 HTTP 调用；学习助手返回流式内容和来源")

    assignment = teacher.call("/assignments", "POST", {
        "title":"验收作业 "+stamp, "topic":"幂函数求导",
        "body":"请写出函数 x^3 + 2x + 4 求导的步骤。",
        "rubric":"3x^2+2", "due":int(time.time())+3600,
    },201)
    path = "/assignments/" + assignment["id"] + "/submit"
    job = student.call(path, "POST", {"answer":"我先按幂函数对 x 的三次项求导。"},202)
    repeated = student.call(path, "POST", {"answer":"重复投递"},202)
    assert job["id"] == repeated["id"]
    other.call("/jobs/" + job["id"], code=404)
    states = [job["state"]]
    deadline = time.monotonic() + (210 if args.hosted else 15)
    while time.monotonic() < deadline:
        state = student.call("/jobs/" + job["id"])["state"]
        if states[-1] != state:
            states.append(state)
        if state in {"failed", "succeeded"}:
            break
        time.sleep(0.75 if args.hosted else 0.2)
    allowed_states = [["pending", "running", "succeeded"]]
    if args.hosted:
        allowed_states.append(["pending", "succeeded"])
    assert states in allowed_states, states
    print("PASS 提交返回 202，相同提交复用任务：" + " → ".join(states))
    subs = teacher.call("/assignments/" + assignment["id"] + "/submissions")
    assert len(subs) == 1
    key = subs[0]["id"]
    teacher.call("/submissions/" + key + "/grade", "PATCH", {"grade":73,"feedback":"回头检查各项的指数。"})
    assert any(x["id"] == key for x in student.call("/reviews"))
    student.call("/reviews/" + key, "PATCH", {"status":"planned","due":int(time.time())+3600,"attempt":""})
    student.call("/reviews/" + key, "PATCH", {"status":"done","due":0,"attempt":"我将每项拆开处理。"})
    assert any(x["id"]==key and x["status"]=="done" for x in student.call("/reviews"))
    teacher.call("/submissions/" + key + "/grade", "PATCH", {"grade":90,"feedback":"复核完成。"})
    assert all(x["id"]!=key for x in student.call("/reviews"))
    print("PASS 教师改分、错题复习、再次作答和改分后的错题同步")

    settings["skills"]["guide"] = False
    teacher.call("/assistant", "PUT", settings)
    try:
        for _ in range(3):
            student.call("/ask", "POST", {"question":"幂函数","skill":"guide","review_id":""},409)
        for _ in range(15):
            metrics = teacher.call("/metrics")
            if any(alert["skill"] == "guide" for alert in metrics["alerts"]):
                break
            time.sleep(1)
        assert any(alert["skill"] == "guide" for alert in metrics["alerts"])
        print("PASS 技能停用及故障告警触发")
    finally:
        settings["skills"]["guide"] = True
        teacher.call("/assistant", "PUT", settings)

if __name__ == "__main__":
    main()
