package model

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestMetricValidate(t *testing.T) {
	valid := Metric{DeviceID: "sensor-42", Timestamp: time.Now(), CPU: 50, RPS: 1000}
	if err := valid.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}

	tests := []struct {
		name   string
		metric Metric
		want   error
	}{
		{name: "device", metric: Metric{Timestamp: time.Now()}, want: ErrInvalidDeviceID},
		{name: "timestamp", metric: Metric{DeviceID: "sensor", CPU: 50}, want: ErrInvalidTimestamp},
		{name: "cpu range", metric: Metric{DeviceID: "sensor", Timestamp: time.Now(), CPU: 101}, want: ErrInvalidCPU},
		{name: "cpu nan", metric: Metric{DeviceID: "sensor", Timestamp: time.Now(), CPU: math.NaN()}, want: ErrInvalidCPU},
		{name: "rps", metric: Metric{DeviceID: "sensor", Timestamp: time.Now(), CPU: 50, RPS: -1}, want: ErrInvalidRPS},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.metric.Validate(); !errors.Is(err, test.want) {
				t.Fatalf("Validate() error = %v, want %v", err, test.want)
			}
		})
	}
}
