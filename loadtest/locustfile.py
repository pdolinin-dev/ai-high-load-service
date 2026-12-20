"""Нагрузочный сценарий для проверки ingestion endpoint и HPA."""

import os
import random
from uuid import uuid4
from datetime import datetime, timezone

from locust import FastHttpUser, constant_throughput, task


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
