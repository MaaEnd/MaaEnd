package focusocr

import "testing"

func TestFormatFocus(t *testing.T) {
	for _, tc := range []struct{ format, want string }{
		{"", "A%13"},
		{"  Custom %s  ", "Custom A%13"},
		{"$%s", "$A%13"},
		{"$focusocr.unknown", "A%13"},
	} {
		if got := formatFocus(tc.format, "A%13"); got != tc.want {
			t.Errorf("formatFocus(%q) = %q, want %q", tc.format, got, tc.want)
		}
	}
}
