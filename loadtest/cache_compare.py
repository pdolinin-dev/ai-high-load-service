"""Чтение одного замороженного набора данных с кэшем и с повторным расчётом."""

import json
import os
import random

from locust import FastHttpUser, constant_throughput, events, task
from locust.runners import WorkerRunner


@events.quitting.add_listener
def print_result(environment, **kwargs):
    if isinstance(environment.runner, WorkerRunner):
        return
    stats = environment.stats.total
    result = {
        "mode": os.environ["CACHE_BENCH_MODE"],
        "fixture_prefix": os.environ["CACHE_BENCH_PREFIX"],
        "requests": stats.num_requests,
        "failures": stats.num_failures,
        "duration_seconds": stats.last_request_timestamp - stats.start_time,
        "rps": stats.total_rps,
        "average_ms": stats.avg_response_time,
        "p50_ms": stats.get_response_time_percentile(0.5),
        "p95_ms": stats.get_response_time_percentile(0.95),
        "p99_ms": stats.get_response_time_percentile(0.99),
    }
    print("RESULT_JSON=" + json.dumps(result, sort_keys=True), flush=True)


class CacheReadUser(FastHttpUser):
    wait_time = constant_throughput(5)

    def on_start(self):
        self.mode = os.environ["CACHE_BENCH_MODE"]
        self.prefix = os.environ["CACHE_BENCH_PREFIX"]
        if self.mode not in ("cache", "recompute"):
            raise ValueError("Invalid comparison mode")

    @task
    def read_analysis(self):
        device_id = f"{self.prefix}-{random.randrange(20)}"
        suffix = "on" if self.mode == "cache" else "off"
        with self.client.get(
            f"/api/v1/analyze/{device_id}?cache={suffix}",
            headers={"Host": "cache-ab.local"},
            name=f"GET analysis ({self.mode})",
            catch_response=True,
        ) as response:
            if response.status_code != 200:
                response.failure(f"HTTP {response.status_code}")
                return
            try:
                data = response.json()
                if data["device_id"] != device_id or data["cpu"]["sample_count"] != 50:
                    response.failure("Неверное устройство или неполное окно")
                elif data["cache_hit"] != (self.mode == "cache"):
                    response.failure("Режим чтения не соответствует сценарию")
            except (ValueError, KeyError) as error:
                response.failure(f"Неверный ответ: {error}")
