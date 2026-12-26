package github

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	ghapi "github.com/google/go-github/v82/github"

	"github.com/eliottraguin/area/server/internal/engine"
)

func TestRepositoryPath(t *testing.T) {
	trace := issueTrace{[32]byte{8}}
	_, a, ok := trace.inbound("Team/A", "manual")
	if !ok {
		t.Fatal("manual issue skipped")
	}
	if _, err := trace.outbound(a, "team/a", ""); err == nil {
		t.Fatal("direct loop")
	}
	raw, err := trace.outbound(a, "team/b", "text")
	if err != nil || strings.Contains(raw, "Team/A") {
		t.Fatal("invalid outgoing marker")
	}
	body, b, ok := trace.inbound("team/b", raw)
	if !ok || body != "text" {
		t.Fatal("did not strip verified marker")
	}
	if _, err := trace.outbound(b, "team/a", ""); err == nil {
		t.Fatal("indirect loop")
	}
	if _, okPath, accepted := trace.inbound("team/a", raw); accepted || okPath != "" {
		t.Fatal("replayed marker")
	}
	for _, invalid := range []string{"fake", strings.Repeat("X", 1000), strings.TrimSuffix(strings.Split(raw, marker)[1], endMarker)[:20]} {
		forged := "text" + marker + invalid + endMarker
		if body, _, ok := trace.inbound("team/a", forged); !ok || body != forged {
			t.Fatal("forged marker trusted")
		}
	}
	if body, _, ok := (issueTrace{}).inbound("team/a", raw); !ok || body != raw {
		t.Fatal("foreign key trusted")
	}
	path := ""
	for i := range maxHops {
		_, path, ok = trace.inbound("org/"+strconv.Itoa(i), "x"+marker+path+endMarker)
		if !ok {
			t.Fatal(i)
		}
	}
	if _, err := trace.outbound(path, "team/end", ""); err == nil {
		t.Fatal("unbounded chain")
	}
}

func TestIssueTraceAcrossPolls(t *testing.T) {
	trace := issueTrace{[32]byte{8}}
	const text = "Report\n<!-- ordinary HTML comment -->"
	_, source, _ := trace.inbound("team/a", text)
	raw, err := trace.outbound(source, "team/b", text)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name                         string
		reader                       issueTrace
		input, wantBody, destination string
		block                        bool
	}{
		{"ordinary HTML", trace, raw, text, "team/a", true},
		{"edited before marker", trace, "edited " + raw, "edited " + text, "team/a", true},
		{"marker removed", trace, text, text, "team/a", false},
		{"automation appended text", trace, raw + " updated", raw + " updated", "team/a", false},
		{"source renamed", trace, raw, text, "team/renamed", false},
		{"key rotated", issueTrace{[32]byte{9}}, raw, raw, "team/a", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			issue := &ghapi.Issue{ID: new(int64(7)), Number: new(7), Title: new("Report"), Body: &tc.input,
				HTMLURL: new("https://github.com/team/b/issues/7"), CreatedAt: &ghapi.Timestamp{Time: time.Now()}}
			events, err := tc.reader.occurrences("team/b", time.Time{}, []*ghapi.Issue{issue})
			if err != nil || len(events) != 1 {
				t.Fatal(len(events), err)
			}
			var data struct {
				Body  string `json:"body"`
				Trace string `json:"_area_trace"`
			}
			if err := json.Unmarshal(events[0].Payload, &data); err != nil || data.Body != tc.wantBody || data.Trace == "" {
				t.Fatal("unexpected issue body or trace", err)
			}
			_, err = tc.reader.outbound(data.Trace, tc.destination, data.Body)
			if tc.block {
				var failure *engine.NodeError
				if !errors.As(err, &failure) || failure.Code != "workflow_loop_detected" {
					t.Fatal("missing loop error", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			// Even when prior history is lost, the current repository is protected.
			if _, err := tc.reader.outbound(data.Trace, "team/b", data.Body); err == nil {
				t.Fatal("direct loop allowed")
			}
		})
	}
}
