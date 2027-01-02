package yuanyuanmanor

import (
	"encoding/json"
	"fmt"
	"image"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/iconrecognition"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/maafocus"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const (
	recognizeOrderName = "InnkeepingOrderRecognition"
	decideOrderName    = "InnkeepingOrderDecide"
	resetOrderName     = "InnkeepingReset"
)

const (
	orderDispatchDeadline = 4*time.Minute + 40*time.Second
	orderKitchenCount     = 3
	orderDotCount         = 3
	orderKitchenFull      = orderDotCount
	orderTableCount       = 6
	orderTableSideCount   = 2
)

// orderPhase 是单桌位观察所处的阶段：命中点餐中进入点餐中，命中用餐中进入用餐中；两者都不命中
// 说明点餐已结束，此时进入图标识别把桌上菜品计入剩余数量。
type orderPhase uint8

const (
	// orderPhaseIdle 是尚未观察到任何状态的初始阶段，空桌位停在这里。
	orderPhaseIdle orderPhase = iota
	orderPhaseOrdering
	orderPhaseIcon
	orderPhaseDining
)

// String 返回日志用的阶段名称。
func (p orderPhase) String() string {
	switch p {
	case orderPhaseIdle:
		return "空闲"
	case orderPhaseOrdering:
		return "点餐中"
	case orderPhaseIcon:
		return "图标识别"
	case orderPhaseDining:
		return "用餐中"
	}
	return "unknown"
}

const (
	nodeOrderIdle                 = "InnkeepingOrderIdle"
	nodeOrderPickCard             = "InnkeepingOrderPickCard"
	nodeOrderSwitchKitchen        = "InnkeepingOrderSwitchKitchen"
	nodeOrderSwitchKitchenSuccess = "InnkeepingOrderSwitchKitchenSuccess"
	nodeOrderTableLeftIcon        = "InnkeepingTableLeftIcon"
	nodeOrderTableRightIcon       = "InnkeepingTableRightIcon"
	nodeOrderTableOrdering        = "InnkeepingTableOrdering"
	nodeOrderTableDining          = "InnkeepingTableDining"
	nodeOrderKitchenDotGreen      = "InnkeepingOrderKitchenDotGreen"

	nodeOrderTablePrefix     = "InnkeepingTable"
	nodeOrderKitchenPrefix   = "InnkeepingOrderKitchen"
	nodeOrderInKitchenPrefix = "InnkeepingOrderInKitchen"
	nodeOrderCardPrefix      = "InnkeepingOrderCard"
)

func orderKitchenTabNode(kitchen int) string {
	return fmt.Sprintf("%s%d", nodeOrderKitchenPrefix, kitchen)
}

func orderInKitchenNode(kitchen int) string {
	return fmt.Sprintf("%s%d", nodeOrderInKitchenPrefix, kitchen)
}

func orderDotPositionNode(kitchen, dot int) string {
	return fmt.Sprintf("%s%dDot%dPosition", nodeOrderKitchenPrefix, kitchen, dot)
}

func orderCardNode(card int) string {
	return fmt.Sprintf("%s%d", nodeOrderCardPrefix, card)
}

func orderTableNode(table int, right bool) string {
	side := "Left"
	if right {
		side = "Right"
	}
	return fmt.Sprintf("%s%d%s", nodeOrderTablePrefix, table, side)
}

// orderReading 是 InnkeepingOrderRecognition 写入 Detail、InnkeepingOrderDecide 读回的派单界面观测，
// 只含决策所需信息：当前厨房（0 表示未识别）与各厨房三个 dot 是否为绿色。
type orderReading struct {
	Kitchen int                                    `json:"kitchen"`
	Dots    [orderKitchenCount][orderDotCount]bool `json:"dots"`
}

// orderState 保存派单阶段跨回调的状态：停派计时、各菜品剩余数量、各桌位的三态轮转。
type orderState struct {
	start     time.Time
	started   bool
	expired   bool
	remaining map[string]int
	tables    [orderTableCount]tableWatch
}

// tableWatch 是单个桌位的轮转状态。
type tableWatch struct {
	phase orderPhase
	// read 记录本次「图标识别」中哪一侧已识别过；命中后不再重复识别该侧。
	read [orderTableSideCount]bool
}

var orderDispatch = &orderState{}

// ensure 按当前菜单惰性初始化剩余数量；菜单由 InnkeepingMenuCheckCard 在菜单设定阶段记录。
func (s *orderState) ensure() {
	if s.remaining != nil {
		return
	}
	s.remaining = make(map[string]int, orderTableCount)
	for _, id := range innkeepingState.DishIDs() {
		s.remaining[id] = 0
	}
}

// expire 首次调用开始计时；到达停派时刻后返回 true，且只向用户提示一次。
func (s *orderState) expire(ctx *maa.Context) bool {
	if s.expired {
		return true
	}
	if !s.started {
		s.started = true
		s.start = time.Now()
		s.ensure()
		return false
	}
	if time.Since(s.start) < orderDispatchDeadline {
		return false
	}
	s.expired = true
	log.Info().Str("component", component).Msg("business is ending soon, stop dispatching")
	maafocus.Print(ctx, i18n.T("yuanyuanmanor.order_stop_dispatch"))
	return true
}

// reset 清空一轮经营的全部派单状态。
func (s *orderState) reset() {
	*s = orderState{}
}

// consume 记录桌位上一道被端走的菜品：剩余数量减一，非本次菜单的菜品忽略。
func (s *orderState) consume(id string) {
	left, known := s.remaining[id]
	if !known {
		log.Debug().Str("component", component).Str("itemID", id).Msg("table item is not in the menu, ignore")
		return
	}
	if left > 0 {
		left--
	}
	s.remaining[id] = left
	log.Debug().Str("component", component).Str("itemID", id).Int("remaining", left).Msg("table item served, remaining decreased")
}

// firstUnderstocked 返回菜单顺序中第一道剩余数量不足一道的菜品下标，没有则返回 -1。
func (s *orderState) firstUnderstocked() (string, int) {
	for index, id := range innkeepingState.DishIDs() {
		if s.remaining[id] < 1 {
			return id, index
		}
	}
	return "", -1
}

// observeTables 用整行 OCR 推进各桌位的三态轮转，只在点餐中状态消失后识别该桌图标。
func (s *orderState) observeTables(ctx *maa.Context, img image.Image) {
	ordering := recognizeTableStates(ctx, img, nodeOrderTableOrdering)
	dining := recognizeTableStates(ctx, img, nodeOrderTableDining)
	log.Debug().
		Str("component", component).
		Ints("ordering", orderTableNumbers(ordering)).
		Ints("dining", orderTableNumbers(dining)).
		Msg("table states recognized")
	for table := 1; table <= orderTableCount; table++ {
		s.advance(ctx, img, table, ordering[table-1], dining[table-1])
	}
}

// orderTableNumbers 把各桌位状态转成桌位编号列表，仅用于日志。
func orderTableNumbers(states [orderTableCount]bool) []int {
	var numbers []int
	for table := 1; table <= orderTableCount; table++ {
		if states[table-1] {
			numbers = append(numbers, table)
		}
	}
	return numbers
}

// advance 用整行 OCR 的命中结果推进单个桌位：命中点餐中即进入点餐中，命中用餐中即进入用餐中。
// 两者都不命中说明点餐已结束，此时进入图标识别把桌上菜品计入剩余数量。
func (s *orderState) advance(ctx *maa.Context, img image.Image, table int, ordering, dining bool) {
	watch := &s.tables[table-1]
	switch {
	case ordering:
		if watch.phase == orderPhaseOrdering {
			return
		}
		watch.phase = orderPhaseOrdering
		watch.read = [orderTableSideCount]bool{}
		log.Info().Str("component", component).Int("table", table).Str("phase", watch.phase.String()).Msg("table ordering started")
	case dining:
		if watch.phase == orderPhaseDining {
			return
		}
		if watch.phase == orderPhaseOrdering {
			watch.phase = orderPhaseIcon
			watch.read = [orderTableSideCount]bool{}
			log.Info().Str("component", component).Int("table", table).Str("phase", watch.phase.String()).Msg("table ordering finished")
		}
		if watch.phase == orderPhaseIcon {
			// 点餐中直接跳到用餐中时，进用餐中之前最后试一次。
			s.readTable(ctx, img, table)
		}
		watch.phase = orderPhaseDining
		log.Info().Str("component", component).Int("table", table).Str("phase", watch.phase.String()).Msg("table dining started")
	case watch.phase == orderPhaseOrdering:
		watch.phase = orderPhaseIcon
		watch.read = [orderTableSideCount]bool{}
		log.Info().Str("component", component).Int("table", table).Str("phase", watch.phase.String()).Msg("table ordering finished")
	case watch.phase == orderPhaseIcon:
		if s.readTable(ctx, img, table) {
			watch.phase = orderPhaseDining
			log.Info().Str("component", component).Int("table", table).Str("phase", watch.phase.String()).Msg("table items read")
		}
	}
}

// readTable 识别本桌尚未命中的图标位置，命中即计数并跳过该侧；两侧都已命中返回 true。
func (s *orderState) readTable(ctx *maa.Context, img image.Image, table int) bool {
	watch := &s.tables[table-1]
	for side, done := range watch.read {
		if done {
			continue
		}
		id := readTableItem(ctx, img, table, side)
		if id == "" {
			continue
		}
		watch.read[side] = true
		log.Debug().Str("component", component).Int("table", table).Int("side", side).Str("itemID", id).Msg("table slot gained an item")
		s.consume(id)
	}
	for _, done := range watch.read {
		if !done {
			return false
		}
	}
	return true
}

// readTableItem 读单个桌位一侧的物品图标，没有物品返回空串。
func readTableItem(ctx *maa.Context, img image.Image, table, side int) string {
	right := side == 1
	iconNode := nodeOrderTableLeftIcon
	if right {
		iconNode = nodeOrderTableRightIcon
	}
	roi, err := nodeROI(ctx, orderTableNode(table, right))
	if err != nil {
		return ""
	}
	detail, err := ctx.RunRecognition(iconNode, img, roiOverride(iconNode, roi))
	if err != nil || !detail.Hit {
		return ""
	}
	parsed, err := iconrecognition.NewItemRecognitionDetail(detail)
	if err != nil {
		return ""
	}
	matches, err := parsed.All().Matches()
	if err != nil || len(matches) == 0 {
		return ""
	}
	return matches[0].ItemID
}

// recognizeTableStates 用整行 OCR 节点判断各桌位是否处于该状态：把节点 ROI 在 x 方向均分成
// 六份，OCR 结果框中心落在哪份就属于哪桌。OCR 偶尔把整串文本拆成多个框，此时把同一桌位内
// 相邻的框拼回整串再匹配 expected。
func recognizeTableStates(ctx *maa.Context, img image.Image, nodeName string) [orderTableCount]bool {
	var states [orderTableCount]bool
	param, err := nodeOCRParam(ctx, nodeName)
	if err != nil {
		return states
	}
	detail, err := ctx.RunRecognition(nodeName, img, nil)
	if err != nil || detail.Results == nil {
		return states
	}
	mark := func(box maa.Rect) {
		if index := tableIndexOf(param.ROI, box) - 1; index >= 0 && index < orderTableCount {
			states[index] = true
		}
	}
	for _, result := range detail.Results.Filtered {
		if ocr, ok := result.AsOCR(); ok {
			mark(ocr.Box)
		}
	}
	texts := tableTexts(ocrResults(detail.Results.All), param.Threshold)
	for index, hit := range mergedTableStates(texts, param.ROI, param.Expected) {
		states[index] = states[index] || hit
	}
	return states
}

// ocrResults 取出识别详情里的 OCR 结果。
func ocrResults(results []*maa.RecognitionResult) []*maa.OCRResult {
	ocrs := make([]*maa.OCRResult, 0, len(results))
	for _, result := range results {
		if ocr, ok := result.AsOCR(); ok {
			ocrs = append(ocrs, ocr)
		}
	}
	return ocrs
}

// tableTexts 保留置信度达标且含文字的 OCR 结果；数字与符号不参与拼接。
func tableTexts(ocrs []*maa.OCRResult, threshold float64) []*maa.OCRResult {
	kept := make([]*maa.OCRResult, 0, len(ocrs))
	for _, ocr := range ocrs {
		if passThreshold(ocr.Score, threshold) && hasLetter(ocr.Text) {
			kept = append(kept, ocr)
		}
	}
	return kept
}

// passThreshold 复刻 MaaFramework OCR 的阈值判定：置信度未知（负数）时只在关闭阈值过滤时放行。
func passThreshold(score, threshold float64) bool {
	if score < 0 {
		return threshold <= 0
	}
	return score >= threshold
}

// hasLetter 判断文本是否含文字，用于剔除纯数字与符号的框。
func hasLetter(text string) bool {
	for _, r := range text {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// mergedTableStates 处理 OCR 把整串文本拆成多个框的情况：把节点 ROI 均分成六份，同一桌位内的
// OCR 框按 x 顺序拼起来，拼出的文本命中 expected 时该桌位置为真。
func mergedTableStates(ocrs []*maa.OCRResult, roi maa.Rect, expected []string) [orderTableCount]bool {
	var states [orderTableCount]bool
	columns := make([][]*maa.OCRResult, orderTableCount)
	for _, ocr := range ocrs {
		if index := tableIndexOf(roi, ocr.Box) - 1; index >= 0 && index < orderTableCount {
			columns[index] = append(columns[index], ocr)
		}
	}
	for index, boxes := range columns {
		sort.Slice(boxes, func(i, j int) bool { return boxes[i].Box[0] < boxes[j].Box[0] })
		var text strings.Builder
		for _, box := range boxes {
			text.WriteString(box.Text)
		}
		states[index] = matchesExpected(text.String(), expected)
	}
	return states
}

// matchesExpected 判断文本是否命中 expected 中的任一正则；语义与 MaaFramework 的 OCR 匹配一致（子串匹配）。
func matchesExpected(text string, expected []string) bool {
	for _, pattern := range expected {
		if ok, err := regexp.MatchString(pattern, text); err == nil && ok {
			return true
		}
	}
	return false
}

// tableIndexOf 把识别框中心归到均分后所属的桌位（从 1 开始）。
func tableIndexOf(roi, box maa.Rect) int {
	return (box[0]+box[2]/2-roi[0])*orderTableCount/roi[2] + 1
}

// recognizeOrderKitchens 识别当前选中厨房与各厨房三个队列 dot 的绿色状态。
func recognizeOrderKitchens(ctx *maa.Context, img image.Image) (orderReading, error) {
	var reading orderReading
	for kitchen := 1; kitchen <= orderKitchenCount; kitchen++ {
		if runHit(ctx, img, orderInKitchenNode(kitchen), nil) {
			reading.Kitchen = kitchen
			break
		}
	}
	for kitchen := 1; kitchen <= orderKitchenCount; kitchen++ {
		for dot := 1; dot <= orderDotCount; dot++ {
			roi, err := nodeROI(ctx, orderDotPositionNode(kitchen, dot))
			if err != nil {
				return reading, err
			}
			reading.Dots[kitchen-1][dot-1] = runHit(ctx, img, nodeOrderKitchenDotGreen, roiOverride(nodeOrderKitchenDotGreen, roi))
		}
	}
	return reading, nil
}

// roiOverride 覆写节点的识别 ROI；框架按字段级浅合并，节点其余参数沿用 Pipeline 定义。
func roiOverride(nodeName string, roi maa.Rect) map[string]any {
	return map[string]any{
		nodeName: map[string]any{
			"roi": roi,
		},
	}
}

func runHit(ctx *maa.Context, img image.Image, nodeName string, override map[string]any) bool {
	detail, err := ctx.RunRecognition(nodeName, img, override)
	if err != nil || detail == nil {
		log.Debug().Err(err).Str("component", component).Str("node", nodeName).Msg("node recognition failed")
		return false
	}
	return detail.Hit
}

// OrderRecognition 每轮派单循环识别桌位与厨房队列；无论识别结果如何都返回成功，识别结果经 Detail 交给决策。
type OrderRecognition struct{}

var _ maa.CustomRecognitionRunner = &OrderRecognition{}

// Run 更新菜品剩余数量并把厨房观测写入 Detail；到达停派时刻后不再做任何识别。
func (r *OrderRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	if ctx == nil || arg == nil || arg.Img == nil {
		log.Error().Str("component", component).Msg("order recognition context, arg or image is nil")
		return nil, false
	}

	if orderDispatch.expire(ctx) {
		return &maa.CustomRecognitionResult{Box: arg.Roi}, true
	}

	orderDispatch.observeTables(ctx, arg.Img)

	reading, err := recognizeOrderKitchens(ctx, arg.Img)
	if err != nil {
		log.Warn().Err(err).Str("component", component).Msg("failed to read kitchen queue state")
	}

	detailBytes, err := json.Marshal(reading)
	if err != nil {
		log.Error().Err(err).Str("component", component).Msg("failed to marshal order reading")
		return &maa.CustomRecognitionResult{Box: arg.Roi}, true
	}

	return &maa.CustomRecognitionResult{Box: arg.Roi, Detail: string(detailBytes)}, true
}

// OrderDecideAction 用 InnkeepingOrderRecognition 的观测决定下一步：先切到队列最短的厨房，再做一道菜，否则等待。
type OrderDecideAction struct{}

var _ maa.CustomActionRunner = &OrderDecideAction{}

// Run 覆写目标节点并通过 next 派发执行节点；计时结束后永远派发等待。
func (a *OrderDecideAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	if ctx == nil || arg == nil {
		log.Error().Str("component", component).Msg("order decide context or arg is nil")
		return false
	}

	if orderDispatch.expired {
		return orderIdle(ctx, arg.CurrentTaskName)
	}

	reading, ok := parseOrderReading(arg.RecognitionDetail)
	if !ok {
		log.Error().Str("component", component).Msg("failed to parse order reading")
		return orderIdle(ctx, arg.CurrentTaskName)
	}

	orderDispatch.ensure()
	current := reading.Kitchen
	if current < 1 || current > orderKitchenCount {
		log.Warn().Str("component", component).Msg("current kitchen unrecognized, skip dispatch")
		return orderIdle(ctx, arg.CurrentTaskName)
	}

	if target := orderLeastGreenKitchen(reading.Dots); target != current &&
		orderGreenCount(reading.Dots[target-1]) < orderGreenCount(reading.Dots[current-1]) {
		return orderSwitchKitchen(ctx, arg.CurrentTaskName, target)
	}

	if dish, index := orderDispatch.firstUnderstocked(); index >= 0 && orderGreenCount(reading.Dots[current-1]) < orderKitchenFull {
		return orderPickCard(ctx, arg.CurrentTaskName, dish, index)
	}

	return orderIdle(ctx, arg.CurrentTaskName)
}

func parseOrderReading(detail *maa.RecognitionDetail) (orderReading, bool) {
	detailJSON := unwrapCustomDetail(detail)
	if detailJSON == "" {
		return orderReading{}, false
	}
	var reading orderReading
	if err := json.Unmarshal([]byte(detailJSON), &reading); err != nil {
		log.Error().Err(err).Str("component", component).Msg("failed to unmarshal order reading")
		return orderReading{}, false
	}
	return reading, true
}

func orderGreenCount(dots [orderDotCount]bool) int {
	count := 0
	for _, green := range dots {
		if green {
			count++
		}
	}
	return count
}

// orderLeastGreenKitchen 返回队列最短的厨房编号（从 1 开始），数量相同时取靠前者。
func orderLeastGreenKitchen(dots [orderKitchenCount][orderDotCount]bool) int {
	least := 1
	for kitchen := 2; kitchen <= orderKitchenCount; kitchen++ {
		if orderGreenCount(dots[kitchen-1]) < orderGreenCount(dots[least-1]) {
			least = kitchen
		}
	}
	return least
}

func orderPickCard(ctx *maa.Context, currentNode, dish string, index int) bool {
	card := index + 1
	if err := ctx.OverridePipeline(map[string]any{
		nodeOrderPickCard: map[string]any{
			"all_of": []string{orderCardNode(card)},
		},
	}); err != nil {
		log.Error().Err(err).Str("component", component).Int("card", card).Msg("failed to override pick card node")
		return false
	}
	orderDispatch.remaining[dish]++
	if err := ctx.OverrideNext(currentNode, []maa.NextItem{{Name: nodeOrderPickCard}}); err != nil {
		log.Error().Err(err).Str("component", component).Msg("failed to route pick card")
		return false
	}
	log.Info().
		Str("component", component).
		Str("dish", dish).
		Int("card", card).
		Int("remaining", orderDispatch.remaining[dish]).
		Msg("dispatch dish")
	return true
}

func orderSwitchKitchen(ctx *maa.Context, currentNode string, kitchen int) bool {
	if err := ctx.OverridePipeline(map[string]any{
		nodeOrderSwitchKitchen: map[string]any{
			"all_of": []string{orderKitchenTabNode(kitchen)},
		},
		nodeOrderSwitchKitchenSuccess: map[string]any{
			"all_of": []string{orderInKitchenNode(kitchen)},
		},
	}); err != nil {
		log.Error().Err(err).Str("component", component).Int("kitchen", kitchen).Msg("failed to override switch kitchen nodes")
		return false
	}
	if err := ctx.OverrideNext(currentNode, []maa.NextItem{{Name: nodeOrderSwitchKitchen}}); err != nil {
		log.Error().Err(err).Str("component", component).Msg("failed to route switch kitchen")
		return false
	}
	log.Info().Str("component", component).Int("kitchen", kitchen).Msg("dispatch kitchen switch")
	return true
}

func orderIdle(ctx *maa.Context, currentNode string) bool {
	if err := ctx.OverrideNext(currentNode, []maa.NextItem{{Name: nodeOrderIdle}}); err != nil {
		log.Error().Err(err).Str("component", component).Msg("failed to route order idle")
		return false
	}
	return true
}

// OrderResetAction 在一轮经营结束时清空派单状态、停派计时与菜单状态。
type OrderResetAction struct{}

var _ maa.CustomActionRunner = &OrderResetAction{}

// Run 清空全部经营状态，为下一轮经营重新开始。
func (a *OrderResetAction) Run(_ *maa.Context, _ *maa.CustomActionArg) bool {
	orderDispatch.reset()
	innkeepingState.reset()
	log.Info().Str("component", component).Msg("innkeeping state reset")
	return true
}
