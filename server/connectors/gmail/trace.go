package gmail

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"slices"

	"github.com/eliottraguin/area/server/internal/engine"
)

const (
	automationHeader = "X-AREA-Automated"
	traceHeader      = "X-AREA-Trace"
	maxHops          = 16
	tagSize          = 16
)

// A random seed, one opaque tag per sending account and a signature. The seed
// prevents linking an account across chains. Never put user IDs in headers.
type mailTrace struct {
	key   [32]byte
	owner string
}

func (t mailTrace) tag(purpose string, data []byte) []byte {
	mac := hmac.New(sha256.New, t.key[:])
	mac.Write([]byte("area:gmail:v1:" + purpose + "\x00"))
	mac.Write(data)
	return mac.Sum(nil)[:tagSize]
}

func (t mailTrace) account(seed []byte) []byte {
	return t.tag("owner", append(slices.Clone(seed), t.owner...))
}

// An untrusted sender cannot suppress the trigger with a bare automation header.
func (t mailTrace) parse(value string) []byte {
	if value == "" || len(value) > base64.RawURLEncoding.EncodedLen((maxHops+2)*tagSize) {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(raw) < 3*tagSize || len(raw)%tagSize != 0 {
		return nil
	}
	path, signature := raw[:len(raw)-tagSize], raw[len(raw)-tagSize:]
	if !hmac.Equal(signature, t.tag("path", path)) {
		return nil
	}
	return path
}

func (t mailTrace) visited(path []byte) bool {
	account := t.account(path[:tagSize])
	for tag := range slices.Chunk(path[tagSize:], tagSize) {
		if hmac.Equal(account, tag) {
			return true
		}
	}
	return false
}

func (t mailTrace) next(value string) (string, error) {
	path := t.parse(value)
	if path == nil {
		path = make([]byte, tagSize)
		rand.Read(path)
	} else if t.visited(path) || len(path) >= (maxHops+1)*tagSize {
		return "", &engine.NodeError{Code: "workflow_loop_detected", Message: "Gmail automation stopped to prevent a mail loop", Permanent: true}
	}
	path = append(path, t.account(path[:tagSize])...)
	return base64.RawURLEncoding.EncodeToString(append(path, t.tag("path", path)...)), nil
}
