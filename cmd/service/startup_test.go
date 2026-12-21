package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

type pingFunc func(context.Context) error

func (f pingFunc) Ping(ctx context.Context) error { return f(ctx) }

func TestWaitForRedisRetriesUntilReady(t *testing.T) {
	attempts := 0
	repo := pingFunc(func(context.Context) error {
		attempts++
		if attempts < 3 {
			return errors.New("Redis ещё запускается")
		}
		return nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := waitForRedis(ctx, repo, time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	if attempts != 3 {
		t.Fatalf("attempts=%d, want 3", attempts)
	}
}

func TestWaitForRedisStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	repo := pingFunc(func(attempt context.Context) error {
		cancel()
		<-attempt.Done()
		return attempt.Err()
	})
	if err := waitForRedis(ctx, repo, time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil))); !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v, want context.Canceled", err)
	}
}
