// Package model содержит структуры данных, общие для слоёв приложения.
package model

import (
	"errors"
	"math"
	"regexp"
	"time"
)

var (
	ErrInvalidDeviceID  = errors.New("device_id must contain 1-64 letters, digits, dots, underscores or hyphens")
	ErrInvalidTimestamp = errors.New("timestamp is required")
	ErrInvalidCPU       = errors.New("cpu must be a finite number between 0 and 100")
	ErrInvalidRPS       = errors.New("rps must be a finite non-negative number")
)

var deviceIDPattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)

// Metric представляет одно измерение, полученное от устройства или генератора нагрузки.
type Metric struct {
	DeviceID  string    `json:"device_id"`
	Timestamp time.Time `json:"timestamp"`
	CPU       float64   `json:"cpu"`
	RPS       float64   `json:"rps"`
}

// Validate проверяет входные данные до постановки задания в очередь.
func (m Metric) Validate() error {
	if !deviceIDPattern.MatchString(m.DeviceID) {
		return ErrInvalidDeviceID
	}
	if m.Timestamp.IsZero() {
		return ErrInvalidTimestamp
	}
	if !finite(m.CPU) || m.CPU < 0 || m.CPU > 100 {
		return ErrInvalidCPU
	}
	if !finite(m.RPS) || m.RPS < 0 {
		return ErrInvalidRPS
	}
	return nil
}

// FieldAnalysis содержит результат анализа одного числового показателя.
type FieldAnalysis struct {
	Current        float64 `json:"current"`
	Forecast       float64 `json:"forecast"`
	RollingAverage float64 `json:"rolling_average"`
	StandardDev    float64 `json:"standard_deviation"`
	ZScore         float64 `json:"z_score"`
	Anomaly        bool    `json:"anomaly"`
	Warmup         bool    `json:"warmup"`
	SampleCount    int     `json:"sample_count"`
}

// Analysis объединяет результаты для CPU и RPS одного события.
type Analysis struct {
	DeviceID  string        `json:"device_id"`
	Timestamp time.Time     `json:"timestamp"`
	CPU       FieldAnalysis `json:"cpu"`
	RPS       FieldAnalysis `json:"rps"`
	Anomaly   bool          `json:"anomaly"`
	CacheHit  bool          `json:"cache_hit"`
}

// AnalysisInput сохраняет ровно то окно, по которому вычислен результат.
// Позднейшие события не меняют исходные данные уже сохранённого расчёта.
type AnalysisInput struct {
	Metric     Metric    `json:"metric"`
	CPUHistory []float64 `json:"cpu_history"`
	RPSHistory []float64 `json:"rps_history"`
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
