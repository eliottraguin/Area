package numeric

import (
	"encoding/json"
	"math"
	"testing"
)

func TestInteger(t *testing.T) {
	for _, tc := range []struct {
		value any
		want  int
		ok    bool
	}{
		{json.Number("42"), 42, true}, {json.Number("42.0"), 42, true}, {json.Number("4.2e1"), 42, true}, {json.Number("4200e-2"), 42, true},
		{json.Number("9007199254740993"), 9007199254740993, true}, {json.Number("1.0000000000000001"), 0, false},
		{json.Number("9223372036854775807"), math.MaxInt, true}, {json.Number("-9223372036854775808"), math.MinInt, true},
		{json.Number("9223372036854775808"), 0, false}, {json.Number("1e999999999999999999"), 0, false},
		{json.Number("1e-999999999999999999"), 0, false}, {json.Number("0e999999999999999999999"), 0, true},
		{json.Number("1.2"), 0, false}, {json.Number("01"), 0, false}, {json.Number("NaN"), 0, false},
		{42.0, 42, true}, {1.5, 0, false}, {math.Inf(1), 0, false}, {math.NaN(), 0, false}, {"42", 0, false},
	} {
		got, ok := Integer(tc.value)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("Integer(%v) = %d, %v; want %d, %v", tc.value, got, ok, tc.want, tc.ok)
		}
	}
}
