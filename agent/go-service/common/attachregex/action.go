package attachregex

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

type attachToExpectedRegexParam struct {
	Target  string   `json:"target"`
	Targets []string `json:"targets"`
	// Keywords 拆分接口输入并直接生成 expected 正则。
	Keywords *string `json:"keywords,omitempty"`
	// Substring 控制是否启用子串匹配模式。
	// 默认（不传）：精确匹配，如 ^(escaped)$
	// 传 true：子串匹配，如 .*(escaped).*
	// AccountSwitch 邮箱匹配使用此参数，因为 OCR 文本可能包含" 最近"等后缀。
	Substring *bool `json:"substring,omitempty"`
	// Confusables 控制是否对关键词中的 ASCII 字母/数字做视觉易混字符类扩展。
	// 默认（不传）：逐字符精确匹配，如 ^(escaped)$。
	// 传 true：易混字符扩展为字符类，如 lgyjny 中的 l 生成 [1IlL]，
	// OCR 把小写 l 读成大写 I 时仍能命中，供 VisitFriends 好友名匹配使用。
	// AccountSwitch 等安全敏感调用方不要开启，避免不同账号名被误判为同一账号。
	Confusables *bool `json:"confusables,omitempty"`
}

// AttachToExpectedRegexAction merges attach keywords from the target node itself
// and writes generated regex into the target node's expected field.
type AttachToExpectedRegexAction struct{}

var _ maa.CustomActionRunner = &AttachToExpectedRegexAction{}

func (a *AttachToExpectedRegexAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	var param attachToExpectedRegexParam
	if err := json.Unmarshal([]byte(arg.CustomActionParam), &param); err != nil {
		log.Error().
			Err(err).
			Str("component", "AttachToExpectedRegexAction").
			Str("custom_action_param", arg.CustomActionParam).
			Msg("failed to parse custom action param")
		return false
	}

	targets := make([]string, 0, len(param.Targets)+1)
	if strings.TrimSpace(param.Target) != "" {
		targets = append(targets, param.Target)
	}
	for _, t := range param.Targets {
		trimmed := strings.TrimSpace(t)
		if trimmed != "" {
			targets = append(targets, trimmed)
		}
	}
	if len(targets) == 0 {
		log.Error().
			Str("component", "AttachToExpectedRegexAction").
			Interface("param", param).
			Msg("target or targets is required")
		return false
	}

	// 默认精确匹配，向后兼容 AutoStockStaple、CreditShopping 等已有调用。
	// 传 "substring": true 启用子串匹配，供 AccountSwitch 邮箱匹配使用。
	substring := false
	if param.Substring != nil {
		substring = *param.Substring
	}
	confusables := false
	if param.Confusables != nil {
		confusables = *param.Confusables
	}
	for _, target := range targets {
		if param.Keywords != nil {
			if !applyKeywordsRegexOverride(ctx, target, *param.Keywords, substring, confusables, "AttachToExpectedRegexAction") {
				return false
			}
			continue
		}
		if !applyAttachRegexOverride(ctx, target, substring, "AttachToExpectedRegexAction") {
			return false
		}
	}
	return true
}

func applyKeywordsRegexOverride(ctx *maa.Context, targetNodeName, keywordsInput string, substring, confusables bool, component string) bool {
	keywords := splitInputKeywords(keywordsInput)
	expected := buildKeywordsExpected(keywords, substring, confusables)
	override := map[string]any{
		targetNodeName: map[string]any{
			"recognition": map[string]any{
				"param": map[string]any{"expected": expected},
			},
		},
	}

	log.Debug().
		Str("component", component).
		Str("target", targetNodeName).
		Int("value_count", len(keywords)).
		Str("expected", expected).
		Msg("generated expected regex from input values")

	if err := ctx.OverridePipeline(override); err != nil {
		log.Error().Err(err).Str("component", component).Interface("override", override).Msg("OverridePipeline failed")
		return false
	}
	return true
}

// buildKeywordsExpected 由关键词列表生成 expected 正则。
// 关键词列表为空时返回 "a^"（永不匹配），与原有行为一致。
// confusables 为 true 时对关键词做视觉易混字符类扩展（见 expandConfusablePattern）。
func buildKeywordsExpected(keywords []string, substring, confusables bool) string {
	if len(keywords) == 0 {
		return "a^"
	}
	escaped := make([]string, 0, len(keywords))
	for _, keyword := range keywords {
		if confusables {
			escaped = append(escaped, expandConfusablePattern(keyword))
		} else {
			escaped = append(escaped, regexp.QuoteMeta(keyword))
		}
	}
	joined := strings.Join(escaped, "|")
	if substring {
		return fmt.Sprintf(".*(%s).*", joined)
	}
	return fmt.Sprintf("^(%s)$", joined)
}

// visualConfusables 把 OCR 在游戏字体下常见误读的 ASCII 字符归为同一视觉类，
// 匹配时关键词中的任一字符都能命中类内其他字符（如 l/I/1 互换）。
// 类内容只含普通 ASCII 字母数字，无需在字符类里转义。
var visualConfusables = map[byte]string{
	'l': "1IlL",
	'I': "1IlL",
	'1': "1IlL",
	'L': "1IlL",
	'O': "0Oo",
	'0': "0Oo",
	'o': "0Oo",
	'S': "5Ss",
	'5': "5Ss",
	's': "5Ss",
	'B': "8B",
	'8': "8B",
	'Z': "2Zz",
	'2': "2Zz",
	'z': "2Zz",
	'G': "6G",
	'6': "6G",
}

