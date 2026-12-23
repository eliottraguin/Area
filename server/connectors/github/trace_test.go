package github

import (
	"strconv"
	"strings"
	"testing"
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
