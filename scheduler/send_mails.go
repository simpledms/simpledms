package scheduler

import (
	"time"
)

const (
	sendMailsInterval      = 15 * time.Second
	sendMailsErrorInterval = 1 * time.Minute
)
