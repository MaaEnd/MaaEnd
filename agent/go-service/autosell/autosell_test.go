package autosell

import "testing"

func TestEnglishCargoKeywords(t *testing.T) {
	for name, want := range map[string]string{
		"Tianshi Pillar Cores [pkg]": "Tianshi Pillar",
		"Marker Stone Lock [pkg]":    "Marker Stone",
		"Chubby Lung Blimp [pkg]":    "Blimp",
		"Chubby Lung Tianshi [pkg]":  "Chubby Lung Tianshi",
		"Chubby Lung":                "",
		"Tianshi":                    "",
	} {
		if got := firstContainedKeyword(name, largePriceKeywords); got != want {
			t.Errorf("firstContainedKeyword(%q) = %q, want %q", name, got, want)
		}
	}
}
