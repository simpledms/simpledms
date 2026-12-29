package account

import "time"

// PasskeyRecoveryCodes are new backup codes that are shown once.
type PasskeyRecoveryCodes struct {
	Text        string
	AccountName string
	expiresAt   time.Time
}
