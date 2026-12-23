package github

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"slices"
	"strings"
)

const (
	marker    = "\n\n<!-- AREA-Trace:"
	endMarker = " -->"
	tagSize   = 16
	maxHops   = 16
)

// Base32 keeps "--" out of the HTML comment. Randomized tags keep private
// repository names and stable identifiers out of public issue bodies.
type issueTrace struct{ key [32]byte }

func (t issueTrace) tag(purpose string, data []byte) []byte {
	mac := hmac.New(sha256.New, t.key[:])
	mac.Write([]byte("area:github:v1:" + purpose + "\x00"))
	mac.Write(data)
	return mac.Sum(nil)[:tagSize]
}

func (t issueTrace) parse(value string) []byte {
	enc := base32.StdEncoding
	if value == "" || len(value) > enc.EncodedLen((maxHops+2)*tagSize) {
		return nil
	}
	raw, err := enc.DecodeString(value)
	if err != nil || len(raw) < 2*tagSize || len(raw)%tagSize != 0 {
		return nil
	}
	path, sig := raw[:len(raw)-tagSize], raw[len(raw)-tagSize:]
	if !hmac.Equal(sig, t.tag("path", path)) {
		return nil
	}
	return path
}

func (t issueTrace) encode(path []byte) string {
	return base32.StdEncoding.EncodeToString(append(path, t.tag("path", path)...))
}

func (t issueTrace) repository(path []byte, repo string) []byte {
	return t.tag("repo", append(slices.Clone(path[:tagSize]), strings.ToLower(repo)...))
}

func (t issueTrace) visited(path []byte, repo string) bool {
	tag := t.repository(path, repo)
	for other := range slices.Chunk(path[tagSize:], tagSize) {
		if hmac.Equal(tag, other) {
			return true
		}
	}
	return false
}

func (t issueTrace) outbound(value, repo, body string) (string, error) {
	path := t.parse(value)
	if path == nil {
		path = make([]byte, tagSize)
		rand.Read(path)
	}
	if t.visited(path, repo) || len(path) > maxHops*tagSize {
		return "", permanent("workflow_loop_detected", "GitHub issue creation stopped to prevent a workflow loop")
	}
	return body + marker + t.encode(path) + endMarker, nil
}

// Only strip a verified suffix. The current repository joins the path
// before the event is delivered, including for manually opened issues.
func (t issueTrace) inbound(repo, body string) (string, string, bool) {
	var path []byte
	if i := strings.LastIndex(body, marker); i >= 0 && strings.HasSuffix(body, endMarker) {
		path = t.parse(strings.TrimSuffix(body[i+len(marker):], endMarker))
		if path != nil {
			body = body[:i]
		}
	}
	if path == nil {
		path = make([]byte, tagSize)
		rand.Read(path)
	}
	if t.visited(path, repo) || len(path) > maxHops*tagSize {
		return "", "", false
	}
	return body, t.encode(append(path, t.repository(path, repo)...)), true
}
