// Package redisstore реализует общее для всех реплик окно на базе Redis.
package redisstore

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/pdolinin-dev/ai-high-load-service/internal/model"
	"github.com/pdolinin-dev/ai-high-load-service/internal/storage"
)

const (
	windowKeyPrefix = "metrics:window:v2:"
	latestKeyPrefix = "analytics:latest:"
	inputKeyPrefix  = "analytics:input:v1:"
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
		Addr:                  config.Address,
		Password:              config.Password,
		DB:                    config.Database,
		ContextTimeoutEnabled: true,
	})
	return &Repository{client: client, historyTTL: config.HistoryTTL}
}

// AppendAndReadPrevious выполняет чтение и обновление окна одной Lua-командой.
func (r *Repository) AppendAndReadPrevious(ctx context.Context, metric model.Metric, limit int) ([]model.Metric, error) {
	// В окне нужны только CPU и RPS: два float64 занимают 16 байт.
	// Исключение повторяющихся JSON-полей уменьшает сетевой трафик и затраты на разбор.
	payload := encodeSample(metric)

	ttlSeconds := int64(r.historyTTL / time.Second)
	if ttlSeconds < 1 {
		ttlSeconds = 1
	}
	items, err := appendScript.Run(
		ctx,
		r.client,
		[]string{windowKeyPrefix + metric.DeviceID},
		string(payload[:]),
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
		value, decodeErr := decodeSample(item)
		if decodeErr != nil {
			return nil, decodeErr
		}
		previous[len(items)-1-index] = value
	}
	return previous, nil
}

func encodeSample(metric model.Metric) [16]byte {
	var payload [16]byte
	binary.BigEndian.PutUint64(payload[:8], math.Float64bits(metric.CPU))
	binary.BigEndian.PutUint64(payload[8:], math.Float64bits(metric.RPS))
	return payload
}

func decodeSample(payload string) (model.Metric, error) {
	if len(payload) != 16 {
		return model.Metric{}, fmt.Errorf("invalid history sample length: %d", len(payload))
	}
	return model.Metric{
		CPU: math.Float64frombits(binary.BigEndian.Uint64([]byte(payload[:8]))),
		RPS: math.Float64frombits(binary.BigEndian.Uint64([]byte(payload[8:]))),
	}, nil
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

func (r *Repository) SaveAnalysis(ctx context.Context, input model.AnalysisInput, analysis model.Analysis, ttl time.Duration) error {
	source, err := json.Marshal(input)
	if err != nil {
		return fmt.Errorf("marshal analysis input: %w", err)
	}
	cached, err := json.Marshal(analysis)
	if err != nil {
		return fmt.Errorf("marshal analysis: %w", err)
	}
	// Исходное окно и готовый результат публикуются одной транзакцией.
	// Поэтому оба режима чтения относятся к одному сохранённому событию.
	_, err = r.client.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		pipe.Set(ctx, inputKeyPrefix+analysis.DeviceID, source, r.historyTTL)
		pipe.Set(ctx, latestKeyPrefix+analysis.DeviceID, cached, ttl)
		return nil
	})
	if err != nil {
		return fmt.Errorf("save analysis snapshot: %w", err)
	}
	return nil
}

func (r *Repository) GetAnalysisInput(ctx context.Context, deviceID string) (model.AnalysisInput, error) {
	payload, err := r.client.Get(ctx, inputKeyPrefix+deviceID).Bytes()
	if err == redis.Nil {
		return model.AnalysisInput{}, storage.ErrNotFound
	}
	if err != nil {
		return model.AnalysisInput{}, fmt.Errorf("read analysis input: %w", err)
	}
	var input model.AnalysisInput
	if err := json.Unmarshal(payload, &input); err != nil {
		return model.AnalysisInput{}, fmt.Errorf("unmarshal analysis input: %w", err)
	}
	return input, nil
}

func (r *Repository) Ping(ctx context.Context) error {
	if err := r.client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("ping redis: %w", err)
	}
	return nil
}

func (r *Repository) Close() error { return r.client.Close() }
