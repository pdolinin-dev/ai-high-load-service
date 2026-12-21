// Package httpapi реализует HTTP-контракт сервиса.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/pdolinin-dev/ai-high-load-service/internal/model"
	"github.com/pdolinin-dev/ai-high-load-service/internal/observability"
	"github.com/pdolinin-dev/ai-high-load-service/internal/service"
	"github.com/pdolinin-dev/ai-high-load-service/internal/storage"
)

const maxRequestBodySize = 64 << 10

type Handler struct {
	processor *service.Processor
	repo      storage.Repository
	metrics   *observability.Metrics
	logger    *slog.Logger
}

func New(processor *service.Processor, repo storage.Repository, metrics *observability.Metrics, logger *slog.Logger, prometheusHandler http.Handler) http.Handler {
	handler := &Handler{processor: processor, repo: repo, metrics: metrics, logger: logger}
	mux := http.NewServeMux()
	mux.Handle("POST /api/v1/metrics", metrics.InstrumentHandler("/api/v1/metrics", http.HandlerFunc(handler.ingest)))
	mux.Handle("GET /api/v1/analyze/{deviceID}", metrics.InstrumentHandler("/api/v1/analyze/{deviceID}", http.HandlerFunc(handler.latest)))
	mux.Handle("GET /healthz", metrics.InstrumentHandler("/healthz", http.HandlerFunc(handler.health)))
	mux.Handle("GET /readyz", metrics.InstrumentHandler("/readyz", http.HandlerFunc(handler.ready)))
	if prometheusHandler == nil {
		prometheusHandler = promhttp.Handler()
	}
	mux.Handle("GET /metrics", prometheusHandler)
	return mux
}

func (h *Handler) ingest(writer http.ResponseWriter, request *http.Request) {
	defer request.Body.Close()
	decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, maxRequestBodySize))
	decoder.DisallowUnknownFields()

	var metric model.Metric
	if err := decoder.Decode(&metric); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := ensureSingleJSONValue(decoder); err != nil {
		writeError(writer, http.StatusBadRequest, "request body must contain one JSON object")
		return
	}
	if err := metric.Validate(); err != nil {
		writeError(writer, http.StatusUnprocessableEntity, err.Error())
		return
	}

	analysis, err := h.processor.Submit(request.Context(), metric)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, service.ErrQueueFull) || errors.Is(err, service.ErrProcessorStopped) {
			status = http.StatusServiceUnavailable
		}
		h.logger.Error("не удалось обработать метрику", "error", err, "device_id", metric.DeviceID)
		writeError(writer, status, "metric processing failed")
		return
	}

	writeJSON(writer, http.StatusOK, analysis)
}

func (h *Handler) latest(writer http.ResponseWriter, request *http.Request) {
	cacheMode := request.URL.Query().Get("cache")
	if cacheMode != "" && cacheMode != "on" && cacheMode != "off" {
		writeError(writer, http.StatusBadRequest, "cache must be on or off")
		return
	}
	mode := "cache"
	if cacheMode == "off" {
		mode = "recompute"
	}
	started := time.Now()
	defer func() { h.metrics.RecordAnalysisRead(mode, time.Since(started)) }()
	deviceID := request.PathValue("deviceID")
	if err := (model.Metric{DeviceID: deviceID, Timestamp: time.Now(), CPU: 0, RPS: 0}).Validate(); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid device_id")
		return
	}

	var analysis model.Analysis
	var err error
	if cacheMode == "off" {
		h.metrics.RecordCacheBypass()
		analysis, err = h.processor.RecomputeLatest(request.Context(), deviceID)
	} else {
		analysis, err = h.repo.GetLatest(request.Context(), deviceID)
	}
	if errors.Is(err, storage.ErrNotFound) {
		if cacheMode != "off" {
			h.metrics.RecordCache(false)
		}
		writeError(writer, http.StatusNotFound, "analysis not found")
		return
	}
	if err != nil {
		if cacheMode != "off" {
			h.metrics.RecordCache(false)
		}
		h.logger.Error("не удалось прочитать результат из кэша", "error", err, "device_id", deviceID)
		writeError(writer, http.StatusServiceUnavailable, "analysis storage is unavailable")
		return
	}

	if cacheMode != "off" {
		h.metrics.RecordCache(true)
		analysis.CacheHit = true
	}
	writeJSON(writer, http.StatusOK, analysis)
}

func (h *Handler) health(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) ready(writer http.ResponseWriter, request *http.Request) {
	ctx, cancel := context.WithTimeout(request.Context(), time.Second)
	defer cancel()
	if err := h.repo.Ping(ctx); err != nil {
		writeError(writer, http.StatusServiceUnavailable, "redis is unavailable")
		return
	}
	writeJSON(writer, http.StatusOK, map[string]string{"status": "ready"})
}

func ensureSingleJSONValue(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("extra JSON value")
		}
		return err
	}
	return nil
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}

func writeError(writer http.ResponseWriter, status int, message string) {
	writeJSON(writer, status, map[string]string{"error": message})
}
