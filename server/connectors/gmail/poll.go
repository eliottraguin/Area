package gmail

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	gmailapi "google.golang.org/api/gmail/v1"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/hooks"
)

type mailbox struct{ access oauthflow.Access }
type gmailClient struct{ service *gmailapi.Service }

var (
	errNotFound        = errors.New("gmail resource unavailable")
	errInvalidPage     = errors.New("invalid gmail page")
	errInvalidResponse = errors.New("invalid gmail response")
)

// A scan starts at activation or the last successful sync if history expired.
// Capture history BEFORE listing messages so arrivals during a scan are
// covered by the next incremental poll. Overlapping messages are deduplicated.
type cursor struct {
	History  string     `json:"history"`
	SyncedAt time.Time  `json:"synced_at"`
	Page     string     `json:"page,omitempty"`
	ScanFrom *time.Time `json:"scan_from,omitempty"`
}

type messageRef struct {
	ID string `json:"id"`
}

func (m mailbox) poll(ctx context.Context, req hooks.PollRequest) (hooks.Page, error) {
	service, err := newClient(ctx, m.access, req.Owner)
	if err != nil {
		return hooks.Page{}, err
	}
	return (gmailClient{service: service}).poll(ctx, req)
}

func (c gmailClient) poll(ctx context.Context, req hooks.PollRequest) (hooks.Page, error) {
	var pos cursor
	if req.Cursor != "" && (json.Unmarshal([]byte(req.Cursor), &pos) != nil || pos.History == "" || pos.SyncedAt.IsZero()) {
		return hooks.Page{}, errInvalidPage
	}
	ids, next, err := c.changes(ctx, pos, req.Since)
	if err != nil {
		return hooks.Page{}, err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return hooks.Page{}, err
	}
	page := hooks.Page{Next: string(raw), More: next.Page != ""}
	seen := map[string]bool{}
	for _, ref := range ids {
		if seen[ref.ID] {
			continue
		}
		seen[ref.ID] = true
		event, err := c.message(ctx, ref.ID, req.Since)
		if err != nil {
			return hooks.Page{}, err
		}
		if event != nil {
			page.Occurrences = append(page.Occurrences, *event)
		}
	}
	return page, nil
}

func (c gmailClient) changes(ctx context.Context, pos cursor, since time.Time) ([]messageRef, cursor, error) {
	if pos.History == "" {
		return c.startScan(ctx, since)
	}
	if pos.ScanFrom != nil {
		ids, next, err := c.scan(ctx, pos)
		if errors.Is(err, errInvalidPage) {
			return c.startScan(ctx, *pos.ScanFrom)
		}
		return ids, next, err
	}

	historyID, err := strconv.ParseUint(pos.History, 10, 64)
	if err != nil {
		return nil, pos, errInvalidPage
	}
	started := time.Now().UTC()
	result, err := c.service.Users.History.List("me").StartHistoryId(historyID).HistoryTypes("messageAdded").LabelId("INBOX").MaxResults(10).PageToken(pos.Page).Context(ctx).Do()
	err = providerFailure(err)
	if errors.Is(err, errNotFound) || (pos.Page != "" && errors.Is(err, errInvalidPage)) {
		// Overlap the last sync to account for mail delivery delay.
		if overlap := pos.SyncedAt.Add(-time.Minute); overlap.After(since) {
			since = overlap
		}
		return c.startScan(ctx, since)
	}
	if err != nil {
		return nil, pos, err
	}
	var ids []messageRef
	for _, entry := range result.History {
		for _, add := range entry.MessagesAdded {
			if add.Message != nil {
				ids = append(ids, messageRef{ID: add.Message.Id})
			}
		}
	}
	pos.Page = result.NextPageToken
	if pos.Page == "" {
		if result.HistoryId == 0 {
			return nil, pos, errInvalidResponse
		}
		pos.History = strconv.FormatUint(result.HistoryId, 10)
		pos.SyncedAt = started
	}
	return ids, pos, nil
}

func (c gmailClient) startScan(ctx context.Context, since time.Time) ([]messageRef, cursor, error) {
	pos := cursor{SyncedAt: time.Now().UTC(), ScanFrom: &since}
	profile, err := c.service.Users.GetProfile("me").Fields("historyId").Context(ctx).Do()
	if err != nil {
		return nil, pos, providerFailure(err)
	}
	if profile.HistoryId == 0 {
		return nil, pos, errInvalidResponse
	}
	pos.History = strconv.FormatUint(profile.HistoryId, 10)
	return c.scan(ctx, pos)
}

func (c gmailClient) scan(ctx context.Context, pos cursor) ([]messageRef, cursor, error) {
	result, err := c.service.Users.Messages.List("me").MaxResults(10).PageToken(pos.Page).Q("after:" + strconv.FormatInt(pos.ScanFrom.Unix()-1, 10)).LabelIds("INBOX").Context(ctx).Do()
	if err != nil {
		return nil, pos, providerFailure(err)
	}
	pos.Page = result.NextPageToken
	if pos.Page == "" {
		pos.ScanFrom = nil
	}
	var ids []messageRef
	for _, m := range result.Messages {
		ids = append(ids, messageRef{ID: m.Id})
	}
	return ids, pos, nil
}
