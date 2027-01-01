package dijiangrewards

import (
	"fmt"
	"slices"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const (
	growthComponent = "GrowthChamberLowestStockRecognition"
	growthSeed      = "GrowthChamberCheckSeedNotEmpty"
	growthPlant     = "GrowthChamberCheckPlantNotEmpty"
)

var _ maa.CustomRecognitionRunner = &GrowthChamberLowestStockRecognition{}

// GrowthChamberLowestStockRecognition 在游戏已按拥有数量升序排列的列表中选择首个可用目标。
type GrowthChamberLowestStockRecognition struct{}

// Run 只识别当前帧，返回材料名框供 Pipeline 点击。尝试记录随任务上下文隔离。
func (*GrowthChamberLowestStockRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	if ctx == nil || arg == nil || arg.Img == nil {
		return nil, false
	}
	result, err := recognizeGrowthTarget(ctx, arg)
	if err != nil {
		log.Error().Err(err).Str("component", growthComponent).Msg("failed to select growth target")
		return nil, false
	}
	return result, result != nil
}

func recognizeGrowthTarget(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, error) {
	phase, err := ctx.GetAnchor("GrowthChamberSelectionPhase")
	if err != nil {
		return nil, err
	}
	node, err := ctx.GetNode(arg.CurrentTaskName)
	if err != nil {
		return nil, err
	}
	extract, err := ctx.GetNode("GrowthChamberSeedExtract")
	if err != nil {
		return nil, err
	}
	names, err := ctx.RunRecognition("GrowthChamberSelectTarget", arg.Img)
	if err != nil || !names.Hit || names.Results == nil {
		return nil, err
	}
	history, _ := node.Attach["tried"].([]any)
	var tried []string
	for _, name := range history {
		if text, ok := name.(string); ok {
			tried = append(tried, text)
		}
	}
	var rows []maa.OCRResult
	for _, result := range names.Results.Filtered {
		if ocr, ok := result.AsOCR(); ok {
			rows = append(rows, *ocr)
		}
	}

	plantMaxWidth, _ := node.Attach["plant_max_base_width"].(float64)
	check := func(name string, box maa.Rect) (bool, error) {
		box = growthCountBaseBox(name, box, int(plantMaxWidth))
		detail, err := ctx.RunRecognition(name, arg.Img, map[string]any{name: map[string]any{"roi": box}})
		return detail != nil && detail.Hit, err
	}
	target, err := selectGrowthTarget(rows, phase, tried, extract.Enabled == nil || *extract.Enabled, check)
	if err != nil || target.Text == "" {
		return nil, err
	}
	err = ctx.OverridePipeline(map[string]any{
		arg.CurrentTaskName: map[string]any{"attach": map[string]any{"tried": target.tried}},
	})
	return &maa.CustomRecognitionResult{Box: target.Box, Detail: target.Text}, err
}

// 仅限制本体识别的基准框，避免长材料名使数量框覆盖基核图标。框架随后应用 roi_offset。
func growthCountBaseBox(name string, box maa.Rect, plantMaxWidth int) maa.Rect {
	if name == growthPlant && plantMaxWidth > 0 {
		box[2] = min(box[2], plantMaxWidth)
	}
	return box
}

type growthTarget struct {
	maa.OCRResult
	tried []string
}

func selectGrowthTarget(rows []maa.OCRResult, phase string, tried []string, extract bool, check func(string, maa.Rect) (bool, error)) (growthTarget, error) {
	var pending string
	switch phase {
	case "GrowthChamberGrow", "GrowthChamberGrowConfirm":
		tried = nil
	case "GrowthChamberSeedExtractClose":
		// 提取会重排列表。只找刚提取的材料，跨页也不能换目标或再次提取。
		if len(tried) == 0 {
			return growthTarget{}, fmt.Errorf("missing extracted growth target")
		}
		pending = tried[len(tried)-1]
	case "GrowthChamberNoMaterials", "GrowthChamberGrowExit", "GrowthChamberReturnGrowView":
		// 缺料或未确认提取成功就返回了列表，本轮跳过已尝试的材料。
	default:
		return growthTarget{}, fmt.Errorf("unexpected growth selection phase %q", phase)
	}
	for _, row := range rows {
		if pending != "" && row.Text != pending {
			continue
		}
		if pending == "" && slices.Contains(tried, row.Text) {
			continue
		}
		hit, err := check(growthSeed, row.Box)
		if err == nil && !hit && extract && pending == "" {
			hit, err = check(growthPlant, row.Box)
		}
		if err != nil {
			return growthTarget{}, err
		}
		if !hit {
			continue
		}
		if pending == "" {
			tried = append(tried, row.Text)
		}
		// 数量框紧贴行底，翻页后轻微滑动就可能点到行间空隙。
		return growthTarget{OCRResult: row, tried: tried}, nil
	}
	return growthTarget{}, nil
}
