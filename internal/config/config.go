// Package config загружает настройки сервиса из переменных окружения.
package config

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"time"
)

type Config struct {
	HTTPAddress     string
	DebugAddress    string
	RedisAddress    string
	RedisPassword   string
	RedisDatabase   int
	WindowSize      int
	ZScoreThreshold float64
	Workers         int
	QueueSize       int
	HistoryTTL      time.Duration
	CacheTTL        time.Duration
}

func Load() (Config, error) {
	config := Config{
		HTTPAddress:     envString("HTTP_ADDRESS", ":8080"),
		DebugAddress:    os.Getenv("DEBUG_ADDRESS"),
		RedisAddress:    envString("REDIS_ADDRESS", "localhost:6379"),
		RedisPassword:   os.Getenv("REDIS_PASSWORD"),
		WindowSize:      50,
		ZScoreThreshold: 2,
		Workers:         runtime.GOMAXPROCS(0) * 2,
		QueueSize:       4096,
		HistoryTTL:      time.Hour,
		CacheTTL:        5 * time.Minute,
	}

	var err error
	if config.RedisDatabase, err = envInt("REDIS_DATABASE", 0); err != nil {
		return Config{}, err
	}
	if config.WindowSize, err = envInt("ANALYTICS_WINDOW_SIZE", config.WindowSize); err != nil {
		return Config{}, err
	}
	if config.ZScoreThreshold, err = envFloat("ANALYTICS_ZSCORE_THRESHOLD", config.ZScoreThreshold); err != nil {
		return Config{}, err
	}
	if config.Workers, err = envInt("ANALYTICS_WORKERS", config.Workers); err != nil {
		return Config{}, err
	}
	if config.QueueSize, err = envInt("ANALYTICS_QUEUE_SIZE", config.QueueSize); err != nil {
		return Config{}, err
	}
	if config.HistoryTTL, err = envDuration("REDIS_HISTORY_TTL", config.HistoryTTL); err != nil {
		return Config{}, err
	}
	if config.CacheTTL, err = envDuration("REDIS_CACHE_TTL", config.CacheTTL); err != nil {
		return Config{}, err
	}

	if config.WindowSize <= 0 || config.Workers <= 0 || config.QueueSize <= 0 {
		return Config{}, fmt.Errorf("window size, workers and queue size must be greater than zero")
	}
	return config, nil
}

func envString(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func envInt(name string, fallback int) (int, error) {
	value := os.Getenv(name)
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", name, err)
	}
	return parsed, nil
}

func envFloat(name string, fallback float64) (float64, error) {
	value := os.Getenv(name)
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", name, err)
	}
	return parsed, nil
}

func envDuration(name string, fallback time.Duration) (time.Duration, error) {
	value := os.Getenv(name)
	if value == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", name, err)
	}
	return parsed, nil
}
