package slack

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	slackapi "github.com/slack-go/slack"

	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
)

func history(messages ...slackapi.Msg) *slackapi.GetConversationHistoryResponse {
	r := &slackapi.GetConversationHistoryResponse{Messages: []slackapi.Message{}}
	r.Ok = true
	for _, msg := range messages {
		r.Messages = append(r.Messages, slackapi.Message{Msg: msg})
	}
	return r
}

func postAt(ts string) slackapi.Msg {
	return slackapi.Msg{Type: "message", Timestamp: ts, User: "U1", Text: "A report 🐛 {{ not.a_template }}"}
}

func TestChannelHistoryAcrossPages(t *testing.T) {
	req := hooks.PollRequest{Since: time.UnixMicro(1730000000000001)}
	start, err := readCursor(req)
	if err != nil || slackTime(start.After) != "1730000000.000000" || slackTime(start.Before) != "" {
		t.Fatal(start, err)
	}
	first := postAt("1730000000.000003")
	ack := postAt("1730000000.000002")
	ack.Blocks.BlockSet = notificationBlocks(ack.Text)
	r := history(first, ack)
	r.HasMore = true
	r.ResponseMetaData.NextCursor = "temporary"
	page, err := start.consume("T1", "C1", r)
	if err != nil || !page.More || len(page.Occurrences) != 1 || strings.Contains(page.Next, "temporary") {
		t.Fatal(page, err)
	}
	event := page.Occurrences[0]
	if event.ExternalID != "slack:message:T1:C1:"+first.Timestamp || event.OccurredAt.UnixMicro() != 1730000000000003 {
		t.Fatal("wrong Slack event identity or time")
	}
	var fields map[string]string
	want := map[string]string{"channel": "C1", "user": "U1", "text": first.Text, "message_id": first.Timestamp}
	if json.Unmarshal(event.Payload, &fields) != nil || !reflect.DeepEqual(fields, want) {
		t.Fatal(fields)
	}
	req.Cursor = page.Next
	continued, err := readCursor(req)
	if err != nil || continued.After != start.After || slackTime(continued.Before) != ack.Timestamp {
		t.Fatal(continued, err)
	}

	// Replay the boundary and include a post from before activation.
	earliest := postAt("1730000000.000001")
	page, err = continued.consume("T1", "C1", history(first, earliest, postAt("1730000000.000000")))
	if err != nil || page.More || len(page.Occurrences) != 1 || !page.Occurrences[0].OccurredAt.Equal(req.Since) {
		t.Fatal(page, err)
	}
	req.Cursor = page.Next
	done, err := readCursor(req)
	if err != nil || slackTime(done.After) != first.Timestamp || done.Before != 0 || done.Newest != 0 {
		t.Fatal(done, err)
	}
	// A message arriving during pagination belongs to the next scan.
	last := postAt("1730000000.000004")
	page, err = done.consume("T1", "C1", history(last, first))
	if err != nil || len(page.Occurrences) != 1 || !strings.HasSuffix(page.Occurrences[0].ExternalID, last.Timestamp) {
		t.Fatal(page, err)
	}
}

func TestChannelPostSelection(t *testing.T) {
	for _, tc := range []struct {
		name   string
		modify func(*slackapi.Msg)
		want   bool
	}{
		{"manual post from connected user", func(m *slackapi.Msg) { m.Text = notificationPrefix }, true},
		{"notification with changed text", func(m *slackapi.Msg) { m.Blocks.BlockSet = notificationBlocks("old text") }, false},
		{"ordinary block", func(m *slackapi.Msg) { m.Blocks.BlockSet = []slackapi.Block{slackapi.NewDividerBlock()} }, true},
		{"unrelated block with a similar name", func(m *slackapi.Msg) {
			m.Blocks.BlockSet = []slackapi.Block{&slackapi.SectionBlock{BlockID: notificationPrefix + "summary"}}
		}, true},
		{"file", func(m *slackapi.Msg) { m.SubType = "file_share"; m.Text = "" }, true},
		{"me", func(m *slackapi.Msg) { m.SubType = "me_message" }, true},
		{"thread parent", func(m *slackapi.Msg) { m.ThreadTimestamp = m.Timestamp }, true},
		{"private thread reply", func(m *slackapi.Msg) { m.ThreadTimestamp = "10.000000" }, false},
		{"broadcast reply", func(m *slackapi.Msg) { m.ThreadTimestamp = "10.000000"; m.SubType = "thread_broadcast" }, true},
		{"hidden", func(m *slackapi.Msg) { m.Hidden = true }, false},
		{"edit event", func(m *slackapi.Msg) { m.SubType = "message_changed" }, false},
		{"deletion", func(m *slackapi.Msg) { m.SubType = "message_deleted" }, false},
		{"system", func(m *slackapi.Msg) { m.SubType = "channel_join" }, false},
		{"bot", func(m *slackapi.Msg) { m.BotID = "B1" }, false},
		{"bot profile", func(m *slackapi.Msg) { m.BotProfile = &slackapi.BotProfile{} }, false},
		{"bot subtype", func(m *slackapi.Msg) { m.SubType = "bot_message" }, false},
		{"not a message", func(m *slackapi.Msg) { m.Type = "reaction_added" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := postAt("11.000001")
			tc.modify(&m)
			page, err := (historyCursor{After: 1}).consume("T1", "G1", history(m))
			if err != nil || (len(page.Occurrences) == 1) != tc.want || page.Next != `{"after":11000001}` {
				t.Fatal(page, err)
			}
		})
	}
}

