package essencefilter

import (
	"slices"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/matchapi"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/rs/zerolog/log"
)

// LocationLabel 返回刷取点的界面名称。地区对照表在 autoessence 包，它依赖本包，所以由它在注册时替换。
var LocationLabel = func(loc matchapi.Location) string { return loc.Name }

// DisplayNames holds client-language labels, separate from in-game matching data.
type DisplayNames struct {
	weapons map[string]string
	skills  map[[2]int]string
}

// DisplayNamesFor keeps the original labels when the client and matcher agree.
func DisplayNamesFor(engine *matchapi.Engine) DisplayNames {
	locale := map[string]string{
		i18n.LangZhCN: matchapi.LocaleCN, i18n.LangEnUS: matchapi.LocaleEN,
		i18n.LangZhTW: matchapi.LocaleTC, i18n.LangJaJP: matchapi.LocaleJP,
		i18n.LangKoKR: matchapi.LocaleKR,
	}[i18n.Lang()]
	if locale == "" || locale == engine.Locale() {
		return DisplayNames{}
	}
	return loadDisplayNames(essenceFilterDataDir, locale)
}

func loadDisplayNames(dir, locale string) DisplayNames {
	display, err := matchapi.NewEngineFromDirWithLocale(dir, locale)
	if err != nil {
		log.Warn().Err(err).Str("locale", locale).Msg("failed to load localized essence names")
		return DisplayNames{}
	}
	names := DisplayNames{weapons: make(map[string]string), skills: make(map[[2]int]string)}
	for _, w := range display.Weapons() {
		names.weapons[w.InternalID] = w.ChineseName
	}
	pools := display.SkillPools()
	for i, pool := range [][]matchapi.SkillPool{pools.Slot1, pools.Slot2, pools.Slot3} {
		for _, skill := range pool {
			names.skills[[2]int{i + 1, skill.ID}] = skill.Chinese
		}
	}
	return names
}

// Weapons translates only the display field, preserving IDs, order and matching data.
func (d DisplayNames) Weapons(src []matchapi.WeaponData) []matchapi.WeaponData {
	if len(d.weapons) == 0 {
		return src
	}
	out := slices.Clone(src)
	for i, w := range out {
		if name := d.weapons[w.InternalID]; name != "" {
			out[i].ChineseName = name
		}
	}
	return out
}

// Skill resolves a stable slot and skill ID, retaining unknown labels.
func (d DisplayNames) Skill(slot, id int, fallback string) string {
	if name := d.skills[[2]int{slot, id}]; name != "" {
		return name
	}
	return fallback
}
