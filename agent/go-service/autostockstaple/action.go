package autostockstaple

import (
	"encoding/json"
	"fmt"
	"image"
	"regexp"
	"strings"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const (
	autoStockStapleQuantityActionName = "AutoStockStapleQuantityControlAction"
	defaultSlidingNodeName            = "AutoStockStapleBetterSliding"
)

var validatorExpressionPattern = regexp.MustCompile(`^([0-9]{1,18})\s*(>=?)\s*\{([A-Za-z0-9_]+)\}$`)

var _ maa.CustomActionRunner = &QuantityControlAction{}

type quantityControlActionParam struct {
	ItemName      string `json:"item_name"`
	ValidatorNode string `json:"validator_node,omitempty"`
	SlidingNode   string `json:"sliding_node,omitempty"`
}

type quantityValidatorNode struct {
	Recognition struct {
		Param struct {
			CustomRecognitionParam struct {
				Expression string `json:"expression"`
			} `json:"custom_recognition_param"`
		} `json:"param"`
	} `json:"recognition"`
}

// QuantityControlAction 在购买弹窗中计算持有缺口和保留调度券后可买的数量，预算不足一件时允许最后一件穿越保留额。
type QuantityControlAction struct{}

// Run 为当前商品更新滑条、支付复核及取消分支。读数失败也必须覆盖上一笔计划。
func (a *QuantityControlAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	if ctx == nil || arg == nil || !strings.HasPrefix(arg.CurrentTaskName, "AutoStockStapleQuantityControl") || !strings.HasSuffix(arg.CurrentTaskName, "Buy") {
		return false
	}

	param, err := parseQuantityControlActionParam(arg.CustomActionParam)
	if err != nil {
		log.Error().Err(err).Str("component", autoStockStapleQuantityActionName).Msg("invalid action parameters")
		return false
	}
	if param.SlidingNode == "" {
		param.SlidingNode = defaultSlidingNodeName
	}
	if param.ValidatorNode == "" {
		param.ValidatorNode = buildValidatorNodeName(param.ItemName)
	}

	plan, err := planPurchase(ctx, param.ValidatorNode)
	if err != nil {
		log.Warn().Err(err).Str("component", autoStockStapleQuantityActionName).Str("item_name", param.ItemName).Msg("cancel purchase: cannot verify budget")
		plan = purchasePlan{}
	}
	if err := ctx.OverridePipeline(buildQuantityControlOverride(arg.CurrentTaskName, param.SlidingNode, plan)); err != nil {
		log.Error().Err(err).Str("component", autoStockStapleQuantityActionName).Msg("cannot set purchase plan")
		return false
	}
	log.Info().Str("component", autoStockStapleQuantityActionName).Str("item_name", param.ItemName).
		Int64("balance", plan.Balance).Int64("reserve", plan.Reserve).Int64("price", plan.Price).
		Int64("current_count", plan.Owned).Int64("target", plan.Target).
		Bool("allow_reserve_overshoot", plan.AllowReserveOvershoot).
		Int64("expected_balance_after", plan.Balance-plan.Price*plan.Target).Msg("purchase plan resolved")
	return true
}

func planPurchase(ctx *maa.Context, validator string) (purchasePlan, error) {
	limit, countNode, err := resolveValidatorSpec(ctx, validator)
	if err != nil {
		return purchasePlan{}, err
	}
	if countNode != ownedNode || !strings.HasSuffix(validator, "Validate") {
		return purchasePlan{}, fmt.Errorf("unexpected stock validator %q: %s", validator, countNode)
	}
	region, reserve, err := resolveReserve(ctx)
	if err != nil {
		return purchasePlan{}, err
	}

	tasker := ctx.GetTasker()
	if tasker == nil {
		return purchasePlan{}, fmt.Errorf("tasker is nil")
	}
	ctrl := tasker.GetController()
	if ctrl == nil {
		return purchasePlan{}, fmt.Errorf("controller is nil")
	}
	img, err := captureCurrentImage(ctrl)
	if err != nil {
		return purchasePlan{}, err
	}

	goods := strings.TrimSuffix(validator, "Validate")
	q, err := readQuote(ctx, img, goods)
	if err != nil {
		return purchasePlan{}, err
	}
	target, allowReserveOvershoot := q.target(limit, reserve)
	return purchasePlan{
		Goods: goods, Region: region, Reserve: reserve, Balance: q.Balance, Price: q.Price, Owned: q.Owned,
		Target: target, AllowReserveOvershoot: allowReserveOvershoot,
	}, nil
}

func buildQuantityControlOverride(buy, slidingNode string, plan purchasePlan) map[string]any {
	next := []string{"AutoStockStapleCheckSliding", slidingNode}
	if plan.Target <= 0 {
		next = []string{"AutoStockStapleCancelBuy"}
	}
	return map[string]any{
		buy: map[string]any{"next": next},
		"AutoStockStapleCancelBuy": map[string]any{"next": []string{
			"[JumpBack]" + strings.TrimSuffix(buy, "Buy") + "RemoveFilter",
			"AutoStockStapleQuantityControlCloseBuyWindow",
		}},
		paymentCheckNode: map[string]any{"attach": map[string]any{"Plan": plan}},
		slidingNode: map[string]any{
			"enabled": plan.Target > 0,
			"attach":  map[string]any{"TargetQuantity": plan.Target},
		},
	}
}

func parseQuantityControlActionParam(raw string) (*quantityControlActionParam, error) {
	var param quantityControlActionParam
	if err := json.Unmarshal([]byte(raw), &param); err != nil {
		return nil, err
	}

	param.ItemName = strings.TrimSpace(param.ItemName)
	param.ValidatorNode = strings.TrimSpace(param.ValidatorNode)
	param.SlidingNode = strings.TrimSpace(param.SlidingNode)

	if param.ItemName == "" && param.ValidatorNode == "" {
		return nil, fmt.Errorf("item_name or validator_node is required")
	}

	return &param, nil
}

func buildValidatorNodeName(itemName string) string {
	parts := strings.FieldsFunc(strings.TrimSpace(itemName), func(r rune) bool {
		return r == '_' || r == '-' || r == ' '
	})
	if len(parts) == 0 {
		return ""
	}

	var builder strings.Builder
	builder.WriteString("AutoStockStapleGoods")
	for _, part := range parts {
		if part == "" {
			continue
		}
		builder.WriteString(strings.ToUpper(part[:1]))
		if len(part) > 1 {
			builder.WriteString(part[1:])
		}
	}
	builder.WriteString("Validate")
	return builder.String()
}

type validatorContext interface {
	GetNodeJSON(string) (string, error)
	GetAnchor(string) (string, error)
}

func resolveReserve(ctx validatorContext) (string, int64, error) {
	region, err := ctx.GetAnchor("AutoStockStapleReserve")
	if err != nil {
		return "", 0, err
	}
	if region != "AutoStockTargetCompareValleyIV" && region != "AutoStockTargetCompareWuling" {
		return "", 0, fmt.Errorf("unexpected reserve anchor %q", region)
	}
	reserve, node, err := resolveValidatorSpec(ctx, region)
	if err != nil {
		return "", 0, err
	}
	if node != "AutoStockCurrentStockBill" || reserve < 240000 || reserve > 999999999 {
		return "", 0, fmt.Errorf("invalid reserve for %s: %d > {%s}", region, reserve, node)
	}
	return region, reserve, nil
}

func resolveValidatorSpec(ctx validatorContext, validatorNode string) (int64, string, error) {
	raw, err := ctx.GetNodeJSON(validatorNode)
	if err != nil {
		return 0, "", err
	}
	var node quantityValidatorNode
	if err := json.Unmarshal([]byte(raw), &node); err != nil {
		return 0, "", err
	}
	return parseValidatorExpression(node.Recognition.Param.CustomRecognitionParam.Expression)
}

func parseValidatorExpression(expression string) (int64, string, error) {
	matches := validatorExpressionPattern.FindStringSubmatch(strings.TrimSpace(expression))
	if len(matches) != 4 || (matches[2] == ">=" && matches[3] != "AutoStockCurrentStockBill") {
		return 0, "", fmt.Errorf("invalid threshold expression %q", expression)
	}
	threshold, err := parseNumber(matches[1], 18)
	return threshold, matches[3], err
}

type screenController interface {
	PostScreencap() (*maa.Job, error)
	CacheImage() (image.Image, error)
}

func captureCurrentImage(controller screenController) (image.Image, error) {
	job, err := controller.PostScreencap()
	if err != nil {
		return nil, err
	}
	if job == nil || !job.Wait().Success() {
		return nil, fmt.Errorf("screencap failed")
	}
	img, err := controller.CacheImage()
	if err != nil {
		return nil, err
	}
	if img == nil {
		return nil, fmt.Errorf("cached image is nil")
	}
	return img, nil
}
