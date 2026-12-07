package scheduler

import (
	"time"

	"github.com/simpledms/simpledms/model/tenant/filesystem"
)

type contentHashBackfillSchedulerConfig struct {
	Enabled  bool
	Interval time.Duration
	Backfill filesystem.ContentHashBackfillConfig
}