func TestHistoryCursorAndResponseErrors(t *testing.T) {
	s := channelSource{}
	_, err := s.poll(t.Context(), hooks.PollRequest{Parameters: map[string]any{"channel": "C123"}, Since: time.Unix(1, 0), Cursor: "broken"})
	checkSlackFailure(t, err, "invalid_slack_page", false)
	for _, channel := range []any{nil, 5, "", "C", "D123", "#reports", "C1\n", "C1&token=x"} {
		_, err := s.poll(t.Context(), hooks.PollRequest{Parameters: map[string]any{"channel": channel}})
		checkSlackFailure(t, err, engine.CodeInvalidValue, true)
	}
	if _, err := readCursor(hooks.PollRequest{}); err == nil {
		t.Fatal("accepted a missing activation boundary")
	}
	for _, raw := range []string{
		"{", "null", "{}", `{"after":-1}`, `{"after":1}`, `{"after":12,"newest":13}`,
		`{"after":12,"before":11,"newest":13}`, `{"after":12,"before":13}`,
		`{"after":10000000000000000}`, `{"after":12,"before":13,"newest":10000000000000000}`,
		`{"after":12,"page":" "}`,
	} {
		_, err := readCursor(hooks.PollRequest{Since: time.UnixMicro(10), Cursor: raw})
		checkSlackFailure(t, err, "invalid_slack_page", false)
	}
	pos := historyCursor{After: 1}
	badChannel := postAt("12.000001")
	badChannel.Channel = "C2"
	missing := postAt("12.000002")
	missing.User = ""
	untyped := postAt("12.000003")
	untyped.Type = ""
	stuck := history()
	stuck.HasMore = true
	blank := history()
	blank.ResponseMetaData.NextCursor = " "
	for _, r := range []*slackapi.GetConversationHistoryResponse{nil, {}, history(badChannel), history(missing), history(untyped), stuck, blank} {
		_, err := pos.consume("T1", "C1", r)
		checkSlackFailure(t, err, "invalid_slack_page", false)
	}
	for _, bad := range []string{"", "0", "1.1", "1.0000000", "-1.000000", "123.00000x", "123456789012345678.000001"} {
		page, err := pos.consume("T1", "C1", history(postAt("11.000001"), postAt(bad)))
		checkSlackFailure(t, err, "invalid_slack_page", false)
		if page.Next != "" || len(page.Occurrences) != 0 {
			t.Fatal("partial page accepted")
		}
	}
}

func TestEmptyHistoryContinuation(t *testing.T) {
	pos := historyCursor{After: 1}
	empty := history()
	page, err := pos.consume("T", "C1", empty)
	if err != nil || page.More || page.Next != `{"after":1}` {
		t.Fatal(page, err)
	}
	empty.ResponseMetaData.NextCursor = "next"
	page, err = pos.consume("T", "C1", empty)
	if err != nil || !page.More || page.Next != `{"after":1,"page":"next"}` {
		t.Fatal(page, err)
	}
	pos.Page = "next"
	_, err = pos.consume("T", "C1", empty)
	checkSlackFailure(t, err, "invalid_slack_page", false)
}

func checkSlackFailure(t *testing.T, err error, code string, permanent bool) time.Duration {
	t.Helper()
	var failure *engine.NodeError
	if !errors.As(err, &failure) || failure.Code != code || failure.Permanent != permanent || strings.Contains(err.Error(), "private-data") {
		t.Fatalf("got %v, want %s permanent=%v", err, code, permanent)
	}
	return failure.RetryAfter
}
