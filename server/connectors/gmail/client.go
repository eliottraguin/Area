package gmail

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	gmailapi "google.golang.org/api/gmail/v1"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
)

const APIHost = "gmail.googleapis.com"

var errResponseTooLarge = errors.New("gmail response too large")

type providerError struct{ message string }

func (e providerError) Error() string         { return e.message }
func (e providerError) SafePollError() string { return e.message }

func newClient(ctx context.Context, access oauthflow.Access, owner string) (*gmailapi.Service, error) {
	client, err := oauthflow.NewHTTPClient(ctx, access, owner)
	if err != nil {
		return nil, err
	}
	client.Transport = boundedTransport{send: client.Transport.RoundTrip}
	client.Timeout = 10 * time.Second
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return gmailapi.NewService(ctx, option.WithHTTPClient(client), option.WithLogger(logger))
}

type boundedTransport struct {
	send func(*http.Request) (*http.Response, error)
}

func (t boundedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := t.send(req.Clone(req.Context()))
	if err != nil {
		return nil, err
	}
	res.Body = &limitedBody{ReadCloser: res.Body, remaining: 8 << 20}
	return res, nil
}

type limitedBody struct {
	io.ReadCloser
	remaining int64
}

func (b *limitedBody) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if b.remaining <= 0 {
		var extra [1]byte
		n, err := b.ReadCloser.Read(extra[:])
		if n > 0 {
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
func providerFailure(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, errResponseTooLarge) {
		return errResponseTooLarge
	}
	var googleErr *googleapi.Error
	if !errors.As(err, &googleErr) {
		return err
	}
	switch googleErr.Code {
	case http.StatusNotFound:
		return errNotFound
	case http.StatusBadRequest:
		return errInvalidPage
	case http.StatusForbidden:
		for _, item := range googleErr.Errors {
			switch item.Reason {
			case "accessNotConfigured", "insufficientPermissions", "dailyLimitExceeded", "rateLimitExceeded", "userRateLimitExceeded", "forbidden":
				return providerError{fmt.Sprintf("gmail request failed with HTTP 403 (%s)", item.Reason)}
			}
		}
	}
	return providerError{fmt.Sprintf("gmail request failed with HTTP %d", googleErr.Code)}
}
