"""Compare SQLite HTTP latency with and without the additive index migration.

Each sample starts a fresh, isolated local app with the same fixtures. The script
measures accepted submissions, job status reads and keyword retrieval separately.
It uses SQLite and local rule-mode, so results do not represent external AI limits.
"""
import argparse
from concurrent.futures import ThreadPoolExecutor
import json
import math
import os
from pathlib import Path
import socket
import sqlite3
import subprocess
import sys
import tempfile
import time
from urllib.error import URLError
from urllib.parse import quote
from urllib.request import urlopen

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "apitest" / "cases"))
from live import API


def free_port():
    with socket.socket() as server:
        server.bind(("127.0.0.1", 0))
        return server.getsockname()[1]


def wait(url):
    for _ in range(120):
        try:
            with urlopen(url + "/healthz", timeout=1) as response:
                if response.status == 200:
                    return
        except URLError:
            time.sleep(0.10)
    raise RuntimeError("benchmark app failed to start")


def fixtures(db, n, filler, baseline):
    now = int(time.time())
    with sqlite3.connect(db) as con:
        if baseline:
            for index in ("notes_class_created", "audit_class_at", "jobs_state_available"):
                con.execute(f"DROP INDEX {index}")
        con.executemany(
            "INSERT INTO notes (id,class_id,title,content,created) VALUES (?,'class-b',?,?,?)",
            [(f"bench-b{i:07}", "向量与空间", "与 A 班演示无关的讲义资料", now) for i in range(filler)],
        )
        con.executemany(
            "INSERT INTO chunks (id,note_id,part,content) VALUES (?,?,1,?)",
            [(f"chunk-b{i:07}", f"bench-b{i:07}", "矩阵的运算与空间结构") for i in range(filler)],
        )
        con.executemany(
            "INSERT INTO assignments VALUES (?,'class-a','压测作业','求表达式的导数','3x^2+2','导数',?,?)",
            [(f"bench-task-{i:05}", now + 3600, now) for i in range(n + 1)],
        )
        con.execute("ANALYZE")
        return [row[-1] for row in con.execute(
            "EXPLAIN QUERY PLAN SELECT n.id,c.id FROM notes n JOIN chunks c ON "
            "c.note_id=n.id WHERE n.class_id='class-a' ORDER BY n.created DESC,n.id,c.part LIMIT 1000"
        )]


def load(request, count, workers):
    def measure(i):
        start = time.perf_counter()
        try:
            request(i)
            return (time.perf_counter() - start) * 1000, True
        except (AssertionError, URLError, TimeoutError):
            return (time.perf_counter() - start) * 1000, False

    start = time.perf_counter()
    with ThreadPoolExecutor(max_workers=workers) as pool:
        samples = list(pool.map(measure, range(count)))
    duration = time.perf_counter() - start
    values = sorted(ms for ms, _ in samples)
    return {
        "requests": count,
        "throughput_rps": round(sum(success for _, success in samples) / duration, 2),
        "p95_ms": round(values[math.ceil(0.95 * len(values)) - 1], 2),
        "error_pct": round(100 * sum(not success for _, success in samples) / count, 2),
    }


def run(binary, count, filler, workers, baseline):
    with tempfile.TemporaryDirectory(prefix="campusclaw-bench-") as folder:
        db = Path(folder) / "bench.db"
        port = free_port()
        url = f"http://127.0.0.1:{port}"
        env = dict(os.environ, APP_ADDR=f"127.0.0.1:{port}", DB_DRIVER="sqlite",
                   DB_DSN=f"file:{db}?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)",
                   DEMO_MODE="1", COOKIE_SECURE="0", QDRANT_URL="", LLM_BASE_URL="",
                   LLM_MODEL="", LLM_API_KEY="")
        with subprocess.Popen([binary, "app"], cwd=ROOT, env=env, stderr=subprocess.DEVNULL) as process:
            try:
                wait(url)
                plan = fixtures(db, count, filler, baseline)
                student = API(url, "student")
                job = student.call("/assignments/bench-task-00000/submit", "POST", {"answer":"我按项求导"}, 202)
                query = "/search?q=" + quote("幂函数求导")
                for _ in range(8):
                    student.call(query)
                results = {
                    "search": load(lambda _: student.call(query), count, workers),
                    "submit": load(lambda i: student.call(f"/assignments/bench-task-{i+1:05}/submit", "POST", {"answer":"逐项求导"}, 202), count, workers),
                    "job_status": load(lambda _: student.call("/jobs/" + job["id"]), count, workers),
                }
                return {"query_plan": plan, "results": results}
            finally:
                process.terminate()


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", type=Path, default=ROOT / "var" / "campusclaw")
    p.add_argument("--requests", type=int, default=180)
    p.add_argument("--workers", type=int, default=8)
    p.add_argument("--other-class-notes", type=int, default=30000)
    p.add_argument("--max-search-p95-ms", type=float, default=300)
    args = p.parse_args()
    if min(args.requests, args.workers, args.other_class_notes, args.max_search_p95_ms) < 1:
        p.error("positive request, worker, and note counts are required")
    path = str(args.binary.resolve())
    summary = {
        "requests_per_endpoint": args.requests,
        "workers": args.workers,
        "other_class_notes": args.other_class_notes,
        "max_indexed_search_p95_ms": args.max_search_p95_ms,
        "baseline": run(path, args.requests, args.other_class_notes, args.workers, True),
        "indexed": run(path, args.requests, args.other_class_notes, args.workers, False),
    }
    print(json.dumps(summary, ensure_ascii=False, indent=2))
    if (summary["indexed"]["results"]["search"]["p95_ms"] > args.max_search_p95_ms
            or any(v["error_pct"] > 0 for stage in ("baseline", "indexed") for v in summary[stage]["results"].values())):
        raise SystemExit(1)


if __name__ == "__main__":
    main()
