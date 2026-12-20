// Package redisstore реализует общее для всех реплик окно на базе Redis.
package redisstore

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/pdolinin-dev/ai-high-load-service/internal/model"
	"github.com/pdolinin-dev/ai-high-load-service/internal/storage"
)

const (
	windowKeyPrefix = "metrics:window:"
	latestKeyPrefix = "analytics:latest:"
)

var appendScript = redis.NewScript(`
local previous = redis.call('LRANGE', KEYS[1], 0, tonumber(ARGV[2]) - 1)
redis.call('LPUSH', KEYS[1], ARGV[1])
redis.call('LTRIM', KEYS[1], 0, tonumber(ARGV[2]) - 1)
redis.call('EXPIRE', KEYS[1], ARGV[3])
return previous
`)

type Config struct {
	Address    string
	Password   string
	Database   int
	HistoryTTL time.Duration
}

type Repository struct {
	client     *redis.Client
	historyTTL time.Duration
}

func New(config Config) *Repository {
	client := redis.NewClient(&redis.Options{
		Addr:     config.Address,
		Password: config.Password,
		DB:       config.Database,
	})
	return &Repository{client: client, historyTTL: config.HistoryTTL}
}

// AppendAndReadPrevious выполняет чтение и обновление окна одной Lua-командой.
func (r *Repository) AppendAndReadPrevious(ctx context.Context, metric model.Metric, limit int) ([]model.Metric, error) {
	payload, err := json.Marshal(metric)
	if err != nil {
		return nil, fmt.Errorf("marshal metric: %w", err)
	}

	ttlSeconds := int64(r.historyTTL / time.Second)
	if ttlSeconds < 1 {
		ttlSeconds = 1
	}
	items, err := appendScript.Run(
		ctx,
		r.client,
		[]string{windowKeyPrefix + metric.DeviceID},
		string(payload),
		strconv.Itoa(limit),
		strconv.FormatInt(ttlSeconds, 10),
	).StringSlice()
	if err != nil {
		return nil, fmt.Errorf("update redis window: %w", err)
	}

	// Redis возвращает список от нового значения к старому, а аналитике нужен
	// хронологический порядок от старого значения к новому.
	previous := make([]model.Metric, len(items))
	for index, item := range items {
		var value model.Metric
		if unmarshalErr := json.Unmarshal([]byte(item), &value); unmarshalErr != nil {
			return nil, fmt.Errorf("unmarshal metric history: %w", unmarshalErr)
		}
		previous[len(items)-1-index] = value
	}
	return previous, nil
}

func (r *Repository) SetLatest(ctx context.Context, analysis model.Analysis, ttl time.Duration) error {
	payload, err := json.Marshal(analysis)
	if err != nil {
		return fmt.Errorf("marshal analysis: %w", err)
	}
	if err := r.client.Set(ctx, latestKeyPrefix+analysis.DeviceID, payload, ttl).Err(); err != nil {
		return fmt.Errorf("cache analysis: %w", err)
	}
	return nil
}

func (r *Repository) GetLatest(ctx context.Context, deviceID string) (model.Analysis, error) {
	payload, err := r.client.Get(ctx, latestKeyPrefix+deviceID).Bytes()
	if err == redis.Nil {
		return model.Analysis{}, storage.ErrNotFound
	}
	if err != nil {
		return model.Analysis{}, fmt.Errorf("read cached analysis: %w", err)
	}

	var analysis model.Analysis
	if err := json.Unmarshal(payload, &analysis); err != nil {
		return model.Analysis{}, fmt.Errorf("unmarshal cached analysis: %w", err)
	}
	return analysis, nil
}

func (r *Repository) Ping(ctx context.Context) error {
	if err := r.client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("ping redis: %w", err)
	}
	return nil
}

func (r *Repository) Close() error { return r.client.Close() }
