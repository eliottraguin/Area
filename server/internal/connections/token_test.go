package connections

import (
	"crypto/aes"
	"crypto/cipher"
	"testing"
)

func TestDecryptToken(t *testing.T) {
	key := [32]byte{3}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, gcm.NonceSize())
	seal := func(plain string) []byte {
		data := append([]byte{tokenFormatVersion}, nonce...)
		return gcm.Seal(data, nonce, []byte(plain), []byte("user:gmail"))
	}
	valid := seal(`{"access_token":"access","refresh_token":"refresh"}`)
	token, err := DecryptToken(key, "user", "gmail", valid)
	if err != nil || token.AccessToken != "access" || token.RefreshToken != "refresh" {
		t.Fatalf("valid grant could not be decrypted: %v", err)
	}
	tampered := append([]byte(nil), valid...)
	tampered[len(tampered)-1] ^= 1
	wrongVersion := append([]byte(nil), valid...)
	wrongVersion[0]++
	cases := []struct {
		name       string
		key        [32]byte
		user       string
		service    string
		ciphertext []byte
	}{
		{"empty", key, "user", "gmail", nil},
		{"truncated", key, "user", "gmail", valid[:10]},
		{"version", key, "user", "gmail", wrongVersion},
		{"tampered", key, "user", "gmail", tampered},
		{"wrong key", [32]byte{4}, "user", "gmail", valid},
		{"wrong user", key, "other", "gmail", valid},
		{"wrong service", key, "user", "other", valid},
		{"invalid JSON", key, "user", "gmail", seal("{")},
		{"missing access token", key, "user", "gmail", seal(`{"refresh_token":"refresh"}`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DecryptToken(tc.key, tc.user, tc.service, tc.ciphertext); err == nil {
				t.Fatal("expected decryption to fail")
			}
		})
	}
}
