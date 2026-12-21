package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/pdolinin-dev/ai-high-load-service/internal/analytics"
	"github.com/pdolinin-dev/ai-high-load-service/internal/config"
	"github.com/pdolinin-dev/ai-high-load-service/internal/httpapi"
	"github.com/pdolinin-dev/ai-high-load-service/internal/observability"
	"github.com/pdolinin-dev/ai-high-load-service/internal/service"
	"github.com/pdolinin-dev/ai-high-load-service/internal/storage/redisstore"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("сервис завершился с ошибкой", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	signalContext, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSignals()

	settings, err := config.Load()
	if err != nil {
		return err
	}

	repository := redisstore.New(redisstore.Config{
		Address:    settings.RedisAddress,
		Password:   settings.RedisPassword,
		Database:   settings.RedisDatabase,
		HistoryTTL: settings.HistoryTTL,
	})
	defer repository.Close()

	analyzer, err := analytics.New(analytics.Config{
		WindowSize: settings.WindowSize,
		Threshold:  settings.ZScoreThreshold,
	})
	if err != nil {
		return err
	}

	registry := prometheus.NewRegistry()
	registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	metrics := observability.NewMetrics(registry)
	processor, err := service.NewProcessor(service.Config{
		Workers:   settings.Workers,
		QueueSize: settings.QueueSize,
		Window:    settings.WindowSize,
		CacheTTL:  settings.CacheTTL,
	}, repository, analyzer, metrics)
	if err != nil {
		return err
	}

	workerContext, stopWorkers := context.WithCancel(context.Background())
	processor.Start(workerContext)
	defer func() {
		stopWorkers()
		processor.Close()
	}()

	handler := httpapi.New(
		processor,
		repository,
		metrics,
		logger,
		promhttp.HandlerFor(registry, promhttp.HandlerOpts{}),
	)
	server := &http.Server{
		Addr:              settings.HTTPAddress,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverErrors := make(chan error, 1)
	// Профилирование включается отдельно и не публикуется через Service или Ingress.
	if settings.DebugAddress != "" {
		debugMux := http.NewServeMux()
		debugMux.HandleFunc("/debug/pprof/", pprof.Index)
		debugMux.HandleFunc("/debug/pprof/profile", pprof.Profile)
		debugMux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
		debugMux.HandleFunc("/debug/pprof/trace", pprof.Trace)
		debugServer := &http.Server{Addr: settings.DebugAddress, Handler: debugMux, ReadHeaderTimeout: 5 * time.Second}
		defer debugServer.Close()
		go func() {
			if err := debugServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logger.Error("ошибка сервера профилирования", "error", err)
			}
		}()
	}
	go func() {
		logger.Info("HTTP-сервер запущен", "address", settings.HTTPAddress)
		serverErrors <- server.ListenAndServe()
	}()

	// HTTP запускается сразу: liveness не зависит от Redis, readiness проверяет его отдельно.
	go func() {
		if err := waitForRedis(signalContext, repository, time.Second, logger); err == nil {
			logger.Info("Redis готов, сервис может принимать нагрузку")
		}
	}()
	select {
	case <-signalContext.Done():
		logger.Info("получен сигнал остановки")
	case serverErr := <-serverErrors:
		if !errors.Is(serverErr, http.ErrServerClosed) {
			return serverErr
		}
	}

	shutdownContext, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	return server.Shutdown(shutdownContext)
}
