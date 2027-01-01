package weeklyroutine

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/levenshtein"
)

var (
	fractionPattern     = regexp.MustCompile(`(\d+)\s*/\s*(\d+)`)
	pureFractionPattern = regexp.MustCompile(`^\s*\d+\s*/\s*\d+\s*$`)
)

type taskMatchRule struct {
	ID             FixedTaskID
	AllOfKeywords  [][]string // Any inner slice whose keywords all appear in normalized title matches.
	MaxEditDist    int
	CanonicalNorms []string
}

var taskMatchRules = []taskMatchRule{
	{
		ID: TaskGiftOperator,
		AllOfKeywords: [][]string{
			{"帝江号", "礼物"},
			{"帝江號", "禮物"},
			{"赠送", "礼物"},
			{"贈送", "禮物"},
			{"gift", "operator"},
		},
		MaxEditDist: 3,
	},
	{
		ID: TaskBuyElasticGoods,
		AllOfKeywords: [][]string{
			{"弹性物资"},
			{"彈性物資"},
			{"物资调度", "购买"},
			{"物資調度", "購買"},
			{"elastic", "goods"},
		},
		MaxEditDist: 3,
	},
	{
		ID: TaskDefeatEnemies,
		AllOfKeywords: [][]string{
			{"击败", "敌人"},
			{"擊敗", "敵人"},
			{"defeat", "enem"},
		},
		MaxEditDist: 2,
	},
	{
		ID: TaskClearEnergySiltation,
		AllOfKeywords: [][]string{
			{"能量淤积点"},
			{"能量淤積點"},
			{"清理", "淤积"},
			{"清理", "淤積"},
		},
		MaxEditDist: 2,
	},
	{
		ID: TaskTriggerAnomaly,
		AllOfKeywords: [][]string{
			{"物理异常"},
			{"法术爆发"},
			{"法术异常"},
			{"物理異常"},
			{"法術爆發"},
			{"法術異常"},
		},
		MaxEditDist: 4,
	},
	{
		ID: TaskCreditShop,
		AllOfKeywords: [][]string{
			{"信用交易所"},
			{"信用", "商品"},
		},
		MaxEditDist: 3,
	},
	{
		ID: TaskLoginDays,
		AllOfKeywords: [][]string{
			{"累计登录"},
			{"累計登入"},
			{"累計登錄"},
			{"login", "day"},
			{"log in", "day"},
		},
		MaxEditDist: 1,
	},
	{
		ID: TaskConsumeSanity,
		AllOfKeywords: [][]string{
			{"消耗", "理智"},
			{"consume", "sanity"},
			{"spend", "sanity"},
		},
		MaxEditDist: 2,
	},
}

func init() {
	specByID := make(map[FixedTaskID]TaskSpec, len(fixedTaskSpecs))
	for _, spec := range fixedTaskSpecs {
		specByID[spec.ID] = spec
	}
	for i := range taskMatchRules {
		if spec, ok := specByID[taskMatchRules[i].ID]; ok {
			taskMatchRules[i].CanonicalNorms = []string{normalizeTitle(spec.CanonicalName)}
		}
	}
}

func specByID(id FixedTaskID) (TaskSpec, bool) {
	for _, spec := range fixedTaskSpecs {
		if spec.ID == id {
			return spec, true
		}
	}
	return TaskSpec{}, false
}

// normalizeTitle removes whitespace and punctuation and lowercases ASCII characters.
func normalizeTitle(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// isPureFraction reports whether text is only a progress fraction like "23/150".
func isPureFraction(text string) bool {
	return pureFractionPattern.MatchString(text)
}

// parseFraction extracts the first "done/total" pair from OCR text.
func parseFraction(text string) (done int, total int, ok bool) {
	matches := fractionPattern.FindStringSubmatch(text)
	if len(matches) != 3 {
		return 0, 0, false
	}
	d, err1 := strconv.Atoi(matches[1])
	t, err2 := strconv.Atoi(matches[2])
	if err1 != nil || err2 != nil || t <= 0 || d < 0 {
		return 0, 0, false
	}
	return d, t, true
}

// matchFixedTask matches an OCR card title to one of the 8 fixed Weekly Routine tasks.
func matchFixedTask(rawTitle string) (TaskSpec, bool) {
	norm := normalizeTitle(rawTitle)
	if norm == "" {
		return TaskSpec{}, false
	}

	for _, rule := range taskMatchRules {
		for _, kwGroup := range rule.AllOfKeywords {
			allHit := true
			for _, kw := range kwGroup {
				if !strings.Contains(norm, normalizeTitle(kw)) {
					allHit = false
					break
				}
			}
			if allHit {
				return specByID(rule.ID)
			}
		}
	}

	// Fuzzy fallback for minor 1-3 rune OCR typos on Chinese titles.
	bestDist := 1 << 30
	var bestID FixedTaskID
	for _, rule := range taskMatchRules {
		for _, canonical := range rule.CanonicalNorms {
			dist := levenshtein.Distance(norm, canonical)
			if dist <= rule.MaxEditDist && dist < bestDist {
				bestDist = dist
				bestID = rule.ID
			}
		}
	}
	if bestID != "" {
		return specByID(bestID)
	}
	return TaskSpec{}, false
}
