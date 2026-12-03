#!/usr/bin/env python3
import http.cookiejar
import json
import subprocess
import time
import urllib.error
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
BASE = "http://127.0.0.1:8080"
opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))


def request(path, method="GET", payload=None):
    data = None if payload is None else json.dumps(payload).encode()
    req = urllib.request.Request(BASE + path, data=data, method=method)
    if data is not None:
        req.add_header("Content-Type", "application/json")
        req.add_header("Origin", "http://localhost:3000")
    try:
        with opener.open(req, timeout=10) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()


for _ in range(60):
    try:
        if request("/healthz")[0] == 200:
            break
    except (urllib.error.URLError, TimeoutError, OSError):
        pass
    time.sleep(2)
else:
    raise SystemExit("API did not become healthy")

status, body = request("/shows/aurora-001")
assert status == 200, body
before = json.loads(body)
before_votes = next(song["votes"] for song in before["songs"] if song["id"] == "luzes")

status, body = request("/shows/aurora-001/vote", "POST", {"songId": "luzes"})
assert status == 200, body

subprocess.run(["docker", "compose", "restart", "api"], cwd=ROOT, check=True)
for _ in range(60):
    try:
        if request("/healthz")[0] == 200:
            break
    except (urllib.error.URLError, TimeoutError, OSError):
        pass
    time.sleep(2)
else:
    raise SystemExit("API did not recover after restart")

status, body = request("/shows/aurora-001")
assert status == 200, body
after = json.loads(body)
after_votes = next(song["votes"] for song in after["songs"] if song["id"] == "luzes")
assert after_votes == before_votes + 1, (before_votes, after_votes)

status, _ = request("/shows/aurora-001/vote", "POST", {"songId": "orbita"})
assert status == 409, f"expected duplicate active vote rejection after restart, got HTTP {status}"
print("PASS: vote and guest-session limit survive an API container restart")
