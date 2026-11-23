package accountutil

import (
	"crypto/rand"
	"crypto/sha512"
	"fmt"
	"log"

	"golang.org/x/crypto/pbkdf2"
)

// copied from https://github.com/marcobeierer/go-accountutils/ on 10.03.2025

// TODO use cryptoutils.RandomString instead of randomStringAsHex
// TODO RandomString uses all printable ASCII and is thus safer than a hex value.

func PBKDF2(password, salt string) string {
	// 210'000 iterations is OWASP recommendation from 2023
	bytes := pbkdf2.Key([]byte(password), []byte(salt), 250000, 64, sha512.New)
	return fmt.Sprintf("%x", bytes)
}

func PasswordHash(plaintextPassword, salt string) string {
	return PBKDF2(plaintextPassword, salt)
}

func RandomSalt() (string, bool) {
	// 128 bit or 32 hex chars is NIST recommendation from 2018
	salt, err := randomStringAsHex(32)
	if err != nil || salt == "" {
		return "", false
	}

	return salt, true
}

func randomStringAsHex(length int64) (string, error) {
	bytes := make([]byte, length)
	if _, err := rand.Read(bytes); err != nil {
		log.Println(err)
		return "", err
	}

	return fmt.Sprintf("%x", bytes), nil
}
