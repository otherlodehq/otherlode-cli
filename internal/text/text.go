// Package text holds helpers for text that reaches a terminal.
package text

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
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

// EscapeJSON returns compact JSON with every character that Strip removes
// written as a \u escape, using a surrogate pair above U+FFFF. Invalid UTF-8
// becomes \ufffd. The input must be valid compact JSON, where such characters
// can occur only inside strings.
func EscapeJSON(b []byte) []byte {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); {
		r, size := utf8.DecodeRune(b[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			out = append(out, `\ufffd`...)
		case unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp):
			if r1, r2 := utf16.EncodeRune(r); r1 != utf8.RuneError {
				out = appendEscape(appendEscape(out, r1), r2)
			} else {
				out = appendEscape(out, r)
			}
		default:
			out = append(out, b[i:i+size]...)
		}
		i += size
	}
	return out
}

func appendEscape(out []byte, r rune) []byte {
	h := strconv.FormatInt(int64(r), 16)
	return append(append(out, `\u`...), strings.Repeat("0", 4-len(h))+h...)
}

// Echo returns kind followed by arg in quotes. It returns kind alone when arg
// is longer than 24 bytes, holds anything but printable ASCII, or contains
// "otl_" in any letter case.
func Echo(kind, arg string) string {
	if len(arg) > 24 || strings.Contains(strings.ToLower(arg), "otl_") {
		return kind
	}
	for i := 0; i < len(arg); i++ {
		if arg[i] < 0x20 || arg[i] > 0x7e {
			return kind
		}
	}
	return fmt.Sprintf("%s %q", kind, arg)
}

// EchoFlag is Echo for a flag argument. It quotes the part before the first
// equals sign, and echoes nothing when Echo would refuse the whole argument.
func EchoFlag(kind, arg string) string {
	if Echo(kind, arg) == kind {
		return kind
	}
	name, _, _ := strings.Cut(arg, "=")
	return fmt.Sprintf("%s %q", kind, name)
}
