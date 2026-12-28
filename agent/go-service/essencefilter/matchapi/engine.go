package matchapi

import (
	"errors"
	"fmt"
	"sync"
)

// Engine is a pure matching engine: OCR -> skill-id -> exact/extension match.
// It does not know anything about UI/actions.
type Engine struct {
	locale string
	cfg    MatcherConfig
	data   EngineData

	// essenceNames maps every affix name the essence panel can show to its pool and ID.
	essenceNames essenceNames

	// Cache exact targets by rarity selection.
	targetsCacheMu sync.Mutex
	targetsCache   map[string][]SkillCombination
}

// Locale returns the input language used to load pool/weapon display strings (CN|TC|EN|JP|KR).
func (e *Engine) Locale() string {
	if e == nil {
		return defaultLoadLocale
	}
	if e.locale != "" {
		return e.locale
	}
	return defaultLoadLocale
}

// DataVersion returns matcher data version string.
func (e *Engine) DataVersion() string {
	return e.cfg.DataVersion
}

// SkillPools returns the skill pool tables currently loaded in this engine.
// The returned struct aliases the engine's internal slices; callers must treat it as read-only.
func (e *Engine) SkillPools() SkillPools {
	return e.data.SkillPools
}

// TermID returns the game term ID for a skill in the given pool.
func (e *Engine) TermID(pool, id int) (string, bool) {
	for _, skill := range poolBySlot(e.data.SkillPools, pool) {
		if skill.ID == id && skill.TermID != "" {
			return skill.TermID, true
		}
	}
	return "", false
}

// ResolveTermID looks up a game term ID in the current skill pools.
func (e *Engine) ResolveTermID(termID string) (pool, id int, ok bool) {
	if termID != "" {
		for pool := 1; pool <= 3; pool++ {
			for _, skill := range poolBySlot(e.data.SkillPools, pool) {
				if skill.TermID == termID {
					return pool, skill.ID, true
				}
			}
		}
	}
	return 0, 0, false
}

// Weapons returns the weapon rows currently loaded in this engine.
// The returned slice aliases the engine's backing array; callers must treat it as read-only.
func (e *Engine) Weapons() []WeaponData {
	return e.data.Weapons
}

// Locations returns the location extra-pool rows currently loaded in this engine.
// The returned slice aliases the engine's backing array; callers must treat it as read-only.
func (e *Engine) Locations() []Location {
	return e.data.Locations
}

// NewEngineFromDir loads matcher_config.json + skill_pools.json + weapons_output.json + locations.json
// from the given directory using default locale CN.
func NewEngineFromDir(dataDir string) (*Engine, error) {
	return NewEngineFromDirWithLocale(dataDir, defaultLoadLocale)
}

// NewEngineFromDirWithLocale loads EssenceFilter data using the given input language (CN|TC|EN|JP|KR).
func NewEngineFromDirWithLocale(dataDir string, locale string) (*Engine, error) {
	if dataDir == "" {
		return nil, errors.New("dataDir is empty")
	}
	loc := NormalizeInputLocale(locale)

	cfg, err := loadMatcherConfig(dataDir, loc)
	if err != nil {
		return nil, err
	}
	pools, err := loadSkillPools(dataDir, loc)
	if err != nil {
		return nil, err
	}
	weapons, names, err := loadWeaponsOutputAndConvert(dataDir, cfg, pools, loc)
	if err != nil {
		return nil, err
	}
	locations, err := loadLocations(dataDir)
	if err != nil {
		return nil, err
	}

	return &Engine{
		locale:       loc,
		cfg:          cfg,
		essenceNames: names.withAliases(cfg.EssenceAliases, loc),
		data: EngineData{
			SkillPools: pools,
			Weapons:    weapons,
			Locations:  locations,
		},
		targetsCache: make(map[string][]SkillCombination),
	}, nil
}

// MatchOCR matches one OCR result and returns a unified MatchResult.
func (e *Engine) MatchOCR(ocr OCRInput, opts EssenceFilterOptions) (*MatchResult, error) {
	targets, err := e.getTargetsByRarity(opts)
	if err != nil {
		return nil, err
	}
	return e.matchOCRByEssenceName(ocr, opts, targets), nil
}

// InventorySkill preserves the pool as IDs are local to each skill pool.
type InventorySkill struct {
	Pool  int `json:"pool"`
	ID    int `json:"id"`
	Level int `json:"level"`
}

