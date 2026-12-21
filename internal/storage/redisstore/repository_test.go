package redisstore

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/pdolinin-dev/ai-high-load-service/internal/model"
)

var decodedSample model.Metric

func TestSampleRoundTrip(t *testing.T) {
	for _, metric := range []model.Metric{{CPU: 0, RPS: 0}, {CPU: 72.425, RPS: 1234.75}, {CPU: 100, RPS: 1e9}} {
		payload := encodeSample(metric)
		decoded, err := decodeSample(string(payload[:]))
		if err != nil || decoded.CPU != metric.CPU || decoded.RPS != metric.RPS {
			t.Fatalf("round trip = %+v, %v; want %+v", decoded, err, metric)
		}
	}
}

func TestDecodeSampleRejectsCorruptHistory(t *testing.T) {
	if _, err := decodeSample("invalid"); err == nil {
		t.Fatal("expected an error for corrupt history")
	}
}

// Одинаковые 50 измерений сравниваются в исходном JSON и компактном формате.
func BenchmarkDecodeHistory(b *testing.B) {
	metric := model.Metric{DeviceID: "sensor-42", Timestamp: time.Now().UTC(), CPU: 50, RPS: 1000}
	payload, err := json.Marshal(metric)
	if err != nil {
		b.Fatal(err)
	}
	compact := encodeSample(metric)
	compactString := string(compact[:])
	b.Run("JSON", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			for sample := 0; sample < 50; sample++ {
				var decoded model.Metric
				if err := json.Unmarshal(payload, &decoded); err != nil {
					b.Fatal(err)
				}
				decodedSample = decoded
			}
		}
	})
	b.Run("Compact", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			for sample := 0; sample < 50; sample++ {
				decoded, err := decodeSample(compactString)
				if err != nil {
					b.Fatal(err)
				}
				decodedSample = decoded
			}
		}
	})
}
