package autostockstaple

import (
	"errors"
	"image"
	"reflect"
	"testing"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

func TestPurchaseTarget(t *testing.T) {
	const unlimited = 999999999999999999
	for _, tc := range []struct {
		name                                        string
		balance, reserve, price, limit, owned, want int64
	}{
		{"below", 8999999, 9000000, 600000, 100, 0, 0},
		{"equal", 9000000, 9000000, 600000, 100, 0, 0},
		{"issue5442", 9010000, 9000000, 600000, 100, 0, 0},
		{"short", 16476363, 16176364, 300000, unlimited, 1270, 0},
		{"one", 16476363, 16176363, 300000, unlimited, 1270, 1},
		{"discount", 16476363, 15876363, 300000, unlimited, 1270, 2},
		{"below full", 16476363, 10476364, 300000, unlimited, 1270, 19},
		{"full", 16476363, 10476363, 300000, unlimited, 1270, 20},
		{"owned limit", 16476363, 9000000, 300000, 1272, 1270, 2},
		{"already full", 16476363, 9000000, 300000, 1270, 1270, 0},
		{"excess", 16476363, 9000000, 300000, 1270, 1271, 0},
		{"no slider", 16476363, 4476363, 12000000, 1, 0, 1},
		{"no slider short", 16476363, 4476364, 12000000, 1, 0, 0},
		{"no reserve read", 16476363, 0, 300000, unlimited, 0, 0},
		{"zero price", 16476363, 9000000, 0, unlimited, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := quote{Balance: tc.balance, Price: tc.price, Owned: tc.owned, Selected: 1, Total: tc.price}
			if got := q.target(tc.limit, tc.reserve); got != tc.want {
				t.Fatalf("target = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestPaymentCheck(t *testing.T) {
	p := purchasePlan{Goods: "AutoStockStapleGoodsWulingArtificingCatalyst", Region: "AutoStockTargetCompareWuling", Reserve: 9000000, Balance: 16476363, Price: 300000, Owned: 1270, Target: 24}
	for _, tc := range []struct {
		name                     string
		selected, total, maximum int64
		ok                       bool
	}{
		{"exact", 24, 7200000, 0, true},
		{"game cap", 20, 6000000, 20, true},
		{"no slider", 1, 300000, 1, true},
		{"max unknown", 20, 6000000, 0, false},
		{"wrong quantity", 19, 5700000, 20, false},
		{"over budget", 25, 7500000, 25, false},
		{"stale total", 20, 300000, 20, false},
		{"zero", 0, 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := quote{Balance: p.Balance, Price: p.Price, Owned: p.Owned, Selected: tc.selected, Total: tc.total}
			if got := p.accepts(q, tc.maximum); got != tc.ok {
				t.Fatalf("accepts = %t, want %t", got, tc.ok)
			}
		})
	}
	q := quote{Balance: p.Balance, Price: p.Price, Owned: p.Owned, Selected: 20, Total: 6000000}
	for _, mutate := range []func(*purchasePlan){
		func(p *purchasePlan) { p.Target = 0 },
		func(p *purchasePlan) { p.Target = 1 },
		func(p *purchasePlan) { p.Owned++ },
		func(p *purchasePlan) { p.Balance++ },
		func(p *purchasePlan) { p.Price++ },
		func(p *purchasePlan) { p.Reserve = 10476364 },
	} {
		stale := p
		mutate(&stale)
		if stale.accepts(q, 20) {
			t.Errorf("accepted stale or unsafe plan %+v", stale)
		}
	}
}

func TestConsecutivePurchases(t *testing.T) {
	first := quote{Balance: 16476363, Price: 120000, Owned: 103, Selected: 15, Total: 1800000}
	if got := min(first.target(10000, 9000000), 15); got != 15 {
		t.Fatalf("first target = %d", got)
	}
	second := quote{Balance: first.Balance - first.Total, Price: 300000, Owned: 1270, Selected: 1, Total: 300000}
	got := second.target(10000, 9000000)
	if got != 18 || second.Balance-got*second.Price != 9276363 {
		t.Fatalf("second target = %d", got)
	}
}

func TestStrictNumbers(t *testing.T) {
	for _, s := range []string{"", "-1", "+1", "1.5", "1万", "12 34", "1,000", "003", "10%", "9999999999", "9223372036854775808"} {
		if _, err := parseNumber(s, 9); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
	if v, err := parseNumber("999999999999999999", 18); err != nil || v != 999999999999999999 {
		t.Fatalf("limit: %d %v", v, err)
	}
	for _, expr := range []string{"20 >= {AutoStockStapleGoodsCountValidate}", "1.2 > {item}", "abc1 > {item}", "-1 > {item}", "1 > {item} + {other}", "1 > {item} junk", "9999999999999999999 > {item}"} {
		if _, _, err := parseValidatorExpression(expr); err == nil {
			t.Errorf("accepted %q", expr)
		}
	}
	for _, d := range []*maa.RecognitionDetail{nil, {}, {Hit: true, Results: &maa.RecognitionResults{All: []*maa.RecognitionResult{{}}}}} {
		if _, err := ocrNumber(d, 9); err == nil {
			t.Error("accepted unverified OCR")
		}
	}
}

func TestBuyRoutes(t *testing.T) {
	const buy = "AutoStockStapleQuantityControlKunstTubeBuy"
	for _, target := range []int64{2, 0, 1} {
		patch := buildQuantityControlOverride(buy, defaultSlidingNodeName, purchasePlan{Target: target})
		want := []string{"AutoStockStapleCheckSliding", defaultSlidingNodeName}
		if target == 0 {
			want = []string{"AutoStockStapleCancelBuy"}
		}
		if got := patch[buy].(map[string]any)["next"]; !reflect.DeepEqual(got, want) {
			t.Fatalf("route = %v, want %v", got, want)
		}
		slider := patch[defaultSlidingNodeName].(map[string]any)
		if slider["enabled"] != (target > 0) || slider["attach"].(map[string]any)["TargetQuantity"] != target {
			t.Fatalf("stale slider: %v", slider)
		}
		if got := patch["AutoStockStapleCancelBuy"].(map[string]any)["next"]; !reflect.DeepEqual(got, []string{"[JumpBack]AutoStockStapleQuantityControlKunstTubeRemoveFilter", "AutoStockStapleQuantityControlCloseBuyWindow"}) {
			t.Fatalf("cancel = %v", got)
		}
	}
}

type failedCapture struct{}

func (failedCapture) PostScreencap() (*maa.Job, error) { return nil, errors.New("disconnected") }
func (failedCapture) CacheImage() (image.Image, error) {
	panic("failed capture must never read the previous image")
}

func TestCaptureFailure(t *testing.T) {
	if img, err := captureCurrentImage(failedCapture{}); img != nil || err == nil {
		t.Fatal("accepted failed capture")
	}
}

type regionStub struct {
	region string
	expr   string
}

func (s regionStub) GetAnchor(name string) (string, error) {
	if name != "AutoStockStapleReserve" {
		return "", errors.New("unexpected anchor")
	}
	return s.region, nil
}

func (s regionStub) GetNodeJSON(name string) (string, error) {
	if name != s.region || s.expr == "" {
		return "", errors.New("missing region")
	}
	return `{"recognition":{"param":{"custom_recognition_param":{"expression":"` + s.expr + `"}}}}`, nil
}

func TestRegionalReserve(t *testing.T) {
	const wuling = "AutoStockTargetCompareWuling"
	const valley = "AutoStockTargetCompareValleyIV"
	for _, tc := range []struct {
		region, expr string
		want         int64
	}{
		{wuling, "9000000>={AutoStockCurrentStockBill}", 9000000},
		{valley, "240000>= {AutoStockCurrentStockBill}", 240000},
		{wuling, "9000000>{AutoStockCurrentStockBill}", 9000000},
		{valley, "240000> {AutoStockCurrentStockBill}", 240000},
		{wuling, "999999999 > {AutoStockCurrentStockBill}", 999999999},
		{wuling, "", 0},
		{"", "9000000>{AutoStockCurrentStockBill}", 0},
		{wuling, "0 > {AutoStockCurrentStockBill}", 0},
		{valley, "239999 > {AutoStockCurrentStockBill}", 0},
		{valley, "1000000000 > {AutoStockCurrentStockBill}", 0},
		{wuling, "9000000 > {AutoStockStapleGoodsCountValidate}", 0},
		{wuling, "{ReserveWuling}>{AutoStockCurrentStockBill}", 0},
	} {
		region, got, err := resolveReserve(regionStub{tc.region, tc.expr})
		if (err != nil) != (tc.want == 0) || got != tc.want || err == nil && region != tc.region {
			t.Errorf("resolve %s %q = %s, %d, %v", tc.region, tc.expr, region, got, err)
		}
	}
}
