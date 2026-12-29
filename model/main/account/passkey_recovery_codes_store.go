package account

import (
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type PasskeyRecoveryCodesStore struct {
	mu      sync.Mutex
	entries map[string]PasskeyRecoveryCodes
}

func NewPasskeyRecoveryCodesStore() *PasskeyRecoveryCodesStore {
	return &PasskeyRecoveryCodesStore{
		entries: make(map[string]PasskeyRecoveryCodes),
	}
}

func (qq *PasskeyRecoveryCodesStore) Store(accountName string, codes []string) string {
	qq.mu.Lock()
	defer qq.mu.Unlock()

	qq.deleteExpiredLocked()

	token := "recovery-codes-" + uuid.NewString()
	qq.entries[token] = PasskeyRecoveryCodes{
		Text:        strings.Join(codes, "\n"),
		AccountName: accountName,
		expiresAt:   time.Now().Add(5 * time.Minute),
	}

	return token
}

func (qq *PasskeyRecoveryCodesStore) Consume(token string) (PasskeyRecoveryCodes, bool) {
	qq.mu.Lock()
	defer qq.mu.Unlock()

	qq.deleteExpiredLocked()

	normalizedToken := strings.TrimSpace(token)
	entry, ok := qq.entries[normalizedToken]
	delete(qq.entries, normalizedToken)
	return entry, ok
}

func (qq *PasskeyRecoveryCodesStore) deleteExpiredLocked() {
	now := time.Now()
	for token, entry := range qq.entries {
		if entry.expiresAt.Before(now) {
			delete(qq.entries, token)
		}
	}
}
