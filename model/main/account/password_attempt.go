package account

import "time"

// PasswordAttempt contains only the two derived values. Check them against the current
// account in the same transaction that issues the session.
type PasswordAttempt struct {
	regular, temporary string
	startedAt          time.Time
}
