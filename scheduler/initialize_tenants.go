package scheduler

import (
	"time"
)

// initializeTenantsIdleInterval is the pause between passes when there are no tenants to
// initialize or none could be initialized. It also spaces out the retries of failing tenants.
const initializeTenantsIdleInterval = 15 * time.Second
