package essencefilter

import (
	"strings"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/matchapi"
	"github.com/rs/zerolog/log"
)

// explicitInputLanguage returns a canonical locale when attach.input_language is an explicit
// CN|TC|EN|JP|KR override. Empty / AUTO / unknown values mean the default.
func explicitInputLanguage(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	u := strings.ToUpper(s)
	if u == "AUTO" {
		return "", false
	}
	switch u {
	case matchapi.LocaleCN, matchapi.LocaleTC, matchapi.LocaleEN, matchapi.LocaleJP, matchapi.LocaleKR:
		return u, true
	default:
		return "", false
	}
}

// resolveInputLanguage returns attach.input_language when it is explicit, otherwise Simplified Chinese.
func resolveInputLanguage(attachLang string) string {
	if loc, forced := explicitInputLanguage(attachLang); forced {
		log.Info().Str("component", "EssenceFilter").Str("input_language", loc).Msg("language from attach override")
		return loc
	}
	return matchapi.LocaleCN
}
