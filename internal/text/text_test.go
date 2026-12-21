package text

import "testing"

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