// expandConfusablePattern 把关键词转为正则片段：易混 ASCII 字符生成字符类，
// 其余字符逐字 QuoteMeta。
// 必须按 rune 迭代：多字节中文按字节处理会被 string(byte) 破坏。
func expandConfusablePattern(keyword string) string {
	var b strings.Builder
	for _, r := range keyword {
		if r < utf8.RuneSelf {
			if class, ok := visualConfusables[byte(r)]; ok {
				b.WriteString("[")
				b.WriteString(class)
				b.WriteString("]")
				continue
			}
		}
		b.WriteString(regexp.QuoteMeta(string(r)))
	}
	return b.String()
}

func splitInputKeywords(keywordsInput string) []string {
	parts := regexp.MustCompile(`[,，;；、\s]+`).Split(keywordsInput, -1)
	seen := make(map[string]struct{}, len(parts))
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		if _, ok := seen[part]; ok {
			continue
		}
		seen[part] = struct{}{}
		result = append(result, part)
	}
	return result
}

func applyAttachRegexOverride(ctx *maa.Context, targetNodeName string, substring bool, component string) bool {
	nodeAttachCache := make(map[string]map[string]interface{})
	getNodeAttach := func(nodeName string) map[string]interface{} {
		if attach, ok := nodeAttachCache[nodeName]; ok {
			return attach
		}

		raw, err := ctx.GetNodeJSON(nodeName)
		if err != nil {
			log.Error().Err(err).Str("component", component).Str("node", nodeName).Msg("failed to get node json for attach")
			return nil
		}
		if raw == "" {
			log.Error().Str("component", component).Str("node", nodeName).Msg("node json is empty for attach")
			return nil
		}

		var nodeData map[string]interface{}
		if err := json.Unmarshal([]byte(raw), &nodeData); err != nil {
			log.Error().Err(err).Str("component", component).Str("node", nodeName).Msg("failed to unmarshal node json for attach")
			return nil
		}

		attachRaw, ok := nodeData["attach"].(map[string]interface{})
		if !ok {
			nodeAttachCache[nodeName] = map[string]interface{}{}
			return nodeAttachCache[nodeName]
		}

		nodeAttachCache[nodeName] = attachRaw
		return attachRaw
	}

	collectKeywords := func(attach map[string]interface{}) []string {
		if attach == nil {
			return nil
		}
		keys := make([]string, 0)
		for key := range attach {
			keys = append(keys, key)
		}
		sort.Strings(keys)

		result := make([]string, 0, len(keys))
		for _, key := range keys {
			value := attach[key]
			switch v := value.(type) {
			case string:
				if trimmed := strings.TrimSpace(v); trimmed != "" {
					result = append(result, trimmed)
				}
			case bool:
				// false means explicitly exclude this attach key; true currently adds no keywords.
				if v {
					continue
				}
				continue
			case []interface{}:
				for _, item := range v {
					if s, ok := item.(string); ok {
						if trimmed := strings.TrimSpace(s); trimmed != "" {
							result = append(result, trimmed)
						}
					}
				}
			case []string:
				for _, item := range v {
					if trimmed := strings.TrimSpace(item); trimmed != "" {
						result = append(result, trimmed)
					}
				}
			default:
				log.Warn().Str("component", component).Str("key", key).Interface("value", value).Msg("unsupported attach keyword value type, expect string, string[], or bool(false)")
			}
		}
		return result
	}

	mergeKeywordLists := func(lists ...[]string) []string {
		seen := make(map[string]struct{})
		merged := make([]string, 0)
		for _, list := range lists {
			for _, keyword := range list {
				quoted := strings.TrimSpace(keyword)
				if quoted == "" {
					continue
				}
				if _, ok := seen[quoted]; ok {
					continue
				}
				seen[quoted] = struct{}{}
				merged = append(merged, quoted)
			}
		}
		return merged
	}

	// substring=false（默认）：^(kw1|kw2)$ 精确全串匹配
	// substring=true：.*(kw1|kw2).* 子串匹配，AccountSwitch 邮箱模式使用，
	// 因 OCR 可能读到" 最近"等后缀。
	buildWhitelistRegex := func(keywords []string) string {
		if len(keywords) == 0 {
			return "a^"
		}
		escaped := make([]string, 0, len(keywords))
		for _, keyword := range keywords {
			escaped = append(escaped, regexp.QuoteMeta(keyword))
		}
		if substring {
			return fmt.Sprintf(".*(%s).*", strings.Join(escaped, "|"))
		}
		return fmt.Sprintf("^(%s)$", strings.Join(escaped, "|"))
	}

	keywords := collectKeywords(getNodeAttach(targetNodeName))
	expected := buildWhitelistRegex(mergeKeywordLists(keywords))
	overrideMap := map[string]interface{}{
		targetNodeName: map[string]interface{}{
			"expected": expected,
		},
	}

	log.Debug().
		Str("component", component).
		Str("target", targetNodeName).
		Str("expected", expected).
		Msg("merged keywords from attach")

	log.Debug().
		Str("component", component).
		Interface("override", overrideMap).
		Msg("applying pipeline override")

	if err := ctx.OverridePipeline(overrideMap); err != nil {
		log.Error().Err(err).Str("component", component).Interface("override", overrideMap).Msg("OverridePipeline failed")
		return false
	}

	return true
}
