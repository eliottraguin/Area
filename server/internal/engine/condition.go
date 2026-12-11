package engine

import (
	"math/big"
	"regexp"
	"strings"
)

// evaluate compares the two texts of a condition. Comparisons are exact,
// except contains_word, which ignores the case. greater_than and less_than
// compare numbers and fail on anything else.
func evaluate(operator, left, right string) (bool, *NodeError) {
	switch operator {
	case "equals":
		return left == right, nil
	case "not_equals":
		return left != right, nil
	case "contains":
		return strings.Contains(left, right), nil
	case "contains_word":
		return containsWord(left, right), nil
	case "greater_than", "less_than":
		a, okA := parseNumber(left)
		b, okB := parseNumber(right)
		if !okA || !okB {
			return false, &NodeError{Code: CodeInvalidValue, Message: "The condition compares numbers, and a side is not one", Permanent: true}
		}
		if operator == "greater_than" {
			return a.Cmp(b) > 0, nil
		}
		return a.Cmp(b) < 0, nil
	}
	return false, &NodeError{Code: CodeInvalidValue, Message: "Unknown condition operator", Permanent: true}
}

// containsWord reports whether word appears in text with no letter, digit or
// underscore right before or after it: "Bug" matches "bug", "debug" does not.
func containsWord(text, word string) bool {
	word = strings.TrimSpace(word)
	if word == "" {
		return false
	}
	const boundary = `[^\p{L}\p{M}\p{N}_]`
	pattern := `(?i)(?:^|` + boundary + `)` + regexp.QuoteMeta(word) + `(?:$|` + boundary + `)`
	matched, err := regexp.MatchString(pattern, text)
	return err == nil && matched
}

// parseNumber reads a number without rounding it: large identifiers and long
// decimals compare exactly.
func parseNumber(text string) (*big.Rat, bool) {
	text = strings.TrimSpace(text)
	// ParseFloat says what a number is: Rat also reads fractions such as 1/3.
	if f, _, err := big.ParseFloat(text, 10, 53, big.ToNearestEven); err != nil || f.IsInf() {
		return nil, false
	}
	return new(big.Rat).SetString(text)
}
