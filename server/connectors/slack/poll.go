package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	slackapi "github.com/slack-go/slack"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
)

type channelSource struct{ access oauthflow.Access }

// Slack returns newest first. Keep After fixed until every older page has
// committed, then resume above the newest timestamp seen during the scan.
// All bounds use integer microseconds. A float can round two IDs together.
type historyCursor struct {
	Limit  int    `json:"limit,omitempty"`
	After  int64  `json:"after"`
	Before int64  `json:"before,omitempty"`
	Newest int64  `json:"newest,omitempty"`
	Page   string `json:"page,omitempty"`
}

func (s channelSource) poll(ctx context.Context, req hooks.PollRequest) (hooks.Page, error) {
	channel, _ := req.Parameters["channel"].(string)
	if !channelID.MatchString(channel) {
		return hooks.Page{}, permanent(engine.CodeInvalidValue, "Expected a Slack channel ID starting with C or G")
	}
	pos, err := readCursor(req)
	if err != nil {
		return hooks.Page{}, err
	}
	api, err := newClient(ctx, s.access, req.Owner)
	if err != nil {
		return hooks.Page{}, err
	}
	limit := pos.Limit
	if limit == 0 {
		limit = 15
	}
	params := &slackapi.GetConversationHistoryParameters{
		ChannelID: channel, Limit: limit, Oldest: slackTime(pos.After), Latest: slackTime(pos.Before), Cursor: pos.Page,
	}

	if err := s.reserveHistory(ctx, req.Tenant); err != nil {
		return hooks.Page{}, err
	}
	result, err := api.GetConversationHistoryContext(ctx, params)
	if err == nil {
		return pos.consume(req.Tenant, channel, result)
	}
	// Commit only the smaller page size. Preserve the exact scan
	// bounds across the quota wait, including a worker restart.
	if errors.Is(err, errResponseTooLarge) && limit > 1 {
		pos.Limit = limit / 2
		pos.Page = ""
		return pos.page(nil, true)
	}
	var refusal slackapi.SlackErrorResponse
	if pos.Page != "" && errors.As(err, &refusal) && refusal.Err == "invalid_cursor" {
		// Only empty pages need an opaque cursor. Restart at the last
		// timestamp boundary if Slack expired it while AREA was offline.
		pos.Page = ""
		return pos.page(nil, true)
	}
	// Even a rejected request consumes a slot. Retry the same page
	// through River after renewal without a false failed run.
	err = s.readError(ctx, req.Owner, api.transport.rejectedToken(), err)
	var failure *engine.NodeError
	if !errors.As(err, &failure) {
		return hooks.Page{}, err
	}
	if failure.Code == "rate_limited" {
		return hooks.Page{}, s.deferHistory(ctx, req.Tenant, failure.RetryAfter)
	}
	if failure.Code == oauthflow.CodeAccessRenewed {
		return hooks.Page{}, &hooks.PollDeferred{Delay: time.Minute}
	}
	return hooks.Page{}, err
}

func readCursor(req hooks.PollRequest) (historyCursor, error) {
	// conversations.history excludes both endpoints.
	start := req.Since.UnixMicro() - 1
	if start <= 0 || start > maxSlackMicros {
		return historyCursor{}, invalidPage()
	}
	if req.Cursor == "" {
		return historyCursor{After: start}, nil
	}
	var pos historyCursor
	if json.Unmarshal([]byte(req.Cursor), &pos) != nil || pos.Limit < 0 || pos.Limit > 15 || pos.After < start || pos.After > maxSlackMicros ||
		pos.Newest > maxSlackMicros || strings.TrimSpace(pos.Page) != pos.Page ||
		(pos.Before == 0 && pos.Newest != 0) || (pos.Before != 0 && (pos.Before <= pos.After || pos.Newest < pos.Before)) {
		return historyCursor{}, invalidPage()
	}
	return pos, nil
}

func (pos historyCursor) consume(tenant, channel string, result *slackapi.GetConversationHistoryResponse) (hooks.Page, error) {
	if result == nil || !result.Ok || result.Messages == nil {
		return hooks.Page{}, invalidPage()
	}
	var events []hooks.Occurrence
	var oldest int64
	for _, msg := range result.Messages {
		ts, ok := messageTime(msg.Timestamp)
		if !ok || msg.Type == "" || (msg.Channel != "" && msg.Channel != channel) {
			return hooks.Page{}, invalidPage()
		}
		if ts <= pos.After || (pos.Before != 0 && ts >= pos.Before) {
			continue
		}
		if oldest == 0 || ts < oldest {
			oldest = ts
		}
		pos.Newest = max(pos.Newest, ts)
		if !channelPost(msg) {
			continue
		}
		if strings.TrimSpace(msg.User) == "" {
			return hooks.Page{}, invalidPage()
		}
		payload, err := json.Marshal(map[string]string{
			"channel": channel, "message_id": msg.Timestamp, "user": msg.User, "text": msg.Text,
		})
		if err != nil {
			return hooks.Page{}, err
		}
		events = append(events, hooks.Occurrence{
			ExternalID: "slack:message:" + tenant + ":" + channel + ":" + msg.Timestamp,
			OccurredAt: time.UnixMicro(ts).UTC(), Payload: payload,
		})
	}

	next := result.ResponseMetaData.NextCursor
	if strings.TrimSpace(next) != next {
		return hooks.Page{}, invalidPage()
	}
	more := result.HasMore || next != ""
	switch {
	case !more:
		pos = historyCursor{After: max(pos.After, pos.Newest)}
	case oldest != 0:
		// Slack supports time pagination using the last message as latest.
		// This boundary survives restarts and expiring Slack cursors.
		pos.Before, pos.Page = oldest, ""
	case next != "" && next != pos.Page:
		pos.Page = next
	default:
		return hooks.Page{}, invalidPage()
	}
	return pos.page(events, more)
}

func (pos historyCursor) page(events []hooks.Occurrence, more bool) (hooks.Page, error) {
	raw, err := json.Marshal(pos)
	return hooks.Page{Occurrences: events, Next: string(raw), More: more}, err
}

func channelPost(msg slackapi.Message) bool {
	if msg.Type != "message" || msg.Hidden || msg.BotID != "" || msg.BotProfile != nil {
		return false
	}
	switch msg.SubType {
	case "", slackapi.MsgSubTypeMeMessage, slackapi.MsgSubTypeFileShare, slackapi.MsgSubTypeThreadBroadcast:
	default:
		return false
	}
	if msg.ThreadTimestamp != "" && msg.ThreadTimestamp != msg.Timestamp && msg.SubType != slackapi.MsgSubTypeThreadBroadcast {
		return false
	}
	for _, block := range msg.Blocks.BlockSet {
		if isNotification(block) {
			return false
		}
	}
	return true
}

// Slack timestamps are at most ten seconds digits and six fractional digits.
const maxSlackMicros = 9_999_999_999_999_999

var timestamp = regexp.MustCompile(`^[1-9][0-9]{0,9}\.[0-9]{6}$`)

func messageTime(ts string) (int64, bool) {
	if !timestamp.MatchString(ts) {
		return 0, false
	}
	micros, err := strconv.ParseInt(strings.Replace(ts, ".", "", 1), 10, 64)
	return micros, err == nil
}

func slackTime(micros int64) string {
	if micros == 0 {
		return ""
	}
	return fmt.Sprintf("%d.%06d", micros/1e6, micros%1e6)
}
