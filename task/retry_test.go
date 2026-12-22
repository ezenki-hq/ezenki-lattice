package task

import (
	"testing"
	"time"
)

func TestRetryDelaySequenceAndExhaustion(t *testing.T) {
	delays := []time.Duration{10 * time.Millisecond, 20 * time.Millisecond}
	for _, tc := range []struct {
		attempt int
		want    time.Duration
	}{{1, delays[0]}, {2, delays[1]}, {3, delays[1]}, {100, delays[1]}} {
		if got := retryDelay(tc.attempt, delays); got != tc.want {
			t.Errorf("retryDelay(%d) = %s, want %s", tc.attempt, got, tc.want)
		}
	}
	if got := retryDelay(1, nil); got != 30*time.Second {
		t.Fatalf("default retry delay = %s", got)
	}
}
