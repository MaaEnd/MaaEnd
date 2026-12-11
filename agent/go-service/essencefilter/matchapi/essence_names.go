package matchapi

import (
	"strings"

	"github.com/rs/zerolog/log"
)

// Affixes are read by the names the essence panel shows, with no fuzzy matching. Every name comes
// from the weapon skill names (see weaponSkillBaseName), plus essenceAliases in matcher_config.json
// for names that differ on essences or that OCR misreads the same way every time (迸发 read as 进发).
// A text that is none of these is not guessed: MatchOCR returns MatchUnresolved and
// InventorySkills returns an *UnresolvedError.

// minTruncatedRunes is the shortest OCR text accepted as a right-truncated affix name.
// The warehouse OCR box cuts 终结技充能效率提升 to 终结技充能效率.
const minTruncatedRunes = 5

// weaponSkillBaseName is the affix part of a weapon skill name, normalized: the text before
// "·", "・", ":", "：" or "[" (力量提升·小 -> 力量提升, Strength [S] -> strength).
func weaponSkillBaseName(display, locale string) string {
	if i := strings.IndexAny(display, "·・:：["); i >= 0 {
		display = display[:i]
	}
	return normalizeForMatch(display, locale)
}

type essenceRef struct {
	pool int
	id   int
}

// essenceNames maps a normalized affix name to its pool and ID.
type essenceNames map[string]essenceRef

// withAliases adds each alias under the pool and ID of its target name.
func (n essenceNames) withAliases(aliases map[string]string, locale string) essenceNames {
	for alias, target := range aliases {
		key := normalizeForMatch(alias, locale)
		ref, ok := n[normalizeForMatch(target, locale)]
		if key == "" || !ok {
			log.Warn().Str("component", "EssenceFilterMatch").Str("alias", alias).Str("target", target).Msg("essence alias target is not a weapon skill name")
			continue
		}
		if _, exists := n[key]; !exists {
			n[key] = ref
		}
	}
	return n
}

// resolveEssenceName accepts an exact affix name or alias, or a right-truncated name that is a
// prefix of only one affix.
func (e *Engine) resolveEssenceName(text string) (essenceRef, bool) {
	key := normalizeForMatch(text, e.locale)
	if key == "" {
		return essenceRef{}, false
	}
	if ref, ok := e.essenceNames[key]; ok {
		return ref, true
	}
	if runeCount(key) < minTruncatedRunes {
		return essenceRef{}, false
	}
	var found essenceRef
	for name, ref := range e.essenceNames {
		if !strings.HasPrefix(name, key) {
			continue
		}
		if found != (essenceRef{}) && found != ref {
			return essenceRef{}, false
		}
		found = ref
	}
	return found, found != (essenceRef{})
}

// matchOCRByEssenceName is MatchOCR for Simplified Chinese. A weapon has one affix from each
// pool, so only essences whose three affixes cover all three pools can match a weapon.
func (e *Engine) matchOCRByEssenceName(ocr OCRInput, opts EssenceFilterOptions, targets []SkillCombination) *MatchResult {
	var refs [3]essenceRef
	var unresolved []string
	for i, text := range ocr.Skills {
		ref, ok := e.resolveEssenceName(text)
		if !ok {
			unresolved = append(unresolved, text)
			continue
		}
		refs[i] = ref
	}
	if len(unresolved) > 0 {
		return &MatchResult{
			Kind:          MatchUnresolved,
			SkillIDs:      []int{},
			SkillsChinese: []string{ocr.Skills[0], ocr.Skills[1], ocr.Skills[2]},
			Weapons:       []WeaponData{},
			Levels:        ocr.Levels,
			Unresolved:    unresolved,
		}
	}

	var ids [3]int
	distinct := true
	for _, ref := range refs {
		if ids[ref.pool-1] != 0 {
			distinct = false
			break
		}
		ids[ref.pool-1] = ref.id
	}
	// Pool order when the pools are distinct, display order otherwise.
	order := [3]int{0, 1, 2}
	if distinct {
		for i, ref := range refs {
			order[ref.pool-1] = i
		}
	}
	var texts [3]string
	var levels [3]int
	for k, i := range order {
		texts[k] = ocr.Skills[i]
		levels[k] = ocr.Levels[i]
	}

	if distinct && len(targets) > 0 {
		if m, ok := matchSkillIDs(ids, targets); ok {
			return &MatchResult{
				Kind:          MatchExact,
				SkillIDs:      m.SkillIDs,
				SkillsChinese: m.SkillsChinese,
				Weapons:       m.Weapons,
				Levels:        levels,
				ShouldLock:    true,
			}
		}
	}

	future, futureTotal := false, 0
	if opts.KeepFuturePromising && distinct {
		futureTotal, future = e.matchFuturePromising(texts, levels, opts.FuturePromisingMinTotal)
	}

	minLv := opts.Slot3MinLevel
	if minLv <= 0 {
		minLv = 3
	}
	var practical *SkillCombinationMatch
	practicalLv := 0
	if opts.KeepSlot3Level3Practical {
		for k, i := range order {
			if refs[i].pool != 3 || levels[k] < minLv {
				continue
			}
			names := make([]string, 0, 3)
			for other := range order {
				if other != k {
					names = append(names, texts[other])
				}
			}
			names = append(names, e.skillNameByID(refs[i].id, e.poolBySlot(3)))
			practical = &SkillCombinationMatch{SkillIDs: []int{0, 0, refs[i].id}, SkillsChinese: names, Weapons: []WeaponData{}}
			practicalLv = levels[k]
			break
		}
	}

	if !future && practical == nil {
		return &MatchResult{
			Kind:          MatchNone,
			SkillIDs:      []int{},
			SkillsChinese: texts[:],
			Weapons:       []WeaponData{},
			Levels:        levels,
			ShouldDiscard: opts.DiscardUnmatched,
		}
	}

	futureLocks := future && opts.LockFuturePromising
	practicalLocks := practical != nil && opts.LockSlot3Practical
	shouldLock := futureLocks || practicalLocks
	// The rule that locks is reported; when neither locks, future promising is reported.
	if future && (futureLocks || !practicalLocks) {
		return &MatchResult{
			Kind:          MatchFuturePromising,
			SkillIDs:      []int{ids[0], ids[1], ids[2]},
			SkillsChinese: texts[:],
			Weapons:       []WeaponData{},
			Levels:        levels,
			ExtEquivTotal: futureTotal,
			ExtMinTotal:   opts.FuturePromisingMinTotal,
			ShouldLock:    shouldLock,
		}
	}
	return &MatchResult{
		Kind:          MatchSlot3Level3Practical,
		SkillIDs:      practical.SkillIDs,
		SkillsChinese: practical.SkillsChinese,
		Weapons:       practical.Weapons,
		Levels:        levels,
		ExtSlot3Lv:    practicalLv,
		ExtMinLevel:   minLv,
		ShouldLock:    shouldLock,
	}
}
