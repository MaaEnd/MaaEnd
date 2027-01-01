package autosell

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/maafocus"
	"github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

var (
	regionItemMu  sync.Mutex
	regionItemMap = make(map[string][]string)
)

// clearRegionItems 丢弃该 region 的扫描结果。本次扫描 miss 时若不清，
// 上一轮残留的清单会被 Execute 拿去按过期价格卖出。
func clearRegionItems(region string) {
	regionItemMu.Lock()
	delete(regionItemMap, region)
	regionItemMu.Unlock()
}

// autoSellNoRoomNode 是 AutoSell 分档链的「余量不足一件」出口节点。
// 它一旦出现在子任务的执行链里，就说明本地区调度券已经贴上限或超过上限，
// 剩余物资不必再逐个打开售卖面板。
const autoSellNoRoomNode = "AutoSellSlideNoRoom"

// taskReachedNode 判断这次子任务是否实际执行到了指定节点。
// TaskDetail.Nodes 按执行顺序给出节点引用，名字需要逐个取详情后比对。
func taskReachedNode(detail *maa.TaskDetail, nodeName string) bool {
	if detail == nil {
		return false
	}
	for _, ref := range detail.Nodes {
		node, err := ref.GetDetail()
		if err != nil || node == nil {
			continue
		}
		if node.Name == nodeName {
			return true
		}
	}
	return false
}

type AutoSellScanItemRecognition struct{}

func (r *AutoSellScanItemRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	if arg == nil || arg.Img == nil {
		return nil, false
	}

	var params struct {
		Region string `json:"region"`
	}
	if err := json.Unmarshal([]byte(arg.CustomRecognitionParam), &params); err != nil {
		log.Error().Err(err).Str("component", "autosell").Str("step", "scan_item").Msg("parse params")
		return nil, false
	}
	if params.Region == "" {
		log.Error().Str("component", "autosell").Str("step", "scan_item").Msg("empty region param")
		return nil, false
	}

	// 清掉上次运行的清单，避免本次没扫到物资时沿用
	delete(regionItemMap, params.Region)

	detail, recoErr := ctx.RunRecognition("AutoSellStockRedistributionItemText", arg.Img)
	if recoErr != nil || detail == nil {
		clearRegionItems(params.Region)
		log.Error().Err(recoErr).Str("component", "autosell").Str("step", "scan_item").Msg("run recognition")
		return nil, false
	}
	if !detail.Hit {
		clearRegionItems(params.Region)
		log.Warn().Str("component", "autosell").Str("step", "scan_item").Msg("recognition not hit")
		return nil, false
	}
	if len(detail.CombinedResult) < 6 {
		clearRegionItems(params.Region)
		log.Warn().Str("component", "autosell").Str("step", "scan_item").Msg("recognition miss")
		return nil, false
	}

	var detailJson struct {
		Filtered []struct {
			Score float64 `json:"score"`
			Text  string  `json:"text"`
		} `json:"filtered"`
	}
	// Results.Best是空，暂时只能这样获取
	if err := json.Unmarshal([]byte(detail.CombinedResult[5].DetailJson), &detailJson); err != nil {
		clearRegionItems(params.Region)
		log.Error().Err(err).Str("component", "autosell").Str("step", "scan_item").Msg("parse detail json")
		return nil, false
	}

	names := make([]string, 0, len(detailJson.Filtered))
	for _, item := range detailJson.Filtered {
		names = append(names, item.Text)
	}
	regionItemMu.Lock()
	regionItemMap[params.Region] = names
	regionItemMu.Unlock()

	log.Info().
		Str("component", "autosell").
		Str("step", "scan_item").
		Str("region", params.Region).
		Int("count", len(names)).
		Strs("items", names).
		Msg("save region items")

	maafocus.Print(ctx, i18n.T("autosell.scan_item_owned", strings.Join(names, i18n.Separator())))

	return &maa.CustomRecognitionResult{
		Box:    arg.Roi,
		Detail: `{"custom": "fake result"}`,
	}, true
}

type AutoSellItemExecuteItemTaskAction struct{}

func (a *AutoSellItemExecuteItemTaskAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	var param struct {
		Region        string `json:"region"`
		ModeratePrice int    `json:"moderate_price"`
		LargePrice    int    `json:"large_price"`
		MassivePrice  int    `json:"massive_price"`
	}
	if err := json.Unmarshal([]byte(arg.CustomActionParam), &param); err != nil {
		log.Error().Err(err).Str("component", "autosell").Str("step", "execute_sell").Msg("parse params")
		return false
	}
	if param.Region == "" {
		log.Error().Str("component", "autosell").Str("step", "execute_sell").Msg("empty region param")
		return false
	}

	regionItemMu.Lock()
	names, ok := regionItemMap[param.Region]
	regionItemMu.Unlock()
	if !ok {
		log.Warn().Str("component", "autosell").Str("step", "execute_sell").Str("region", param.Region).Msg("no scanned items for region")
		return true
	}

	hasError := false
	for _, name := range names {
		// 翻译有缘再写
		targetPrice := 9999
		targetName := "unknown"
		if k := firstContainedKeyword(name, moderatePriceKeywords); k != "" {
			targetPrice = param.ModeratePrice
			targetName = k
			maafocus.Print(ctx, i18n.T("autosell.check_item_price_moderate", name))
		} else if k := firstContainedKeyword(name, largePriceKeywords); k != "" {
			targetPrice = param.LargePrice
			targetName = k
			maafocus.Print(ctx, i18n.T("autosell.check_item_price_large", name))
		} else if k := firstContainedKeyword(name, massivePriceKeywords); k != "" {
			targetPrice = param.MassivePrice
			targetName = k
			maafocus.Print(ctx, i18n.T("autosell.check_item_price_massive", name))
		} else {
			log.Warn().
				Str("component", "autosell").
				Str("step", "execute_sell").
				Str("item_name", name).
				Msg("unknown item, default price")
			maafocus.Print(ctx, i18n.T("autosell.check_item_price_unknown", name))
			continue
		}

		override := map[string]any{
			"AutoSellStockRedistributionItemOpenPrepareRegionalDevelopmentValleyIV": map[string]any{
				"enabled": param.Region == "ValleyIV",
			},
			"AutoSellStockRedistributionItemOpenPrepareRegionalDevelopmentWuling": map[string]any{
				"enabled": param.Region == "Wuling",
			},
			"AutoSellStockRedistributionItemOpenPrepareFriendsSwitchValleyIV": map[string]any{
				"enabled": param.Region == "ValleyIV",
			},
			"AutoSellStockRedistributionItemOpenPrepareFriendsSwitchWuling": map[string]any{
				"enabled": param.Region == "Wuling",
			},
			"AutoSellStockRedistributionItemOpenPrepareFriendsFailedToValleyIV": map[string]any{
				"enabled": param.Region == "ValleyIV",
			},
			"AutoSellStockRedistributionItemOpenPrepareFriendsFailedToWuling": map[string]any{
				"enabled": param.Region == "Wuling",
			},
			"AutoSellFriendsPricesExpected": map[string]any{
				"custom_recognition_param": map[string]any{
					"expression":                          "{AutoSellFriendsPriceRecognition} >= " + strconv.Itoa(targetPrice),
					"focus_matched_resolved_expression":   true,
					"focus_unmatched_resolved_expression": true,
				},
			},
			"AutoSellFriendsPricesExpectedBuy": map[string]any{
				"custom_recognition_param": map[string]any{
					"expression": "{AutoSellFriendsPriceCurrentRecognition} >= " + strconv.Itoa(targetPrice),
				},
			},
			"AutoSellLocalPriceGoHomeValleyIV": map[string]any{
				"enabled": param.Region == "ValleyIV",
			},
			"AutoSellLocalPriceGoHomeWuling": map[string]any{
				"enabled": param.Region == "Wuling",
			},
			"AutoSellLocalPriceExpected": map[string]any{
				"custom_recognition_param": map[string]any{
					"expression":                          "{AutoSellOwnPriceRecognition} >= " + strconv.Itoa(targetPrice),
					"focus_matched_resolved_expression":   true,
					"focus_unmatched_resolved_expression": true,
				},
			},
			"AutoSellStockRedistributionItemFindTextRecognition": map[string]any{
				"expected": targetName,
			},
		}

		detail, err := ctx.RunTask("AutoSellStockRedistributionItemOpenPrepare", override)
		if detail == nil || err != nil {
			log.Error().Err(err).Str("component", "autosell").Str("step", "execute_sell").Str("item_name", name).Msg("run prepare task")
			hasError = true
			break
		}
		if !detail.Status.Success() {
			hasError = true
			break
		}
		// 本次售卖判定为「调度券余量不足一件」：本地区剩余物资都不再有机会卖出，
		// 直接结束该地区，避免逐个打开售卖面板空转。
		if taskReachedNode(detail, autoSellNoRoomNode) {
			log.Info().
				Str("component", "autosell").
				Str("step", "execute_sell").
				Str("region", param.Region).
				Str("item_name", name).
				Str("node", autoSellNoRoomNode).
				Msg("stock bill headroom exhausted, skip remaining items of this region")
			maafocus.Print(ctx, i18n.T("autosell.headroom_exhausted"))
			break
		}
	}
	if hasError {
		return false
	}

	return true
}

