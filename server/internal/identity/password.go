package identity

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"strings"

	"golang.org/x/crypto/argon2"
)

const passwordHashVersion = "argon2id-v1"

func derivePasswordKey(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, 32)
}

func hashPassword(password string) string {
	var salt [16]byte
	rand.Read(salt[:])
	encoding := base64.RawStdEncoding
	return passwordHashVersion + "$" + encoding.EncodeToString(salt[:]) + "$" +
		encoding.EncodeToString(derivePasswordKey(password, salt[:]))
}

func passwordMatches(password, stored string) bool {
	fields := strings.Split(stored, "$")
	if len(fields) != 3 || fields[0] != passwordHashVersion {
		return false
	}
	encoding := base64.RawStdEncoding
	salt, saltErr := encoding.DecodeString(fields[1])
	key, keyErr := encoding.DecodeString(fields[2])
	if saltErr != nil || keyErr != nil || len(salt) != 16 || len(key) != 32 {
		return false
	}
	return subtle.ConstantTimeCompare(derivePasswordKey(password, salt), key) == 1
}
