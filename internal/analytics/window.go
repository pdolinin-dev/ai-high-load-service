// Package analytics содержит статистическое ядро сервиса без внешних зависимостей.
package analytics

import (
	"errors"
	"math"
)

var (
	ErrInvalidWindowSize = errors.New("window size must be greater than zero")
	ErrNonFiniteValue    = errors.New("value must be finite")
)

// Window — кольцевой буфер фиксированного размера, который хранит значения
// в порядке поступления. Синхронизацию при конкурентном доступе выполняет вызывающий код.
type Window struct {
	values []float64
	next   int
	count  int
	sum    float64
}

// NewWindow создаёт скользящее окно указанного размера.
func NewWindow(size int) (*Window, error) {
	if size <= 0 {
		return nil, ErrInvalidWindowSize
	}

	return &Window{values: make([]float64, size)}, nil
}

// Add добавляет значение и удаляет самое старое, если окно уже заполнено.
func (w *Window) Add(value float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return ErrNonFiniteValue
	}

	if w.count == len(w.values) {
		w.sum -= w.values[w.next]
	} else {
		w.count++
	}

	w.values[w.next] = value
	w.sum += value
	w.next = (w.next + 1) % len(w.values)
	return nil
}

// Mean возвращает скользящее среднее и признак наличия данных в окне.
func (w *Window) Mean() (float64, bool) {
	if w.count == 0 {
		return 0, false
	}
	return w.sum / float64(w.count), true
}

// Values возвращает копию значений от самого старого к самому новому.
func (w *Window) Values() []float64 {
	result := make([]float64, w.count)
	if w.count == 0 {
		return result
	}

	start := 0
	if w.count == len(w.values) {
		start = w.next
	}
	for i := 0; i < w.count; i++ {
		result[i] = w.values[(start+i)%len(w.values)]
	}
	return result
}

func (w *Window) Len() int      { return w.count }
func (w *Window) Capacity() int { return len(w.values) }
func (w *Window) Full() bool    { return w.count == len(w.values) }
