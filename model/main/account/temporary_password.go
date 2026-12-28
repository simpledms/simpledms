package account

import (
	"net/http"

	gonanoid "github.com/matoous/go-nanoid"

	"github.com/simpledms/simpledms/util/accountutil"
	"github.com/simpledms/simpledms/util/e"
)

type TemporaryPassword struct {
	plaintext, salt, hash string
}

func NewTemporaryPassword() (*TemporaryPassword, error) {
	password, err := gonanoid.Generate("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz_", 16)
	if err != nil {
		return nil, e.NewHTTPErrorf(http.StatusInternalServerError, "Could not generate temporary password.")
	}
	return prepareTemporaryPassword(password)
}

func prepareTemporaryPassword(password string) (*TemporaryPassword, error) {
	salt, ok := accountutil.RandomSalt()
	if !ok {
		return nil, e.NewHTTPErrorf(http.StatusInternalServerError, "Could not generate salt.")
	}
	return &TemporaryPassword{plaintext: password, salt: salt, hash: accountutil.PasswordHash(password, salt)}, nil
}
