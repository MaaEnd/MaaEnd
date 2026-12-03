package essencefilter

import (
	"testing"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/matchapi"
)

func TestExplicitInputLanguage(t *testing.T) {
	cases := []struct {
		in      string
		wantLoc string
		wantOK  bool
	}{
		{"", "", false},
		{"AUTO", "", false},
		{"auto", "", false},
		{"CN", matchapi.LocaleCN, true},
		{" cn ", matchapi.LocaleCN, true},
		{"TC", matchapi.LocaleTC, true},
		{"EN", matchapi.LocaleEN, true},
		{"JP", matchapi.LocaleJP, true},
		{"KR", matchapi.LocaleKR, true},
		{"xx", "", false},
	}
	for _, tc := range cases {
		loc, ok := explicitInputLanguage(tc.in)
		if ok != tc.wantOK || loc != tc.wantLoc {
			t.Fatalf("explicitInputLanguage(%q)=(%q,%v), want (%q,%v)", tc.in, loc, ok, tc.wantLoc, tc.wantOK)
		}
	}
}

func TestResolveInputLanguageDefaultsToSimplifiedChinese(t *testing.T) {
	for in, want := range map[string]string{"": matchapi.LocaleCN, "AUTO": matchapi.LocaleCN, "xx": matchapi.LocaleCN, "jp": matchapi.LocaleJP} {
		if got := resolveInputLanguage(in); got != want {
			t.Errorf("resolveInputLanguage(%q)=%q, want %q", in, got, want)
		}
	}
}
