package analytics

import (
	"errors"
	"math"
)

const zeroVarianceEpsilon = 1e-9

var ErrInvalidThreshold = errors.New("z-score threshold must be greater than zero")

// Config задаёт параметры статистической модели из задания.
type Config struct {
	WindowSize int
	Threshold  float64
}

// Result содержит прогноз по предыдущему окну и сглаженное значение
// после добавления текущего измерения.
type Result struct {
	Current        float64 `json:"current"`
	Forecast       float64 `json:"forecast"`
	RollingAverage float64 `json:"rolling_average"`
	StandardDev    float64 `json:"standard_deviation"`
	ZScore         float64 `json:"z_score"`
	Anomaly        bool    `json:"anomaly"`
	Warmup         bool    `json:"warmup"`
	SampleCount    int     `json:"sample_count"`
}

// Analyzer вычисляет скользящее среднее и z-score без внешних зависимостей.
// Текущее значение сравнивается с предыдущим окном, поэтому проверяемая точка
// не может уменьшить собственную оценку аномальности.
type Analyzer struct {
	windowSize int
	threshold  float64
}

func New(config Config) (*Analyzer, error) {
	if config.WindowSize <= 0 {
		return nil, ErrInvalidWindowSize
	}
	if config.Threshold <= 0 || math.IsNaN(config.Threshold) || math.IsInf(config.Threshold, 0) {
		return nil, ErrInvalidThreshold
	}

	return &Analyzer{windowSize: config.WindowSize, threshold: config.Threshold}, nil
}

// Evaluate сравнивает текущее значение с предыдущими значениями размером до WindowSize.
func (a *Analyzer) Evaluate(history []float64, current float64) (Result, error) {
	if !finite(current) {
		return Result{}, ErrNonFiniteValue
	}

	baseline := history
	if len(baseline) > a.windowSize {
		baseline = baseline[len(baseline)-a.windowSize:]
	}
	for _, value := range baseline {
		if !finite(value) {
			return Result{}, ErrNonFiniteValue
		}
	}

	result := Result{
		Current:     current,
		Warmup:      len(baseline) < a.windowSize,
		SampleCount: len(baseline),
	}

	if len(baseline) == 0 {
		result.Forecast = current
		result.RollingAverage = current
		return result, nil
	}

	mean, standardDeviation := summarize(baseline)
	result.Forecast = mean
	result.StandardDev = standardDeviation

	denominator := standardDeviation
	if denominator < zeroVarianceEpsilon {
		denominator = zeroVarianceEpsilon
	}
	result.ZScore = (current - mean) / denominator
	result.Anomaly = !result.Warmup && math.Abs(result.ZScore) > a.threshold

	// При сглаживании учитывается текущее значение и сохраняется ровно WindowSize
	// измерений независимо от базового окна, использованного для поиска аномалий.
	smoothedHistory := baseline
	if len(smoothedHistory) == a.windowSize {
		smoothedHistory = smoothedHistory[1:]
	}
	smoothedSum := current
	for _, value := range smoothedHistory {
		smoothedSum += value
	}
	result.RollingAverage = smoothedSum / float64(len(smoothedHistory)+1)

	return result, nil
}

// summarize использует алгоритм Уэлфорда для численно устойчивого расчёта
// дисперсии генеральной совокупности в полном скользящем окне.
func summarize(values []float64) (mean float64, standardDeviation float64) {
	var squaredDifferences float64
	for index, value := range values {
		count := float64(index + 1)
		delta := value - mean
		mean += delta / count
		squaredDifferences += delta * (value - mean)
	}

	variance := squaredDifferences / float64(len(values))
	return mean, math.Sqrt(variance)
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
