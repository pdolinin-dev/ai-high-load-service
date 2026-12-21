"""Подготовка фиксированных данных и проверка равенства двух режимов API."""

import json
import math
import os
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timedelta, timezone
from urllib.request import Request, urlopen


HOST = os.environ["CACHE_BENCH_HOST"]
PREFIX = os.environ["CACHE_BENCH_PREFIX"]


def request(path, payload=None):
    body = None if payload is None else json.dumps(payload).encode()
    req = Request(HOST + path, data=body, headers={"Host": "cache-ab.local", "Content-Type": "application/json"})
    with urlopen(req, timeout=15) as response:
        return json.load(response)


def seed_device(index):
    device_id = f"{PREFIX}-{index}"
    start = datetime(2026, 12, 20, tzinfo=timezone.utc)
    for event in range(51):
        request("/api/v1/metrics", {
            "device_id": device_id,
            "timestamp": (start + timedelta(seconds=event)).isoformat(),
            "cpu": 50 + 5 * math.sin(event + index),
            "rps": 1000 + 80 * math.cos(event / 3 + index),
        })
    cached = request(f"/api/v1/analyze/{device_id}?cache=on")
    recomputed = request(f"/api/v1/analyze/{device_id}?cache=off")
    assert cached.pop("cache_hit") is True
    assert recomputed.pop("cache_hit") is False
    assert cached == recomputed, f"Результаты различаются: {device_id}"
    assert cached["cpu"]["sample_count"] == 50


with ThreadPoolExecutor(max_workers=10) as pool:
    list(pool.map(seed_device, range(20)))
print("SEED_JSON=" + json.dumps({"prefix": PREFIX, "devices": 20, "events": 1020, "equal_results": 20}), flush=True)
