package slack

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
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
	req, err := normalizeMessageForm(req)
	if err != nil {
		return nil, err
	}
	response, err := t.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	t.captureToken(response)
	response.Body = &boundedBody{ReadCloser: response.Body, remaining: 1 << 20}
	return response, nil
}

func normalizeMessageForm(req *http.Request) (*http.Request, error) {
	// slack-go builds chat.postMessage as a form and includes its client token.
	// AREA supplies the owner's token in the Authorization header instead, so
	// remove the SDK's empty token field before handing the request to AREA.
	if req.URL.Path != "/api/chat.postMessage" || !strings.HasPrefix(req.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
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
	if err != nil || values.Get("token") != "" {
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
