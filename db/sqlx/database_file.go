package sqlx

import (
	"errors"
	"os"
)

// CreateDatabaseFileIfMissing creates a private file before SQLite can create one with
// broader permissions. Leave existing files and their operator-set permissions alone.
func CreateDatabaseFileIfMissing(path string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return file.Close()
}
