package ai_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	model "github.com/eliottraguin/area/server/internal/ai"
)

func TestDeterministic(t *testing.T) {
	long := strings.Repeat("é ", 4000)
	for _, task := range []string{"summarize", "draft_reply"} {
		r := model.Request{Task: task, Input: long}
		first, err := model.Deterministic{}.Generate(t.Context(), r)
		if err != nil || first == "" || !utf8.ValidString(first) || utf8.RuneCountInString(first) > 300 {
			t.Fatal(first, err)
		}
		if second, _ := (model.Deterministic{}).Generate(t.Context(), r); second != first {
			t.Fatal("not repeatable")
		}
	}
}
