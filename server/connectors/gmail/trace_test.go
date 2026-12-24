package gmail

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/eliottraguin/area/server/internal/engine"
)

func TestMailTraceStopsCyclesAcrossAccounts(t *testing.T) {
	alice := mailTrace{key: [32]byte{1}, owner: "alice"}
	bob := mailTrace{key: alice.key, owner: "bob"}
	// Simulate a delivered copy with INBOX only, including the case where
	// Gmail does not mark a self-addressed message as SENT.
	deliver := func(account mailTrace, trace string, wantEvent bool) string {
		t.Helper()
		client := testGmailClient(t, func(*http.Request) (*http.Response, error) {
			body := fmt.Sprintf(`{"id":"abc","internalDate":"10000","labelIds":["INBOX"],
				"payload":{"headers":[{"name":"X-AREA-Automated","value":"yes"},{"name":"x-area-trace","value":%q}]}}`, trace)
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		client.trace = account
		event, err := client.message(t.Context(), "abc", time.Time{})
		if err != nil || (event != nil) != wantEvent {
			t.Fatalf("delivery to %s: event=%v err=%v", account.owner, event != nil, err)
		}
		if event == nil {
			return ""
		}
		var fields map[string]string
		if err := json.Unmarshal(event.Payload, &fields); err != nil {
			t.Fatal(err)
		}
		return fields[engine.TriggerTraceKey]
	}
	first, err := alice.next("")
	if err != nil {
		t.Fatal(err)
	}
	deliver(alice, first, false)
	inherited := deliver(bob, first, true)
	if inherited != first {
		t.Fatal("missing trace on first delivery to Bob")
	}
	second, err := bob.next(inherited)
	if err != nil {
		t.Fatal(err)
	}
	deliver(alice, second, false)
	deliver(bob, second, false)
	prefix := "A"
	if first[0] == 'A' {
		prefix = "B"
	}
	if deliver(alice, "", true) != "" || deliver(alice, prefix+first[1:], true) != "" {
		t.Fatal("trusted a bare marker or invalid signature")
	}
}

func TestMailTraceHasBoundedLength(t *testing.T) {
	var trace string
	for i := 0; i <= maxHops; i++ {
		account := mailTrace{key: [32]byte{2}, owner: fmt.Sprint(i)}
		next, err := account.next(trace)
		if i < maxHops {
			if err != nil {
				t.Fatal(err)
			}
			trace = next
			continue
		}
		var failure *engine.NodeError
		if !errors.As(err, &failure) || failure.Code != "workflow_loop_detected" || !failure.Permanent {
			t.Fatalf("unbounded chain: %v", err)
		}
	}
}
