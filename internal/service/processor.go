// Package service связывает очередь, статистический анализ и хранилище.
package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/pdolinin-dev/ai-high-load-service/internal/analytics"
	"github.com/pdolinin-dev/ai-high-load-service/internal/model"
	"github.com/pdolinin-dev/ai-high-load-service/internal/observability"
	"github.com/pdolinin-dev/ai-high-load-service/internal/storage"
)

var (
	ErrQueueFull        = errors.New("analytics queue is full")
	ErrProcessorStopped = errors.New("analytics processor is stopped")
)

type Config struct {
	Workers   int
	QueueSize int
	Window    int
	CacheTTL  time.Duration
}

type result struct {
	analysis model.Analysis
	err      error
}

type job struct {
	ctx      context.Context
	metric   model.Metric
	response chan result
}

type Processor struct {
	config   Config
	repo     storage.Repository
	analyzer *analytics.Analyzer
	metrics  *observability.Metrics
	jobs     chan job
	done     chan struct{}
	wg       sync.WaitGroup
}

func NewProcessor(config Config, repo storage.Repository, analyzer *analytics.Analyzer, metrics *observability.Metrics) (*Processor, error) {
	if config.Workers <= 0 {
		return nil, errors.New("workers must be greater than zero")
	}
	if config.QueueSize <= 0 {
		return nil, errors.New("queue size must be greater than zero")
	}
	if config.Window <= 0 {
		return nil, errors.New("window must be greater than zero")
	}
	return &Processor{
		config:   config,
		repo:     repo,
		analyzer: analyzer,
		metrics:  metrics,
		jobs:     make(chan job, config.QueueSize),
		done:     make(chan struct{}),
	}, nil
}

// Start запускает фиксированный пул goroutine для контролируемого параллелизма.
func (p *Processor) Start(ctx context.Context) {
	for index := 0; index < p.config.Workers; index++ {
		p.wg.Add(1)
		go p.worker(ctx)
	}
}

// Submit ставит событие в ограниченную очередь и ожидает результат конкретного worker.
func (p *Processor) Submit(ctx context.Context, metric model.Metric) (model.Analysis, error) {
	response := make(chan result, 1)
	work := job{ctx: ctx, metric: metric, response: response}

	select {
	case <-p.done:
		return model.Analysis{}, ErrProcessorStopped
	case <-ctx.Done():
		return model.Analysis{}, ctx.Err()
	case p.jobs <- work:
		p.metrics.SetQueueDepth(len(p.jobs))
	default:
		return model.Analysis{}, ErrQueueFull
	}

	select {
	case <-p.done:
		return model.Analysis{}, ErrProcessorStopped
	case <-ctx.Done():
		return model.Analysis{}, ctx.Err()
	case completed := <-response:
		return completed.analysis, completed.err
	}
}

// Close запрещает новые задания и ожидает завершения worker goroutines.
func (p *Processor) Close() {
	select {
	case <-p.done:
		return
	default:
		close(p.done)
	}
	p.wg.Wait()
}

func (p *Processor) worker(ctx context.Context) {
	defer p.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.done:
			return
		case work := <-p.jobs:
			p.metrics.SetQueueDepth(len(p.jobs))
			analysis, err := p.process(work.ctx, work.metric)
			work.response <- result{analysis: analysis, err: err}
		}
	}
}

func (p *Processor) process(ctx context.Context, metric model.Metric) (model.Analysis, error) {
	started := time.Now()
	history, err := p.repo.AppendAndReadPrevious(ctx, metric, p.config.Window)
	if err != nil {
		p.metrics.RecordAnalyticsError()
		return model.Analysis{}, fmt.Errorf("append metric: %w", err)
	}

	cpuHistory := make([]float64, len(history))
	rpsHistory := make([]float64, len(history))
	for index, previous := range history {
		cpuHistory[index] = previous.CPU
		rpsHistory[index] = previous.RPS
	}

	input := model.AnalysisInput{Metric: metric, CPUHistory: cpuHistory, RPSHistory: rpsHistory}
	analysis, err := p.evaluate(input)
	if err != nil {
		p.metrics.RecordAnalyticsError()
		return model.Analysis{}, err
	}
	if err := p.repo.SaveAnalysis(ctx, input, analysis, p.config.CacheTTL); err != nil {
		p.metrics.RecordAnalyticsError()
		return model.Analysis{}, fmt.Errorf("save latest analysis: %w", err)
	}
	p.metrics.RecordProcessed(analysis.CPU.Anomaly, analysis.RPS.Anomaly, time.Since(started))
	return analysis, nil
}

// RecomputeLatest читает исходное окно и повторяет те же вычисления без кэша результата.
// Чтение не изменяет окно, кэш и счётчики принятых событий или аномалий.
func (p *Processor) RecomputeLatest(ctx context.Context, deviceID string) (model.Analysis, error) {
	input, err := p.repo.GetAnalysisInput(ctx, deviceID)
	if err != nil {
		return model.Analysis{}, err
	}
	return p.evaluate(input)
}

func (p *Processor) evaluate(input model.AnalysisInput) (model.Analysis, error) {
	metric := input.Metric
	cpu, err := p.analyzer.Evaluate(input.CPUHistory, metric.CPU)
	if err != nil {
		return model.Analysis{}, fmt.Errorf("analyze cpu: %w", err)
	}
	rps, err := p.analyzer.Evaluate(input.RPSHistory, metric.RPS)
	if err != nil {
		return model.Analysis{}, fmt.Errorf("analyze rps: %w", err)
	}

	analysis := model.Analysis{
		DeviceID:  metric.DeviceID,
		Timestamp: metric.Timestamp,
		CPU:       fieldAnalysis(cpu),
		RPS:       fieldAnalysis(rps),
		Anomaly:   cpu.Anomaly || rps.Anomaly,
	}
	return analysis, nil
}

func fieldAnalysis(result analytics.Result) model.FieldAnalysis {
	return model.FieldAnalysis{
		Current:        result.Current,
		Forecast:       result.Forecast,
		RollingAverage: result.RollingAverage,
		StandardDev:    result.StandardDev,
		ZScore:         result.ZScore,
		Anomaly:        result.Anomaly,
		Warmup:         result.Warmup,
		SampleCount:    result.SampleCount,
	}
}
