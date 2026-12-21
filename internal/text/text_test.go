package text

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestStripRemovesControlCharacters(t *testing.T) {
	var cases []rune
	for r := rune(0); r < 0x20; r++ {
		cases = append(cases, r)
	}
	cases = append(cases, 0x7f)
	for r := rune(0x80); r <= 0x9f; r++ {
		cases = append(cases, r)
	}
	for r := rune(0x202a); r <= 0x202e; r++ {
		cases = append(cases, r)
	}
	for r := rune(0x2066); r <= 0x2069; r++ {
		cases = append(cases, r)
	}
	cases = append(cases, 0x200e, 0x200f, 0x061c)
	for _, r := range cases {
		in := "a" + string(r) + "b"
		if got := Strip(in); got != "ab" {
			t.Errorf("U+%04X: Strip(%q) = %q, want %q", r, in, got, "ab")
		}
	}
}

func TestStripKeepsOrdinaryText(t *testing.T) {
	for _, in := range []string{"", "plain text", "naïve café", "日本語", "emoji 🙂", "a-b_c.d/e%f"} {
		if got := Strip(in); got != in {
			t.Errorf("Strip(%q) = %q, want it unchanged", in, got)
		}
	}
}

func TestStripEscapeSequence(t *testing.T) {
	if got, want := Strip("\x1b[31mred\x1b[0m"), "[31mred[0m"; got != want {
		t.Errorf("Strip = %q, want %q", got, want)
	}
}

func TestStripRemovesFormatAndSeparatorCharacters(t *testing.T) {
	for _, r := range []rune{0x00ad, 0x200b, 0x200c, 0x200d, 0x2060, 0x2028, 0x2029, 0xfeff, 0xe0001, 0xe0041, 0xe007f, 0x180e, 0x0600} {
		if got := Strip("a" + string(r) + "b"); got != "ab" {
			t.Errorf("U+%04X: Strip = %q, want %q", r, got, "ab")
		}
	}
}

func TestStripReplacesInvalidUTF8(t *testing.T) {
	if got, want := Strip("a\x9bb"), "a\uFFFDb"; got != want {
		t.Errorf("Strip = %q, want %q", got, want)
	}
}

func TestEscapeJSONEscapesEveryRuneOfTheStrippedClasses(t *testing.T) {
	var runes []rune
	for r := rune(0x7f); r <= 0x9f; r++ {
		runes = append(runes, r)
	}
	runes = append(runes, 0x00ad, 0x061c, 0x200b, 0x200e, 0x202e, 0x2028, 0x2029, 0x2066, 0x2069, 0xfeff, 0xe0001, 0xe0041, 0xe007f, 0x1d173)
	for _, r := range runes {
		in := `{"k":"a` + string(r) + `b"}`
		got := string(EscapeJSON([]byte(in)))
		if strings.ContainsRune(got, r) {
			t.Errorf("U+%04X: output %q holds the raw rune", r, got)
		}
		var want, back map[string]string
		if err := json.Unmarshal([]byte(in), &want); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(got), &back); err != nil {
			t.Errorf("U+%04X: output %q is not JSON: %v", r, got, err)
		} else if back["k"] != want["k"] {
			t.Errorf("U+%04X: output parses to %q, want %q", r, back["k"], want["k"])
		}
	}
}

func TestEscapeJSONWritesTheExactEscape(t *testing.T) {
	tests := map[string]string{
		"\u007f":     `\u007f`,
		"\u009b":     `\u009b`,
		"\u202e":     `\u202e`,
		"\u2028":     `\u2028`,
		"\U000e0041": `\udb40\udc41`,
		"\U000e0001": `\udb40\udc01`,
	}
	for in, want := range tests {
		if got := string(EscapeJSON([]byte(`"` + in + `"`))); got != `"`+want+`"` {
			t.Errorf("%U: got %s, want %s", []rune(in)[0], got, want)
		}
	}
}

func TestEscapeJSONReplacesInvalidUTF8(t *testing.T) {
	for _, in := range []string{"a\x9bb", "a\xffb", "a\xc3b", "a\xed\xa0\x80b"} {
		got := string(EscapeJSON([]byte(`"` + in + `"`)))
		if !utf8.ValidString(got) || !strings.Contains(got, `\ufffd`) {
			t.Errorf("%q: got %q", in, got)
		}
		if !utf8.ValidString(got) || !json.Valid([]byte(got)) {
			t.Errorf("%q: output %q is not valid JSON text", in, got)
		}
	}
	if got, want := string(EscapeJSON([]byte("\"a\x9bb\""))), `"a\ufffdb"`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestEscapeJSONKeepsOrdinaryTextAndKeyOrder(t *testing.T) {
	in := `{"z":1,"a":["naïve café","日本語","emoji 🙂","\u0007 \n \\ \""],"m":{"y":null,"b":true}}`
	if got := string(EscapeJSON([]byte(in))); got != in {
		t.Errorf("got  %s\nwant %s", got, in)
	}
	if got := EscapeJSON(nil); len(got) != 0 {
		t.Errorf("got %q for empty input", got)
	}
}

func TestEscapeJSONOutputParsesBackToTheSameValue(t *testing.T) {
	in := "{\"b\":[1,2.5,\"x\u202ey\u2028\U000e0041\"],\"a\":{\"\u200bk\":\"v\u009b\"},\"n\":null}"
	var want, got any
	if err := json.Unmarshal([]byte(in), &want); err != nil {
		t.Fatal(err)
	}
	out := EscapeJSON([]byte(in))
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if Strip(string(out)) != string(out) {
		t.Errorf("output %q holds a character Strip removes", out)
	}
}

func TestEchoQuotesOnlyAShortPrintableArgumentThatCannotBeAKey(t *testing.T) {
	for arg, want := range map[string]string{
		"extra":                          `unexpected argument "extra"`,
		"--nope":                         `unexpected argument "--nope"`,
		"a=b":                            `unexpected argument "a=b"`,
		strings.Repeat("x", 24):          `unexpected argument "` + strings.Repeat("x", 24) + `"`,
		strings.Repeat("x", 25):          `unexpected argument`,
		"s3cr=et/abc==0123456789abcdefg": `unexpected argument`,
		"otl_abc":                        `unexpected argument`,
		"OTL_abc":                        `unexpected argument`,
		"--Otl_abc":                      `unexpected argument`,
		"x=otl_y":                        `unexpected argument`,
		"Bearer otl_x":                   `unexpected argument`,
		"caf\u00e9":                      `unexpected argument`,
		"a\x1bb":                         `unexpected argument`,
		"a\xffb":                         `unexpected argument`,
		"a\tb":                           `unexpected argument`,
		"":                               `unexpected argument ""`,
	} {
		if got := Echo("unexpected argument", arg); got != want {
			t.Errorf("Echo(%q) = %q, want %q", arg, got, want)
		}
	}
}

func TestEchoFlagQuotesTheNameWithoutTheValue(t *testing.T) {
	for arg, want := range map[string]string{
		"--nope":                            `unknown flag "--nope"`,
		"--nope=x":                          `unknown flag "--nope"`,
		"--nope=" + strings.Repeat("x", 20): `unknown flag`,
		"--nope=otl_x":                      `unknown flag`,
		"--otl_x":                           `unknown flag`,
		"--" + strings.Repeat("n", 30):      `unknown flag`,
		"--=x":                              `unknown flag "--"`,
	} {
		if got := EchoFlag("unknown flag", arg); got != want {
			t.Errorf("EchoFlag(%q) = %q, want %q", arg, got, want)
		}
	}
}