// UnresolvedError lists the OCR texts that are not affix names. InventorySkills returns it before
// checking levels, so a caller can leave such an essence alone instead of failing.
type UnresolvedError struct {
	Texts []string
}

func (e *UnresolvedError) Error() string {
	return fmt.Sprintf("cannot resolve skills %q", e.Texts)
}

// InventorySkills resolves every displayed affix, including repeated pools.
func (e *Engine) InventorySkills(ocr OCRInput) ([3]InventorySkill, error) {
	var skills [3]InventorySkill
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
		return skills, &UnresolvedError{Texts: unresolved}
	}
	for i, ref := range refs {
		maxLevel := 6
		if ref.pool == 3 {
			maxLevel = 3
		}
		if ocr.Levels[i] < 1 || ocr.Levels[i] > maxLevel {
			return skills, fmt.Errorf("invalid level %d for skill pool %d", ocr.Levels[i], ref.pool)
		}
		skills[i] = InventorySkill{Pool: ref.pool, ID: ref.id, Level: ocr.Levels[i]}
	}
	return skills, nil
}

// 面板中的词条池顺序可能不同，调整顺序时要保持词条 ID 与等级一一对应。
func orderByPool(skills [3]InventorySkill) *ResolvedEssence {
	var result ResolvedEssence
	var used [3]bool
	for _, skill := range skills {
		slot := skill.Pool - 1
		if slot < 0 || slot >= len(used) || used[slot] {
			return nil
		}
		used[slot] = true
		result.SkillIDs[slot] = skill.ID
		result.Levels[slot] = skill.Level
	}
	return &result
}

// InventoryMatch 将解析出的词条与所有支持的武器组合匹配。
func (e *Engine) InventoryMatch(skills [3]InventorySkill) *InventoryMatch {
	result := orderByPool(skills)
	if result == nil {
		return nil
	}
	targets := e.BuildTargets(EssenceFilterOptions{
		Rarity4Weapon: true, Rarity5Weapon: true, Rarity6Weapon: true,
	})
	match, ok := matchSkillIDs(result.SkillIDs, targets)
	if !ok {
		return nil
	}
	return &InventoryMatch{SkillIDs: result.SkillIDs, Levels: result.Levels, Weapons: match.Weapons}
}

// BuildTargets builds exact-matching target combinations based on rarity toggles.
func (e *Engine) BuildTargets(opts EssenceFilterOptions) []SkillCombination {
	targets, _ := e.getTargetsByRarity(opts)
	return targets
}

func (e *Engine) getTargetsByRarity(opts EssenceFilterOptions) ([]SkillCombination, error) {
	key := rarityKey(opts)

	e.targetsCacheMu.Lock()
	defer e.targetsCacheMu.Unlock()

	if v, ok := e.targetsCache[key]; ok {
		return v, nil
	}

	var selected []int
	if opts.Rarity6Weapon {
		selected = append(selected, 6)
	}
	if opts.Rarity5Weapon {
		selected = append(selected, 5)
	}
	if opts.Rarity4Weapon {
		selected = append(selected, 4)
	}

	if len(selected) == 0 {
		e.targetsCache[key] = []SkillCombination{}
		return e.targetsCache[key], nil
	}

	weapons := make([]WeaponData, 0, len(e.data.Weapons))
	for _, w := range e.data.Weapons {
		for _, r := range selected {
			if w.Rarity == r {
				weapons = append(weapons, w)
				break
			}
		}
	}

	targets := make([]SkillCombination, 0, len(weapons))
	for _, w := range weapons {
		targets = append(targets, SkillCombination{
			Weapon:        w,
			SkillsChinese: w.SkillsChinese,
			SkillIDs:      w.SkillIDs,
		})
	}
	e.targetsCache[key] = targets
	return targets, nil
}

func rarityKey(opts EssenceFilterOptions) string {
	var b [3]bool
	b[0] = opts.Rarity6Weapon
	b[1] = opts.Rarity5Weapon
	b[2] = opts.Rarity4Weapon
	// stable key to simplify caching.
	if !b[0] && !b[1] && !b[2] {
		return "none"
	}
	// e.g. "6-4" / "5" / "6-5-4"
	key := ""
	if b[0] {
		key += "6"
	}
	if b[1] {
		if key != "" {
			key += "-"
		}
		key += "5"
	}
	if b[2] {
		if key != "" {
			key += "-"
		}
		key += "4"
	}
	return key
}
