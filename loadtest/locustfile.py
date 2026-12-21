"""Нагрузочный сценарий для проверки ingestion endpoint и HPA."""

import os
import json
import random
from uuid import uuid4
from datetime import datetime, timezone

from locust import FastHttpUser, constant_throughput, events, task
from locust.runners import WorkerRunner


@events.quitting.add_listener
def print_result(environment, **kwargs) -> None:
    # Итог печатает только главный процесс; одна строка не смешивается с таблицами.
    if isinstance(environment.runner, WorkerRunner):
        return
    stats = environment.stats.total
    average = stats.avg_response_time
    p95 = stats.get_response_time_percentile(0.95)
    result = {
        "requests": stats.num_requests,
        "failures": stats.num_failures,
        "rps": stats.total_rps,
        "duration_seconds": stats.last_request_timestamp - stats.start_time,
        "average_ms": average,
        "p50_ms": stats.get_response_time_percentile(0.5),
        "p95_ms": p95,
        "p99_ms": stats.get_response_time_percentile(0.99),
        "throughput_pass": stats.total_rps >= 1000,
        # В задании не указан перцентиль, поэтому проверяем среднюю задержку.
        "latency_pass": average is not None and average < 50,
        # Сохраняем более строгую внутреннюю цель отдельно от требования задания.
        "p95_goal_pass": p95 is not None and p95 < 50,
        "reliability_pass": stats.fail_ratio < 0.01,
    }
    print("RESULT_JSON=" + json.dumps(result, sort_keys=True), flush=True)


class MetricsUser(FastHttpUser):
    """Каждый виртуальный пользователь имитирует отдельное IoT-устройство."""

    # 200 пользователей дают целевую интенсивность около 1000 RPS.
    wait_time = constant_throughput(5)

    def on_start(self) -> None:
        self.sequence = 0
        self.device_id = f"load-{uuid4().hex}"
        self.host_header = os.getenv("TARGET_HOST_HEADER", "ai-service.local")

    @task
    def ingest_metric(self) -> None:
        self.sequence += 1
        anomaly = self.sequence > 50 and self.sequence % 100 == 0

        cpu = random.gauss(50, 5)
        rps = random.gauss(1000, 80)
        if anomaly:
            cpu = min(99, cpu + 35)
            rps += 1500

        payload = {
            "device_id": self.device_id,
            "timestamp": datetime.now(timezone.utc).isoformat(),
            "cpu": round(max(0, min(100, cpu)), 3),
            "rps": round(max(0, rps), 3),
        }

        with self.client.post(
            "/api/v1/metrics",
            json=payload,
            headers={"Host": self.host_header},
            name="POST /api/v1/metrics",
            catch_response=True,
        ) as response:
            if response.status_code != 200:
                response.failure(f"HTTP {response.status_code}: {response.text[:200]}")
                return

            try:
                result = response.json()
            except ValueError as error:
                response.failure(f"Некорректный JSON: {error}")
                return

            if result.get("device_id") != self.device_id:
                response.failure("В ответе получен другой device_id")
