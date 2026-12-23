package engine

import (
	"encoding/base64"
	"testing"
)

// PostgreSQL refuses some of the forms of a UUID that Go reads.
func TestCursorNormalizesTheIdentifier(t *testing.T) {
	const id = "00000000-0000-0000-0000-000000000001"
	cursor := base64.RawURLEncoding.EncodeToString([]byte("2027-01-06T13:00:00Z urn:uuid:" + id))
	if _, got, err := decodeCursor(cursor); err != nil || got != id {
		t.Fatalf("id = %q, error = %v; want %q", got, err, id)
	}
}

func TestTriggerOutputHidesInternalTrace(t *testing.T) {
	event := map[string]any{"message_id": "id", TriggerTraceKey: "opaque"}
	output := triggerOutput(event)
	if len(output) != 1 || output["message_id"] != "id" || event[TriggerTraceKey] != "opaque" {
		t.Fatal("trace exposed or original event mutated")
	}
}
