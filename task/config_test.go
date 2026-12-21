package task

import (
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"
)

func TestNormalizeConfig(t *testing.T) {
	got, err := normalizeConfig(Config{})
	if err != nil || got.Listen || got.ShutdownTimeout != 30*time.Second {
		t.Fatalf("normalizeConfig = %#v, %v", got, err)
	}
	want := 5 * time.Second
	got, err = normalizeConfig(Config{Listen: true, ShutdownTimeout: want})
	if err != nil || !got.Listen || got.ShutdownTimeout != want {
		t.Fatalf("normalized = %#v, %v", got, err)
	}
	if _, err := normalizeConfig(Config{ShutdownTimeout: -1}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("negative timeout error = %v", err)
	}
}
func TestSnapshotTask(t *testing.T) {
	payload, options, err := snapshotTask("send", nil, nil)
	if err != nil || string(payload) != "null" || options != (TaskOptions{}) {
		t.Fatalf("snapshot = %s %#v, %v", payload, options, err)
	}
	for _, attempts := range []int{0, 1, 32767} {
		for _, priority := range []int{0, 1, 4} {
			if _, _, err := snapshotTask("send", true, &TaskOptions{MaxAttempts: attempts, Priority: priority}); err != nil {
				t.Errorf("valid attempts=%d priority=%d: %v", attempts, priority, err)
			}
		}
	}
	raw := json.RawMessage(`{"x":1}`)
	opts := &TaskOptions{ScheduledAt: time.Now().Add(-time.Minute), MaxAttempts: 3, Priority: 2}
	copied, copiedOptions, err := snapshotTask(" Send ", raw, opts)
	if err != nil {
		t.Fatal(err)
	}
	raw[2] = 'z'
	opts.Priority = 4
	if string(copied) != `{"x":1}` || copiedOptions.Priority != 2 || copiedOptions.ScheduledAt != opts.ScheduledAt {
		t.Fatalf("snapshot changed: %s %#v", copied, copiedOptions)
	}
}
func TestSnapshotTaskRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		name, typ string
		payload   any
		opts      *TaskOptions
	}{
		{"empty type", "", nil, nil}, {"blank type", " \t", nil, nil}, {"func", "send", func() {}, nil}, {"nan", "send", math.NaN(), nil}, {"malformed raw json", "send", json.RawMessage(`{`), nil},
		{"negative attempts", "send", nil, &TaskOptions{MaxAttempts: -1}}, {"too many attempts", "send", nil, &TaskOptions{MaxAttempts: 32768}}, {"negative priority", "send", nil, &TaskOptions{Priority: -1}}, {"high priority", "send", nil, &TaskOptions{Priority: 5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := snapshotTask(tc.typ, tc.payload, tc.opts); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}
