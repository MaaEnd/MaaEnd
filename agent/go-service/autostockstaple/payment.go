package autostockstaple

import (
	"encoding/json"
	"fmt"
	"image"
	"strconv"
	"strings"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const (
	paymentCheckNode = "AutoStockStaplePaymentCheck"
	ownedNode        = "AutoStockStapleGoodsCountValidate"
)

// quote 中的所有数值均来自同一帧的购买弹窗，价格为当前折后单价。
type quote struct {
	Balance, Price, Owned, Selected, Total int64
}

func (q quote) valid() bool {
	// 先验整除再比较商，避免乘积溢出。
	return q.Balance >= 0 && q.Price > 0 && q.Owned >= 0 && q.Selected > 0 && q.Total > 0 &&
		q.Total%q.Price == 0 && q.Total/q.Price == q.Selected
}

// target 返回本次购买数量和是否允许为凑够最后一件而低于保留额。
// 正常情况仍按保留额向下取整；只有余额高于保留额、还能再买且预算不足一件时，
// 才允许买一件穿越保留额，随后由列表扫描的保留额判断停止。
func (q quote) target(limit, reserve int64) (int64, bool) {
	if !q.valid() || reserve <= 0 || q.Balance <= reserve || limit <= q.Owned {
		return 0, false
	}
	affordable := (q.Balance - reserve) / q.Price
	if affordable == 0 {
		if q.Price > q.Balance {
			return 0, false
		}
		return 1, true
	}
	return min(limit-q.Owned, affordable), false
}

// purchasePlan 只存放在当前任务支付复核节点的 attach 中，每次进入 Buy 时整体覆盖。
type purchasePlan struct {
	Goods, Region                          string
	Reserve, Balance, Price, Owned, Target int64
	// AllowReserveOvershoot 仅用于预算不足一件、仍计划买一件穿越保留额的情况。
	AllowReserveOvershoot bool
}

func (p purchasePlan) accepts(q quote, maximum int64) bool {
	if !q.valid() || p.Reserve <= 0 || p.Target <= 0 || p.Balance != q.Balance || p.Price != q.Price || p.Owned != q.Owned ||
		q.Selected > p.Target {
		return false
	}
	if p.AllowReserveOvershoot {
		// 最后一件必须由同一帧证实为单价 1 件、余额够付，且扣款后确实低于保留额。
		return p.Target == 1 && p.Balance > p.Reserve && p.Balance-p.Reserve < p.Price && p.Price <= p.Balance &&
			q.Selected == 1 && q.Total == p.Price && q.Balance-q.Total >= 0 && q.Balance-q.Total < p.Reserve
	}
	if q.Balance-q.Total < p.Reserve {
		return false
	}
	// BetterSliding 可能将计划量截到游戏上限。仅在同帧证实已达上限时接受更小数量。
	return q.Selected == p.Target || q.Selected == maximum
}

func readQuote(ctx *maa.Context, img image.Image, goods string) (quote, error) {
	item, err := ctx.RunRecognition(goods, img)
	if err != nil {
		return quote{}, err
	}
	if item == nil || !item.Hit {
		return quote{}, fmt.Errorf("cannot verify item %s", goods)
	}
	var q quote
	for _, field := range []struct {
		node   string
		digits int
		value  *int64
	}{
		{"AutoStockStapleBalance", 9, &q.Balance},
		{"AutoStockStapleUnitPrice", 9, &q.Price},
		{ownedNode, 18, &q.Owned},
		{"AutoStockStapleSelectedQuantity", 3, &q.Selected},
		{"AutoStockStapleTotalPayment", 9, &q.Total},
	} {
		value, err := readNumber(ctx, img, field.node, field.digits)
		if err != nil {
			return quote{}, fmt.Errorf("%s: %w", field.node, err)
		}
		*field.value = value
	}
	if !q.valid() {
		return quote{}, fmt.Errorf("invalid price %d, quantity %d or payment %d", q.Price, q.Selected, q.Total)
	}
	return q, nil
}

func readNumber(ctx *maa.Context, img image.Image, node string, digits int) (int64, error) {
	detail, err := ctx.RunRecognition(node, img)
	if err != nil {
		return 0, err
	}
	return ocrNumber(detail, digits)
}

func ocrNumber(detail *maa.RecognitionDetail, digits int) (int64, error) {
	if detail == nil || !detail.Hit {
		return 0, fmt.Errorf("OCR missed")
	}
	// Go binding 的 And/Or 子结果不填 Hit。只沿最终 box 寻找唯一的 Best，不回退到 All。
	var best *maa.OCRResult
	var visit func(*maa.RecognitionDetail) bool
	visit = func(d *maa.RecognitionDetail) bool {
		if d.Results != nil && d.Results.Best != nil {
			if ocr, ok := d.Results.Best.AsOCR(); ok {
				if best != nil || len(d.Results.Filtered) > 1 {
					return false
				}
				best = ocr
			}
		}
		for _, child := range d.CombinedResult {
			if child != nil && child.Box == d.Box && !visit(child) {
				return false
			}
		}
		return true
	}
	if !visit(detail) || best == nil {
		return 0, fmt.Errorf("missing or ambiguous OCR result")
	}
	return parseNumber(best.Text, digits)
}

func parseNumber(text string, digits int) (int64, error) {
	s := strings.TrimSpace(text)
	if len(s) == 0 || len(s) > digits || (len(s) > 1 && s[0] == '0') || s[0] < '0' || s[0] > '9' {
		return 0, fmt.Errorf("invalid integer %q", text)
	}
	return strconv.ParseInt(s, 10, 64)
}

var _ maa.CustomRecognitionRunner = &paymentCheck{}

// paymentCheck 只复核确认节点传入的截图，不另外截图或操作界面。
type paymentCheck struct{}

func (r *paymentCheck) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	if ctx == nil || arg == nil || arg.Img == nil {
		return nil, false
	}
	if err := checkPayment(ctx, arg.Img); err != nil {
		log.Warn().Err(err).Str("component", paymentCheckNode).Msg("purchase blocked")
		return nil, false
	}
	return &maa.CustomRecognitionResult{Box: arg.Roi}, true
}

func checkPayment(ctx *maa.Context, img image.Image) error {
	raw, err := ctx.GetNodeJSON(paymentCheckNode)
	if err != nil {
		return err
	}
	var node struct{ Attach struct{ Plan purchasePlan } }
	if err := json.Unmarshal([]byte(raw), &node); err != nil {
		return err
	}
	p := node.Attach.Plan
	if p.Goods == "" || p.Target <= 0 {
		return fmt.Errorf("missing purchase plan")
	}
	region, reserve, err := resolveReserve(ctx)
	if err != nil {
		return err
	}
	if p.Region != region || p.Reserve != reserve {
		return fmt.Errorf("region or reserve changed")
	}
	q, err := readQuote(ctx, img, p.Goods)
	if err != nil {
		return err
	}
	var maximum int64
	if q.Selected < p.Target {
		noSlider, err := ctx.RunRecognition("AutoStockStapleCheckSliding", img)
		if err != nil {
			return err
		}
		if noSlider != nil && noSlider.Hit {
			maximum = 1
		} else {
			maximum, err = readNumber(ctx, img, "AutoStockStapleSliderMaximum", 3)
			if err != nil {
				return fmt.Errorf("cannot verify slider maximum: %w", err)
			}
		}
	}
	if !p.accepts(q, maximum) {
		return fmt.Errorf("payment does not match purchase plan")
	}
	return nil
}
