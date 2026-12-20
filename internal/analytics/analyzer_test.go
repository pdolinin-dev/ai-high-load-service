package analytics

import (
	"math"
	"math/rand"
	"testing"
)

func TestAnalyzerDetectsPositiveAndNegativeAnomalies(t *testing.T) {
	analyzer := newTestAnalyzer(t, 5, 2)
	history := []float64{9, 10, 10, 10, 11}

	positive, err := analyzer.Evaluate(history, 20)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if !positive.Anomaly || positive.ZScore <= 2 || positive.Warmup {
		t.Fatalf("positive result = %+v, want a ready positive anomaly", positive)
	}

	negative, err := analyzer.Evaluate(history, 0)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if !negative.Anomaly || negative.ZScore >= -2 {
		t.Fatalf("negative result = %+v, want a negative anomaly", negative)
	}
}

func TestAnalyzerWaitsForCompleteWindow(t *testing.T) {
	analyzer := newTestAnalyzer(t, 5, 2)
	result, err := analyzer.Evaluate([]float64{10, 10, 10, 10}, 100)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if !result.Warmup || result.Anomaly {
		t.Fatalf("result = %+v, want warmup without an anomaly", result)
	}
}

func TestAnalyzerHandlesZeroVariance(t *testing.T) {
	analyzer := newTestAnalyzer(t, 5, 2)
	result, err := analyzer.Evaluate([]float64{10, 10, 10, 10, 10}, 11)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if !result.Anomaly || math.IsInf(result.ZScore, 0) || math.IsNaN(result.ZScore) {
		t.Fatalf("result = %+v, want a finite anomaly score", result)
	}
}

func TestSyntheticAnomalyQuality(t *testing.T) {
	const (
		windowSize = 50
		points     = 10_000
	)

	analyzer := newTestAnalyzer(t, windowSize, 2)
	window, err := NewWindow(windowSize)
	if err != nil {
		t.Fatalf("NewWindow() error = %v", err)
	}
	random := rand.New(rand.NewSource(42))

	var truePositive, trueNegative, falsePositive, falseNegative int
	for index := 0; index < points; index++ {
		value := 50 + 2*math.Sin(float64(index)/150) + random.NormFloat64()*1.5
		injectedAnomaly := index >= windowSize && index%100 == 0
		if injectedAnomaly {
			value += 15
		}

		result, evaluateErr := analyzer.Evaluate(window.Values(), value)
		if evaluateErr != nil {
			t.Fatalf("Evaluate() error = %v", evaluateErr)
		}
		if !result.Warmup {
			switch {
			case injectedAnomaly && result.Anomaly:
				truePositive++
			case injectedAnomaly:
				falseNegative++
			case result.Anomaly:
				falsePositive++
			default:
				trueNegative++
			}
		}
		if addErr := window.Add(value); addErr != nil {
			t.Fatalf("Add() error = %v", addErr)
		}
	}

	total := truePositive + trueNegative + falsePositive + falseNegative
	accuracy := float64(truePositive+trueNegative) / float64(total)
	recall := float64(truePositive) / float64(truePositive+falseNegative)
	falsePositiveRate := float64(falsePositive) / float64(falsePositive+trueNegative)
	t.Logf("confusion matrix: TP=%d TN=%d FP=%d FN=%d", truePositive, trueNegative, falsePositive, falseNegative)
	t.Logf("accuracy=%.2f%% recall=%.2f%% false_positive_rate=%.2f%%", accuracy*100, recall*100, falsePositiveRate*100)

	if accuracy < 0.70 {
		t.Errorf("accuracy = %.4f, want >= 0.70", accuracy)
	}
	if recall < 0.70 {
		t.Errorf("recall = %.4f, want >= 0.70", recall)
	}
	if falsePositiveRate >= 0.10 {
		t.Errorf("false positive rate = %.4f, want < 0.10", falsePositiveRate)
	}
}

func TestSyntheticForecastAccuracy(t *testing.T) {
	const windowSize = 50
	analyzer := newTestAnalyzer(t, windowSize, 2)
	window, err := NewWindow(windowSize)
	if err != nil {
		t.Fatalf("NewWindow() error = %v", err)
	}
	random := rand.New(rand.NewSource(84))

	var absolutePercentageError float64
	var evaluated int
	for index := 0; index < 5_000; index++ {
		value := 100 + 5*math.Sin(float64(index)/200) + random.NormFloat64()
		result, evaluateErr := analyzer.Evaluate(window.Values(), value)
		if evaluateErr != nil {
			t.Fatalf("Evaluate() error = %v", evaluateErr)
		}
		if !result.Warmup {
			absolutePercentageError += math.Abs((value - result.Forecast) / value)
			evaluated++
		}
		if addErr := window.Add(value); addErr != nil {
			t.Fatalf("Add() error = %v", addErr)
		}
	}

	mape := absolutePercentageError / float64(evaluated)
	forecastAccuracy := 1 - mape
	t.Logf("forecast MAPE=%.2f%% accuracy=%.2f%%", mape*100, forecastAccuracy*100)
	if forecastAccuracy < 0.70 {
		t.Errorf("forecast accuracy = %.4f, want >= 0.70", forecastAccuracy)
	}
}

func BenchmarkAnalyzerEvaluate(b *testing.B) {
	analyzer, err := New(Config{WindowSize: 50, Threshold: 2})
	if err != nil {
		b.Fatal(err)
	}
	history := make([]float64, 50)
	for index := range history {
		history[index] = 50 + float64(index%5)
	}

	b.ReportAllocs()
	for index := 0; index < b.N; index++ {
		if _, evaluateErr := analyzer.Evaluate(history, 51); evaluateErr != nil {
			b.Fatal(evaluateErr)
		}
	}
}

func newTestAnalyzer(t *testing.T, windowSize int, threshold float64) *Analyzer {
	t.Helper()
	analyzer, err := New(Config{WindowSize: windowSize, Threshold: threshold})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return analyzer
}
