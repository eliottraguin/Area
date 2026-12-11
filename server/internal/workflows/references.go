package workflows

import "strings"

// Expand replaces every {{ node.key }} of text with what value returns for it.
// When value has nothing for a reference, Expand stops and returns that
// reference as missing, so that a partial text is never used.
//
// The replaced values are not read again: a value that looks like a reference
// stays as it is.
func Expand(text string, value func(node, key string) (string, bool)) (expanded, missing string) {
	expanded = template.ReplaceAllStringFunc(text, func(reference string) string {
		node, key, ok := Reference(reference)
		if ok {
			var replacement string
			if replacement, ok = value(node, key); ok {
				return replacement
			}
		}
		if missing == "" {
			missing = reference
		}
		return ""
	})
	if missing != "" {
		return "", missing
	}
	return expanded, ""
}

// Reference reports whether text is exactly one {{ node.key }}, and what it
// names.
func Reference(text string) (node, key string, ok bool) {
	whole := template.FindStringSubmatch(text)
	if whole == nil || whole[0] != text {
		return "", "", false
	}
	parts := referencePat.FindStringSubmatch(strings.TrimSpace(whole[1]))
	if parts == nil {
		return "", "", false
	}
	return parts[1], parts[2], true
}
