package schedule

import (
	"fmt"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

var standardCronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

type cronAction struct {
	schedule cron.Schedule
	action   Action
}

func newCronAction(expression string, action Action) (ScheduledAction, error) {
	if isNilAction(action) {
		return nil, fmt.Errorf("schedule action is nil")
	}
	expression = strings.TrimSpace(expression)
	if strings.HasPrefix(expression, "TZ=") || strings.HasPrefix(expression, "CRON_TZ=") {
		return nil, fmt.Errorf("cron timezone prefixes are not supported; schedules use UTC")
	}
	if len(strings.Fields(expression)) != 5 {
		return nil, fmt.Errorf("cron expression must contain exactly five fields")
	}
	parsed, err := standardCronParser.Parse(expression)
	if err != nil {
		return nil, fmt.Errorf("invalid cron expression: %w", err)
	}
	return cronAction{schedule: parsed, action: action}, nil
}
func (a cronAction) Invoke() { a.action.Invoke() }
func (a cronAction) Next(after time.Time) *time.Time {
	next := a.schedule.Next(after.UTC()).UTC()
	if next.IsZero() {
		return nil
	}
	return &next
}
