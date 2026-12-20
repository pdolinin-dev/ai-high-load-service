// Package storage задаёт контракт постоянного хранилища и тестовую реализацию в памяти.
package storage

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/pdolinin-dev/ai-high-load-service/internal/model"
)

var ErrNotFound = errors.New("analysis not found")

// Repository атомарно обновляет окно измерений и хранит последний результат аналитики.
type Repository interface {
	AppendAndReadPrevious(ctx context.Context, metric model.Metric, limit int) ([]model.Metric, error)
	SetLatest(ctx context.Context, analysis model.Analysis, ttl time.Duration) error
	GetLatest(ctx context.Context, deviceID string) (model.Analysis, error)
	Ping(ctx context.Context) error
	Close() error
}

// MemoryRepository используется в unit-тестах без внешнего Redis.
type MemoryRepository struct {
	mu      sync.RWMutex
	history map[string][]model.Metric
	latest  map[string]model.Analysis
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		history: make(map[string][]model.Metric),
		latest:  make(map[string]model.Analysis),
	}
}

func (r *MemoryRepository) AppendAndReadPrevious(_ context.Context, metric model.Metric, limit int) ([]model.Metric, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	values := r.history[metric.DeviceID]
	if len(values) > limit {
		values = values[len(values)-limit:]
	}
	previous := append([]model.Metric(nil), values...)

	values = append(values, metric)
	if len(values) > limit {
		values = values[len(values)-limit:]
	}
	r.history[metric.DeviceID] = append([]model.Metric(nil), values...)
	return previous, nil
}

func (r *MemoryRepository) SetLatest(_ context.Context, analysis model.Analysis, _ time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.latest[analysis.DeviceID] = analysis
	return nil
}

func (r *MemoryRepository) GetLatest(_ context.Context, deviceID string) (model.Analysis, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	analysis, ok := r.latest[deviceID]
	if !ok {
		return model.Analysis{}, ErrNotFound
	}
	return analysis, nil
}

func (r *MemoryRepository) Ping(context.Context) error { return nil }
func (r *MemoryRepository) Close() error               { return nil }
