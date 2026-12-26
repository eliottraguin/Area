// Package numeric converts workflow numbers without rounding JSON integers.
package numeric

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// Integer returns the exact value when it is an integer representable by int.
// JSON decimal and exponent forms are interpreted exactly, without float64.
func Integer(value any) (int, bool) {
	switch n := value.(type) {
	case int:
		return n, true
	case int64:
		v := int(n)
		return v, int64(v) == n
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n {
			return 0, false
		}
		v, err := strconv.ParseInt(strconv.FormatFloat(n, 'f', 0, 64), 10, strconv.IntSize)
		return int(v), err == nil
	case json.Number:
		return decimalInteger(n.String())
	}
	return 0, false
}

func decimalInteger(s string) (int, bool) {
	// Validate JSON number syntax before interpreting its coefficient and exponent.
	if len(s) == 0 || (s[0] != '-' && (s[0] < '0' || s[0] > '9')) || !json.Valid([]byte(s)) {
		return 0, false
	}
	negative := strings.HasPrefix(s, "-")
	if negative {
		s = s[1:]
	}
	coefficient, expText, hasExp := strings.Cut(strings.ToLower(s), "e")
	integer, fractional, _ := strings.Cut(coefficient, ".")
	digits := strings.TrimLeft(integer+fractional, "0")
	if digits == "" {
		return 0, true
	}
	exponent := int64(0)
	if hasExp {
		var err error
		exponent, err = strconv.ParseInt(expText, 10, 64)
		if err != nil {
			return 0, false
		}
	}
	// Bounds also prevent overflow in the scale calculation and allocation.
	if exponent > int64(len(fractional)+strconv.IntSize) || exponent < -int64(len(digits)) {
		return 0, false
	}
	scale := exponent - int64(len(fractional))
	if scale < 0 {
		removed := -scale
		if removed > int64(len(digits)) || strings.Trim(digits[len(digits)-int(removed):], "0") != "" {
			return 0, false
		}
		digits = digits[:len(digits)-int(removed)]
	} else {
		if int64(len(digits))+scale > 19 {
			return 0, false
		}
		digits += strings.Repeat("0", int(scale))
	}
	if negative {
		digits = "-" + digits
	}
	result, err := strconv.ParseInt(digits, 10, strconv.IntSize)
	return int(result), err == nil
}
