package identity

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"

	"golang.org/x/crypto/argon2"
)

const passwordHashVersion = "argon2id-v1"

var ErrPasswordCapacity = errors.New("password processing capacity exhausted")

// Argon2 uses 19 MiB per call. Database and SMTP waits never hold these slots.
var passwordSlots = make(chan struct{}, 4)

func derivePasswordKey(ctx context.Context, password string, salt []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case passwordSlots <- struct{}{}:
		defer func() { <-passwordSlots }()
	default:
		return nil, ErrPasswordCapacity
	}
	return argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, 32), nil
}

func hashPassword(ctx context.Context, password string) (string, error) {
	var salt [16]byte
	rand.Read(salt[:])
	key, err := derivePasswordKey(ctx, password, salt[:])
	if err != nil {
		return "", err
	}
	encoding := base64.RawStdEncoding
	return passwordHashVersion + "$" + encoding.EncodeToString(salt[:]) + "$" + encoding.EncodeToString(key), nil
}

func passwordMatches(ctx context.Context, password, stored string) (bool, error) {
	fields := strings.Split(stored, "$")
	if len(fields) != 3 || fields[0] != passwordHashVersion {
		return false, nil
	}
	encoding := base64.RawStdEncoding
	salt, saltErr := encoding.DecodeString(fields[1])
	key, keyErr := encoding.DecodeString(fields[2])
	if saltErr != nil || keyErr != nil || len(salt) != 16 || len(key) != 32 {
		return false, nil
	}
	actual, err := derivePasswordKey(ctx, password, salt)
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(actual, key) == 1, nil
}
