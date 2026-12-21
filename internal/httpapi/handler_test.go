package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/pdolinin-dev/ai-high-load-service/internal/analytics"
	"github.com/pdolinin-dev/ai-high-load-service/internal/model"
	"github.com/pdolinin-dev/ai-high-load-service/internal/observability"
	"github.com/pdolinin-dev/ai-high-load-service/internal/service"
	"github.com/pdolinin-dev/ai-high-load-service/internal/storage"
)

func TestIngestAndReadLatest(t *testing.T) {
	handler, cancel, processor := newTestHandler(t)
	t.Cleanup(func() {
		cancel()
		processor.Close()
	})

	payload := `{"device_id":"sensor-42","timestamp":"2026-12-20T12:00:00Z","cpu":45.5,"rps":1000}`
	request := httptest.NewRequest(http.MethodPost, "/api/v1/metrics", strings.NewReader(payload))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("POST status = %d, body = %s", response.Code, response.Body.String())
	}

	var analysis model.Analysis
	if err := json.Unmarshal(response.Body.Bytes(), &analysis); err != nil {
		t.Fatalf("unmarshal POST response: %v", err)
	}
	if analysis.DeviceID != "sensor-42" || analysis.CPU.Current != 45.5 {
		t.Fatalf("POST response = %+v", analysis)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/v1/analyze/sensor-42", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body = %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &analysis); err != nil {
		t.Fatalf("unmarshal GET response: %v", err)
	}
	if !analysis.CacheHit {
		t.Fatalf("GET cache_hit = false, want true")
	}
	cached := analysis
	request = httptest.NewRequest(http.MethodGet, "/api/v1/analyze/sensor-42?cache=off", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("uncached GET status=%d, body=%s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &analysis); err != nil {
		t.Fatal(err)
	}
	if analysis.CacheHit {
		t.Fatal("recomputation unexpectedly used cached result")
	}
	cached.CacheHit = false
	if !reflect.DeepEqual(cached, analysis) {
		t.Fatalf("cache and recomputation differ: %+v / %+v", cached, analysis)
	}
	request = httptest.NewRequest(http.MethodGet, "/api/v1/analyze/sensor-42?cache=invalid", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid cache mode status=%d", response.Code)
	}
}

func TestIngestRejectsInvalidMetric(t *testing.T) {
	handler, cancel, processor := newTestHandler(t)
	t.Cleanup(func() {
		cancel()
		processor.Close()
	})

	request := httptest.NewRequest(http.MethodPost, "/api/v1/metrics", strings.NewReader(`{"device_id":"bad id"}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d; body = %s", response.Code, http.StatusUnprocessableEntity, response.Body.String())
	}
}

func newTestHandler(t *testing.T) (http.Handler, context.CancelFunc, *service.Processor) {
	t.Helper()
	repository := storage.NewMemoryRepository()
	analyzer, err := analytics.New(analytics.Config{WindowSize: 5, Threshold: 2})
	if err != nil {
		t.Fatalf("analytics.New() error = %v", err)
	}
	registry := prometheus.NewRegistry()
	metrics := observability.NewMetrics(registry)
	processor, err := service.NewProcessor(
		service.Config{Workers: 2, QueueSize: 16, Window: 5, CacheTTL: time.Minute},
		repository,
		analyzer,
		metrics,
	)
	if err != nil {
		t.Fatalf("service.NewProcessor() error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	processor.Start(ctx)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(processor, repository, metrics, logger, promhttp.HandlerFor(registry, promhttp.HandlerOpts{})), cancel, processor
}
