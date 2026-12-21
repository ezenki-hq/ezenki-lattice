package schedule

import (
	"testing"
	"time"
)

func TestCronValidation(t *testing.T) {
	valid := []string{"*/5 * * * *", "0 9 * * MON-FRI", "1,2 3-4 * * *", "  0 9 * * *  "}
	for _, expression := range valid {
		if _, err := newCronAction(expression, actionFunc(func() {})); err != nil {
			t.Errorf("rejected %q: %v", expression, err)
		}
	}
	invalid := []string{"", "   ", "* * * *", "* * * * * *", "0 0 0 * * *", "0 0 1 1 * 2026", "60 * * * *", "*/0 * * * *", "@daily", "@every 1m", "TZ=UTC 0 9 * * *", "CRON_TZ=America/New_York 0 9 * * *", "TZ=", "CRON_TZ="}
	for _, expression := range invalid {
		if _, err := newCronAction(expression, actionFunc(func() {})); err == nil {
			t.Errorf("accepted %q", expression)
		}
	}
}

func TestCronNextUTC(t *testing.T) {
	action, err := newCronAction("0 9 * * *", actionFunc(func() {}))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name        string
		after, want time.Time
	}{
		{"before", time.Date(2026, 12, 21, 8, 59, 30, 0, time.UTC), time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)},
		{"exact", time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC), time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)},
		{"non UTC", time.Date(2026, 12, 21, 9, 0, 0, 0, time.FixedZone("x", 3600)), time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)},
		{"missed", time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC), time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := action.Next(tt.after)
			if got == nil || !got.Equal(tt.want) || got.Location() != time.UTC {
				t.Fatalf("Next = %v, want %v UTC", got, tt.want)
			}
		})
	}
}

func TestCronNoOccurrence(t *testing.T) {
	action, err := newCronAction("0 0 31 2 *", actionFunc(func() {}))
	if err != nil {
		t.Fatal(err)
	}
	if got := action.Next(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); got != nil {
		t.Fatalf("Next = %v, want nil", got)
	}
}
