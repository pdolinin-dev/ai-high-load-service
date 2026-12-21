package redisstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/pdolinin-dev/ai-high-load-service/internal/model"
	"github.com/pdolinin-dev/ai-high-load-service/internal/storage"
)

// Тест запускается явно с REDIS_TEST_ADDRESS и проверяет настоящий Redis.
func TestRedisWindowIntegration(t *testing.T) {
	address := os.Getenv("REDIS_TEST_ADDRESS")
	if address == "" {
		t.Skip("set REDIS_TEST_ADDRESS to run the Redis integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	repository := New(Config{Address: address, Password: os.Getenv("REDIS_TEST_PASSWORD"), HistoryTTL: time.Minute})
	defer repository.Close()
	deviceID := fmt.Sprintf("integration-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		// Удаляются только ключи, созданные данным тестом.
		_ = repository.client.Del(context.Background(), windowKeyPrefix+deviceID, latestKeyPrefix+deviceID, inputKeyPrefix+deviceID).Err()
	})
	for i := 0; i < 60; i++ {
		metric := model.Metric{DeviceID: deviceID, Timestamp: time.Now().UTC(), CPU: float64(i), RPS: float64(i * 10)}
		previous, err := repository.AppendAndReadPrevious(ctx, metric, 50)
		if err != nil {
			t.Fatal(err)
		}
		wantLength := i
		if wantLength > 50 {
			wantLength = 50
		}
		if len(previous) != wantLength {
			t.Fatalf("event %d: history length = %d, want %d", i, len(previous), wantLength)
		}
		for j, sample := range previous {
			wantCPU := float64(i - wantLength + j)
			if sample.CPU != wantCPU || sample.RPS != wantCPU*10 {
				t.Fatalf("event %d: history[%d] = %+v, want cpu=%v rps=%v", i, j, sample, wantCPU, wantCPU*10)
			}
		}
	}
	analysis := model.Analysis{DeviceID: deviceID, Timestamp: time.Now().UTC(), Anomaly: true}
	if err := repository.SetLatest(ctx, analysis, time.Minute); err != nil {
		t.Fatal(err)
	}
	cached, err := repository.GetLatest(ctx, deviceID)
	if err != nil || cached.DeviceID != deviceID || !cached.Anomaly || !cached.Timestamp.Equal(analysis.Timestamp) {
		t.Fatalf("cache round trip = %+v, %v", cached, err)
	}
	if length := repository.client.LLen(ctx, windowKeyPrefix+deviceID).Val(); length != 50 {
		t.Fatalf("Redis list length = %d, want 50", length)
	}
	input := model.AnalysisInput{
		Metric:     model.Metric{DeviceID: deviceID, Timestamp: analysis.Timestamp, CPU: 50, RPS: 1000},
		CPUHistory: []float64{49, 50, 51}, RPSHistory: []float64{900, 1000, 1100},
	}
	if err := repository.SaveAnalysis(ctx, input, analysis, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	actualInput, err := repository.GetAnalysisInput(ctx, deviceID)
	if err != nil || !reflect.DeepEqual(input, actualInput) {
		t.Fatalf("input round trip=%+v, %v", actualInput, err)
	}
	if ttl := repository.client.TTL(ctx, inputKeyPrefix+deviceID).Val(); ttl <= 30*time.Second || ttl > time.Minute {
		t.Fatalf("source TTL=%v, expected history TTL", ttl)
	}
	if ttl := repository.client.TTL(ctx, latestKeyPrefix+deviceID).Val(); ttl <= 0 || ttl > 30*time.Second {
		t.Fatalf("cache TTL=%v", ttl)
	}
	if err := repository.client.Del(ctx, latestKeyPrefix+deviceID).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.GetLatest(ctx, deviceID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("deleted cache error=%v", err)
	}
	if _, err := repository.GetAnalysisInput(ctx, deviceID); err != nil {
		t.Fatalf("source must survive cache deletion: %v", err)
	}
}
