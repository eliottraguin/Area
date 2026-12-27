package slack

import (
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

var errResponseTooLarge = errors.New("slack response too large")

// boundedTransport keeps a provider from making the SDK read an unbounded
// response. Truncation remains an uncertain outcome for a message write.
type boundedTransport struct {
	next      http.RoundTripper
	mu        sync.Mutex
	lastToken string
}

func (t *boundedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req, err := normalizeSlackForm(req)
	if err != nil {
		return nil, err
	}
	response, err := t.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	t.captureToken(response)
	if response.StatusCode == http.StatusTooManyRequests {
		normalizeRetryAfter(response)
	}
	response.Body = &boundedBody{ReadCloser: response.Body, remaining: 1 << 20}
	return response, nil
}

// slack-go multiplies the header by time.Second without checking for
// overflow. Pass zero for invalid delays so reads and writes report the
// same permanent error. Fall back to the polling interval if absent.
func normalizeRetryAfter(res *http.Response) {
	if res.Header == nil {
		res.Header = make(http.Header)
	}
	raw := res.Header.Get("Retry-After")
	if raw == "" {
		res.Header.Set("Retry-After", "60")
	} else if seconds, err := strconv.ParseUint(raw, 10, 64); err != nil || seconds > math.MaxInt64/uint64(time.Second) {
		res.Header.Set("Retry-After", "0")
	}
}

func normalizeSlackForm(req *http.Request) (*http.Request, error) {
	// slack-go includes its client token in both message and history forms.
	// AREA supplies the owner's token in the Authorization header instead, so
	// remove the SDK's empty token field before handing the request to AREA.
	if req.URL.Path != "/api/chat.postMessage" && req.URL.Path != "/api/conversations.history" {
		return req, nil
	}
	if !strings.HasPrefix(req.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		return req, nil
	}
	if req.Body == nil {
		return nil, errors.New("missing slack request body")
	}
	originalBody := req.Body
	defer func() { _ = originalBody.Close() }()
	body, err := io.ReadAll(io.LimitReader(req.Body, (1<<20)+1))
	if err != nil || len(body) > 1<<20 {
		return nil, errors.New("invalid slack request body")
	}
	values, err := url.ParseQuery(string(body))
	if err != nil || len(values["token"]) > 1 || values.Get("token") != "" {
		return nil, errors.New("invalid slack request token")
	}
	values.Del("token")
	encoded := values.Encode()
	req = req.Clone(req.Context())
	req.Body = io.NopCloser(strings.NewReader(encoded))
	req.ContentLength = int64(len(encoded))
	return req, nil
}

func (t *boundedTransport) captureToken(response *http.Response) {
	if response.Request != nil {
		token, ok := strings.CutPrefix(response.Request.Header.Get("Authorization"), "Bearer ")
		if ok {
			t.mu.Lock()
			t.lastToken = token
			t.mu.Unlock()
		}
	}
}

func (t *boundedTransport) rejectedToken() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lastToken
}

type boundedBody struct {
	io.ReadCloser
	remaining int64
}

func (b *boundedBody) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if b.remaining == 0 {
		var extra [1]byte
		n, err := b.ReadCloser.Read(extra[:])
		if n != 0 {
			return 0, errResponseTooLarge
		}
		return 0, err
	}
	if int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}
	n, err := b.ReadCloser.Read(p)
	b.remaining -= int64(n)
	return n, err
}
