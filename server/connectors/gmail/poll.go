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
type gmailClient struct {
	service *gmailapi.Service
	trace   mailTrace
}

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
	// Pending is the durable inventory of a provider page. It allows each
	// message to be committed separately without re-reading a mutable page.
	Pending []string `json:"pending,omitempty"`
	// After is applied only once every staged message was accepted.
	After *cursor `json:"after,omitempty"`
}

type messageRef struct {
	ID string `json:"id"`
}

func (m mailbox) poll(ctx context.Context, req hooks.PollRequest) (hooks.Page, error) {
	service, err := newClient(ctx, m.access, req.Owner)
	if err != nil {
		return hooks.Page{}, err
	}
	return (gmailClient{service: service, trace: mailTrace{key: m.access.Key, owner: req.Owner}}).poll(ctx, req)
}

// readCursor preserves compatibility with previously stored cursor values.
func readCursor(raw string) (cursor, error) {
	var pos cursor
	if raw == "" {
		return pos, nil
	}
	if json.Unmarshal([]byte(raw), &pos) != nil {
		return cursor{}, errInvalidPage
	}
	if len(pos.Pending) != 0 {
		if pos.After == nil || pos.After.History == "" || pos.After.SyncedAt.IsZero() {
			return cursor{}, errInvalidPage
		}
	} else if pos.History == "" || pos.SyncedAt.IsZero() {
		return cursor{}, errInvalidPage
	}
	return pos, nil
}

func (c gmailClient) poll(ctx context.Context, req hooks.PollRequest) (hooks.Page, error) {
	pos, err := readCursor(req.Cursor)
	if err != nil {
		return hooks.Page{}, err
	}
	var next cursor
	var occurrences []hooks.Occurrence
	if len(pos.Pending) != 0 {
		next, occurrences, err = c.consumePending(ctx, pos, req.Since)
	} else {
		next, err = c.stageChanges(ctx, pos, req.Since)
	}
	if err != nil {
		return hooks.Page{}, err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return hooks.Page{}, err
	}
	return hooks.Page{Next: string(raw), More: next.Page != "" || len(next.Pending) != 0, Occurrences: occurrences}, nil
}

// consumePending prepares progress for one message; the hooks service commits it.
func (c gmailClient) consumePending(ctx context.Context, pos cursor, since time.Time) (cursor, []hooks.Occurrence, error) {
	event, err := c.message(ctx, pos.Pending[0], since)
	if err != nil {
		return cursor{}, nil, err
	}
	var occurrences []hooks.Occurrence
	if event != nil {
		occurrences = append(occurrences, *event)
	}
	pos.Pending = pos.Pending[1:]
	if len(pos.Pending) == 0 {
		pos = *pos.After
	}
	return pos, occurrences, nil
}

// stageChanges prepares a page inventory before the provider cursor advances.
func (c gmailClient) stageChanges(ctx context.Context, pos cursor, since time.Time) (cursor, error) {
	ids, updated, err := c.changes(ctx, pos, since)
	if err != nil {
		return cursor{}, err
	}
	var pending []string
	seen := map[string]bool{}
	for _, ref := range ids {
		if !seen[ref.ID] {
			seen[ref.ID] = true
			pending = append(pending, ref.ID)
		}
	}
	if len(pending) == 0 {
		return updated, nil
	}
	pos.Pending = pending
	pos.After = &updated
	return pos, nil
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
