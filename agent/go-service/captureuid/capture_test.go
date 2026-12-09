package captureuid

import "testing"

func TestMaskUIDUsesFilenameSafeChar(t *testing.T) {
	cases := map[string]string{
		"12345678":     "123xxx78",
		"123456789012": "123xxx789012",
	}
	for raw, want := range cases {
		got, err := AccountIDFromRawUID(raw)
		if err != nil || got != want {
			t.Fatalf("AccountIDFromRawUID(%q) = %q, %v; want %q", raw, got, err, want)
		}
		if !IsAccountID(got) {
			t.Fatalf("IsAccountID(%q) = false", got)
		}
	}
}

func TestIsAccountIDRejectsOtherFormats(t *testing.T) {
	for _, id := range []string{"", "unknown", "123x678", "123xx678", "123xxxx678", "12xxx6789", "123xxx67a", "123***789", "123xxx7890123", "26c6fe9b30c8272a"} {
		if IsAccountID(id) {
			t.Errorf("IsAccountID(%q) = true", id)
		}
	}
}
