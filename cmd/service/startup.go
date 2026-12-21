package main

import (
	"context"
	"log/slog"
	"time"
)

type redisPinger interface {
	Ping(context.Context) error
}

// waitForRedis повторяет подключение до готовности Redis или остановки приложения.
// Ограничение отдельной попытки позволяет быстро обрабатывать сигнал завершения.
func waitForRedis(ctx context.Context, repository redisPinger, interval time.Duration, logger *slog.Logger) error {
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		attemptContext, cancel := context.WithTimeout(ctx, time.Second)
		err := repository.Ping(attemptContext)
		cancel()
		if err == nil {
			return nil
		}
		logger.Warn("ожидание Redis", "attempt", attempt, "error", err)
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
