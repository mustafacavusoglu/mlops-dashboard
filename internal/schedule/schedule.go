// Package schedule parses the cron expressions of Argo CronWorkflows and KEDA
// cron triggers. They are written by anyone who can create those resources, so
// parsing must never take the dashboard down.
package schedule

import (
	"fmt"

	"github.com/robfig/cron/v3"
)

var parser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// Parse returns an error for every bad expression. robfig/cron v3.0.1 panics
// on a "TZ=..." or "CRON_TZ=..." prefix with nothing after it; that panic
// becomes an error here.
func Parse(spec string) (s cron.Schedule, err error) {
	defer func() {
		if recover() != nil {
			s, err = nil, fmt.Errorf("invalid cron expression")
		}
	}()
	return parser.Parse(spec)
}