// firstContainedKeyword 按 subs 顺序返回首个被 s 包含的关键词，无匹配则返回空串。
func firstContainedKeyword(s string, subs []string) string {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return sub
		}
	}
	return ""
}

// flattenKeywordGroups 把「同一物资的不同语言/措辞变体」分组列表展开成扁平的关键词清单，
// 提供给 firstContainedKeyword 做 strings.Contains 匹配。
func flattenKeywordGroups(groups [][]string) []string {
	var out []string
	for _, g := range groups {
		out = append(out, g...)
	}
	return out
}

// 每一组是同一件物资的所有已知语言/措辞变体（简体 / 繁体 / 混写形 / EN / JP / KR）。
// 中文部分已对照 EndfieldData ItemTable（type=56 domainshop_cargo）与繁体客户端实际
// 物资全名核实；EN/JP/KR 由用户对照游戏内实际显示文字提供，未经二次验证的部分见各组注释。
// 多数是简繁转字，但也有部分繁体客户端用完全不同的词，不是简繁转换函式能推算出来的，见各组注释。
// EN/JP/KR 关键词只取「第一个词」或「与中文关键词同义的词」，不用完整物资全名，
// 跟中文关键词的简短风格一致，也避免多个物资共用前缀词（如「Xiranite」）互相误判。
// 跟既有中文关键词完全相同的语言（如日文汉字与简中一致）不重复列出。
var (
	moderatePriceKeywordGroups = [][]string{
		{"锚点", "錨點", "锚點", "Ankhorilling", "アンカー", "앵커"}, // "锚點" 是繁体客户端实际出现的混写形（简体"锚"+繁体"點"），t2s/s2t 整词转换都对不上
		{"悬空", "懸空", "Musbeast", "浮かぶ", "공중"},
		{"巫术", "巫術", "Witchcraft", "주술"},
		{"天使", "Aggeloi", "アンゲロス", "아겔로스"},
		{"岳研", "Eureka", "악연"},
		{"冬虫", "冬蟲", "Nymphsprout", "동충하순"},
		{"武陵", "Wuling", "무릉"},
		{"武侠", "武俠", "Wuxia", "무협"},
	}
	largePriceKeywordGroups = [][]string{
		{"谷地水", "Hydroculture", "협곡 수경"},
		{"团结", "團結", "Unity", "ユナイト", "단결"},
		{"塞什", "Seš'qamam", "セシュカ", "세쉬카"},
		{"星体", "星體", "Astarron", "アスタロン", "별체"},
		// 「天师龙泡泡」与「天师桩机芯」共用「天师」前缀，分别用「天师龙/天师桩」区分，避免 FindText 串货。
		{"天师龙", "天師龍", "Chubby Lung Tianshi", "천사"},
		{"天师桩", "天師樁", "Tianshi Pillar"}, // 新物资，暂无 JP/KR 资料
		{"息壤净", "息壤淨", "Xiranite Filter", "息壌浄", "식양 정수"},
		{"息壤色", "Xiran-Hue", "息壌色", "식양색을"},
		{"息壤桥", "息壤橋", "息壌橋", "Xiranite Bridge", "식양 다리"},
		{"清波", "Qingbo", "청파"},
		{"飞天", "飛天", "Aerial", "空飛ぶ", "비행"},
		{"选剑", "選劍", "選剣", "Swordmancer", "선검"},
		{"界石", "Marker Stone"}, // 新物资，暂无其他语言资料
		{"浮空艇", "Blimp"},       // 新物资，暂无其他语言资料
	}
	massivePriceKeywordGroups = [][]string{
		{"源石", "Originium", "작은 오리지늄"},
		{"警戒", "Vigilant", "경계자"},
		{"硬脑", "硬頭殼", "Hard Noggin", "石頭", "단단한"},
		{"边角", "碎料", "Scrap", "端材", "재활용"},
	}
)

var (
	moderatePriceKeywords = flattenKeywordGroups(moderatePriceKeywordGroups)
	largePriceKeywords    = flattenKeywordGroups(largePriceKeywordGroups)
	massivePriceKeywords  = flattenKeywordGroups(massivePriceKeywordGroups)
)

// Compile-time interface checks
var (
	_ maa.CustomRecognitionRunner = (*AutoSellScanItemRecognition)(nil)
	_ maa.CustomActionRunner      = (*AutoSellItemExecuteItemTaskAction)(nil)
)
