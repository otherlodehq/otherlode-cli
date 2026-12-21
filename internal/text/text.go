// Package text holds helpers for text that reaches a terminal.
package text

import (
	"strings"
	"unicode"
)

// Strip returns s without control characters (C0, C1 and DEL), format
// characters such as bidirectional controls, zero-width characters and tag
// characters, and the line and paragraph separators. Invalid UTF-8 becomes
// U+FFFD.
func Strip(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return r
	}, s)
}
