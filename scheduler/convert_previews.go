package scheduler

import (
	"time"
)

const (
	previewSchedulerInterval = 5 * time.Second
	previewClaimTimeout      = 15 * time.Minute
	previewBatchSize         = 1
)

func previewRetryDelay(retryCount int) time.Duration {
	switch retryCount {
	case 1:
		return time.Minute
	case 2:
		return 5 * time.Minute
	default:
		return 15 * time.Minute
	}
}
