// Package observability содержит метрики Prometheus и HTTP-инструментацию.
package observability

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

type Metrics struct {
	httpRequests      *prometheus.CounterVec
	httpDuration      *prometheus.HistogramVec
	ingested          prometheus.Counter
	anomalies         *prometheus.CounterVec
	analyticsErrors   prometheus.Counter
	queueDepth        prometheus.Gauge
	cacheRequests     *prometheus.CounterVec
	processingSeconds prometheus.Histogram
	readSeconds       *prometheus.HistogramVec
}

func NewMetrics(registerer prometheus.Registerer) *Metrics {
	metrics := &Metrics{
		readSeconds: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "analysis_read_duration_seconds",
			Help:    "Время HTTP-чтения аналитики по режимам использования кэша.",
			Buckets: prometheus.ExponentialBuckets(0.00001, 2, 20),
		}, []string{"mode"}),
		httpRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Общее количество HTTP-запросов.",
		}, []string{"method", "route", "code"}),
		httpDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "Продолжительность обработки HTTP-запросов.",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route"}),
		ingested: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "metrics_ingested_total",
			Help: "Количество обработанных входных метрик.",
		}),
		anomalies: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "anomalies_total",
			Help: "Количество найденных аномалий по полям.",
		}, []string{"field"}),
		analyticsErrors: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "analytics_errors_total",
			Help: "Количество ошибок обработки аналитики.",
		}),
		queueDepth: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "analytics_queue_depth",
			Help: "Текущее количество заданий в очереди аналитики.",
		}),
		cacheRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "analytics_cache_requests_total",
			Help: "Количество обращений к кэшу последнего результата.",
		}, []string{"result"}),
		processingSeconds: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "analytics_processing_duration_seconds",
			Help:    "Продолжительность обработки одного события.",
			Buckets: prometheus.ExponentialBuckets(0.0001, 2, 14),
		}),
	}

	registerer.MustRegister(
		metrics.httpRequests,
		metrics.httpDuration,
		metrics.ingested,
		metrics.anomalies,
		metrics.analyticsErrors,
		metrics.queueDepth,
		metrics.cacheRequests,
		metrics.processingSeconds,
		metrics.readSeconds,
	)
	return metrics
}

func (m *Metrics) SetQueueDepth(depth int) { m.queueDepth.Set(float64(depth)) }

func (m *Metrics) RecordProcessed(cpuAnomaly, rpsAnomaly bool, duration time.Duration) {
	m.ingested.Inc()
	if cpuAnomaly {
		m.anomalies.WithLabelValues("cpu").Inc()
	}
	if rpsAnomaly {
		m.anomalies.WithLabelValues("rps").Inc()
	}
	m.processingSeconds.Observe(duration.Seconds())
}

func (m *Metrics) RecordAnalyticsError() { m.analyticsErrors.Inc() }

func (m *Metrics) RecordAnalysisRead(mode string, duration time.Duration) {
	m.readSeconds.WithLabelValues(mode).Observe(duration.Seconds())
}

func (m *Metrics) RecordCacheBypass() { m.cacheRequests.WithLabelValues("bypass").Inc() }

func (m *Metrics) RecordCache(hit bool) {
	result := "miss"
	if hit {
		result = "hit"
	}
	m.cacheRequests.WithLabelValues(result).Inc()
}

// InstrumentHandler добавляет стабильную метку маршрута без device_id и другой высокой кардинальности.
func (m *Metrics) InstrumentHandler(route string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		started := time.Now()
		wrapped := &statusWriter{ResponseWriter: writer, status: http.StatusOK}
		next.ServeHTTP(wrapped, request)
		m.httpRequests.WithLabelValues(request.Method, route, strconv.Itoa(wrapped.status)).Inc()
		m.httpDuration.WithLabelValues(request.Method, route).Observe(time.Since(started).Seconds())
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
