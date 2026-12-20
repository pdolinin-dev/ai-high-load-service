package service

import (
	"context"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/pdolinin-dev/ai-high-load-service/internal/analytics"
	"github.com/pdolinin-dev/ai-high-load-service/internal/model"
	"github.com/pdolinin-dev/ai-high-load-service/internal/observability"
	"github.com/pdolinin-dev/ai-high-load-service/internal/storage"
)

func TestProcessorDetectsAnomalyAfterWarmup(t *testing.T) {
	repository := storage.NewMemoryRepository()
	analyzer, err := analytics.New(analytics.Config{WindowSize: 5, Threshold: 2})
	if err != nil {
		t.Fatalf("analytics.New() error = %v", err)
	}
	metrics := observability.NewMetrics(prometheus.NewRegistry())
	processor, err := NewProcessor(Config{Workers: 2, QueueSize: 16, Window: 5, CacheTTL: time.Minute}, repository, analyzer, metrics)
	if err != nil {
		t.Fatalf("NewProcessor() error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	processor.Start(ctx)
	t.Cleanup(func() {
		cancel()
		processor.Close()
	})

	for index := 0; index < 5; index++ {
		analysis, submitErr := processor.Submit(ctx, testMetric(10, 100))
		if submitErr != nil {
			t.Fatalf("Submit() error = %v", submitErr)
		}
		if analysis.Anomaly {
			t.Fatalf("warmup analysis unexpectedly marked as anomaly: %+v", analysis)
		}
	}

	analysis, err := processor.Submit(ctx, testMetric(50, 500))
	if err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	if !analysis.Anomaly || !analysis.CPU.Anomaly || !analysis.RPS.Anomaly {
		t.Fatalf("analysis = %+v, want CPU and RPS anomalies", analysis)
	}

	cached, err := repository.GetLatest(ctx, "sensor-42")
	if err != nil {
		t.Fatalf("GetLatest() error = %v", err)
	}
	if cached.Timestamp != analysis.Timestamp {
		t.Fatalf("cached timestamp = %v, want %v", cached.Timestamp, analysis.Timestamp)
	}
}

func testMetric(cpu, rps float64) model.Metric {
	return model.Metric{DeviceID: "sensor-42", Timestamp: time.Now().UTC(), CPU: cpu, RPS: rps}
}
