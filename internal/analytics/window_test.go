package analytics

import (
	"errors"
	"math"
	"reflect"
	"testing"
)

func TestWindowEvictsOldestValue(t *testing.T) {
	window, err := NewWindow(3)
	if err != nil {
		t.Fatalf("NewWindow() error = %v", err)
	}

	for _, value := range []float64{1, 2, 3, 4} {
		if err := window.Add(value); err != nil {
			t.Fatalf("Add(%v) error = %v", value, err)
		}
	}

	if got, want := window.Values(), []float64{2, 3, 4}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Values() = %v, want %v", got, want)
	}
	if mean, ok := window.Mean(); !ok || mean != 3 {
		t.Fatalf("Mean() = (%v, %v), want (3, true)", mean, ok)
	}
	if !window.Full() || window.Len() != 3 || window.Capacity() != 3 {
		t.Fatalf("unexpected window state: len=%d capacity=%d full=%v", window.Len(), window.Capacity(), window.Full())
	}
}

func TestWindowRejectsInvalidInput(t *testing.T) {
	if _, err := NewWindow(0); !errors.Is(err, ErrInvalidWindowSize) {
		t.Fatalf("NewWindow(0) error = %v, want %v", err, ErrInvalidWindowSize)
	}

	window, err := NewWindow(3)
	if err != nil {
		t.Fatalf("NewWindow() error = %v", err)
	}
	if err := window.Add(math.NaN()); !errors.Is(err, ErrNonFiniteValue) {
		t.Fatalf("Add(NaN) error = %v, want %v", err, ErrNonFiniteValue)
	}
}
