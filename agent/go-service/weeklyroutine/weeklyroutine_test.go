package weeklyroutine

import (
	"image"
	"image/color"
	"testing"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

func TestMatchFixedTask(t *testing.T) {
	tests := []struct {
		title string
		want  FixedTaskID
		ok    bool
	}{
		{"在帝江号上向干员赠送10次礼物", TaskGiftOperator, true},
		{"在物资调度系统中，累计购买1次弹性物资", TaskBuyElasticGoods, true},
		{"累计击败150个敌人", TaskDefeatEnemies, true},
		{"清理15次能量淤积点", TaskClearEnergySiltation, true},
		{"累计触发100次物理异常/法术爆发/法术异常效果", TaskTriggerAnomaly, true},
		{"于信用交易所累计购买15次商品", TaskCreditShop, true},
		{"累计登录3天", TaskLoginDays, true},
		{"累计消耗1500点理智", TaskConsumeSanity, true},
		// Minor OCR noise
		{"累计击败150个敌入", TaskDefeatEnemies, true},
		// Current-event x5 tasks should not match fixed tasks
		{"在「“幸运萝卜”的妙趣游乐」中，参与1次「环带斗牌」对局（含训练模式）", "", false},
		{"在「战争回响」中，通关任意1关", "", false},
	}

	for _, tc := range tests {
		spec, ok := matchFixedTask(tc.title)
		if ok != tc.ok || (ok && spec.ID != tc.want) {
			t.Errorf("matchFixedTask(%q) = (%q, %v), want (%q, %v)", tc.title, spec.ID, ok, tc.want, tc.ok)
		}
	}
}

func TestParseFraction(t *testing.T) {
	tests := []struct {
		text      string
		done, tot int
		ok        bool
	}{
		{"23/150", 23, 150, true},
		{"0 / 15", 0, 15, true},
		{"400/1500", 400, 1500, true},
		{"10/10", 10, 10, true},
		{"进行中", 0, 0, false},
	}
	for _, tc := range tests {
		d, tot, ok := parseFraction(tc.text)
		if ok != tc.ok || d != tc.done || tot != tc.tot {
			t.Errorf("parseFraction(%q) = (%d, %d, %v), want (%d, %d, %v)", tc.text, d, tot, ok, tc.done, tc.tot, tc.ok)
		}
	}
}

func TestDetectWhiteCardBandsExcludesGrayAndClippedCards(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	darkBg := color.RGBA{25, 25, 25, 255}
	whiteCard := color.RGBA{238, 236, 237, 255}
	grayCard := color.RGBA{62, 60, 61, 255}
	darkText := color.RGBA{50, 50, 50, 255}

	fillRect := func(x1, y1, x2, y2 int, c color.RGBA) {
		for y := y1; y <= y2; y++ {
			for x := x1; x <= x2; x++ {
				img.SetRGBA(x, y, c)
			}
		}
	}

	fillRect(0, 0, 1279, 719, darkBg)
	// Top clipped white card (height 15 < 62 -> skipped)
	fillRect(762, 200, 1245, 214, whiteCard)
	// Full white card 1 (height 69) with a 2px dark text stripe inside (must stay 1 band)
	fillRect(762, 222, 1245, 290, whiteCard)
	fillRect(880, 250, 1120, 251, darkText)
	// Full white card 2 (height 69)
	fillRect(762, 298, 1245, 366, whiteCard)
	// Completed gray card (must be ignored)
	fillRect(762, 375, 1245, 443, grayCard)
	// Bottom partially clipped white card (height 58 < 62, progress row could be cut off -> skipped)
	fillRect(762, 543, 1245, 600, whiteCard)

	bands := detectWhiteCardBands(img)
	if len(bands) != 2 {
		t.Fatalf("expected 2 white card bands, got %d: %+v", len(bands), bands)
	}
	if bands[0].Top != 222 || bands[0].Bottom != 290 {
		t.Errorf("unexpected band[0]: %+v", bands[0])
	}
	if bands[1].Top != 298 || bands[1].Bottom != 366 {
		t.Errorf("unexpected band[1]: %+v", bands[1])
	}
}

func TestMatchCardsOnScreenMultiLineAndProgress(t *testing.T) {
	bands := []cardBand{
		{Top: 354, Bottom: 422},
		{Top: 430, Bottom: 498},
	}
	titles := []ocrItem{
		{Text: "累计击败150个敌人", Box: maa.Rect{885, 376, 117, 13}},
		{Text: "累计触发100次物理异常/法术爆发", Box: maa.Rect{885, 442, 230, 14}},
		{Text: "/法术异常效果", Box: maa.Rect{885, 460, 100, 14}},
	}
	progress := []ocrItem{
		{Text: "23/150", Box: maa.Rect{1011, 405, 43, 10}},
		{Text: "23/100", Box: maa.Rect{1011, 481, 43, 10}},
	}

	matched, unmatched := matchCardsOnScreen(bands, titles, progress)
	if len(unmatched) != 0 {
		t.Fatalf("unexpected unmatched: %v", unmatched)
	}
	if len(matched) != 2 {
		t.Fatalf("expected 2 matched, got %d", len(matched))
	}
	if matched[0].Spec.ID != TaskDefeatEnemies || matched[0].Done != 23 || matched[0].Total != 150 || !matched[0].ProgressValid {
		t.Errorf("unexpected matched[0]: %+v", matched[0])
	}
	if matched[1].Spec.ID != TaskTriggerAnomaly || matched[1].Done != 23 || matched[1].Total != 100 || !matched[1].ProgressValid {
		t.Errorf("unexpected matched[1]: %+v", matched[1])
	}
}

func TestBuildGapPlanPrioritiesAndMergedEssenceRuns(t *testing.T) {
	makeObs := func(id FixedTaskID, done, total int) ObservedTask {
		spec, _ := specByID(id)
		return ObservedTask{Spec: spec, Done: done, Total: total, ProgressValid: true}
	}

	// Case 1: Screenshot scenario — current=3, gap=7. Gift(2) & Elastic(1) completed (absent from white cards).
	// Uncompleted: Enemies(23/150 -> 7 runs), Anomaly(23/100), Sanity(400/1500), Login(2/3), Essence(0/15 -> 15 runs), Credit(3/15).
	obs1 := map[FixedTaskID]ObservedTask{
		TaskDefeatEnemies:        makeObs(TaskDefeatEnemies, 23, 150),
		TaskTriggerAnomaly:       makeObs(TaskTriggerAnomaly, 23, 100),
		TaskConsumeSanity:        makeObs(TaskConsumeSanity, 400, 1500),
		TaskLoginDays:            makeObs(TaskLoginDays, 2, 3),
		TaskClearEnergySiltation: makeObs(TaskClearEnergySiltation, 0, 15),
		TaskCreditShop:           makeObs(TaskCreditShop, 3, 15),
	}
	plan1 := BuildGapPlan(3, obs1)
	if plan1.Gap != 7 {
		t.Fatalf("plan1 gap = %d, want 7", plan1.Gap)
	}
	if len(plan1.Steps) != 3 {
		t.Fatalf("plan1 steps = %d, want 3: %+v", len(plan1.Steps), plan1.Steps)
	}
	// Step 0: merged AutoEssence for max(7, 15) = 15 runs covering enemies(+2) + essence(+1) = +3
	if plan1.Steps[0].Kind != "auto_essence" || plan1.Steps[0].AutoEssenceRuns != 15 || plan1.Steps[0].ExpectedPoints != 3 {
		t.Errorf("unexpected plan1 step 0: %+v", plan1.Steps[0])
	}
	// Step 1: credit shop before anomaly (matching top-to-bottom UI order)
	if plan1.Steps[1].Kind != "credit_shop_fallback" {
		t.Errorf("unexpected plan1 step 1: %+v", plan1.Steps[1])
	}
	// Step 2: anomaly capped at 10
	if plan1.Steps[2].Kind != "anomaly_fallback" || plan1.Steps[2].MaxFallbackTries != DefaultMaxAnomalyAttempts {
		t.Errorf("unexpected plan1 step 2: %+v", plan1.Steps[2])
	}
	// Remaining 2 points are non-completable login + sanity
	if plan1.UnresolvedGap != 2 {
		t.Errorf("plan1 unresolved gap = %d, want 2", plan1.UnresolvedGap)
	}

	// Case 2: Weekend scenario — current=8, gap=2. Both enemies(0/150 -> 8 runs) and essence(0/15 -> 15 runs) incomplete.
	// Should prioritize higher-value enemies(+2) with 8 runs instead of 15!
	obs2 := map[FixedTaskID]ObservedTask{
		TaskDefeatEnemies:        makeObs(TaskDefeatEnemies, 0, 150),
		TaskClearEnergySiltation: makeObs(TaskClearEnergySiltation, 0, 15),
	}
	plan2 := BuildGapPlan(8, obs2)
	if len(plan2.Steps) != 1 || plan2.Steps[0].Kind != "auto_essence" || plan2.Steps[0].AutoEssenceRuns != 8 {
		t.Errorf("expected 1 auto_essence step with 8 runs for gap=2, got: %+v", plan2.Steps)
	}

	// Case 3: Current=9, gap=1, essence=13/15 (2 runs) vs enemies=0/150 (8 runs) -> pick faster essence (2 runs).
	obs3 := map[FixedTaskID]ObservedTask{
		TaskDefeatEnemies:        makeObs(TaskDefeatEnemies, 0, 150),
		TaskClearEnergySiltation: makeObs(TaskClearEnergySiltation, 13, 15),
	}
	plan3 := BuildGapPlan(9, obs3)
	if len(plan3.Steps) != 1 || plan3.Steps[0].AutoEssenceRuns != 2 {
		t.Errorf("expected 2 runs for gap=1 when essence is cheaper, got: %+v", plan3.Steps)
	}

	// Case 4: Current=8, gap=2, P1 GiftOperator(+2) alone suffices -> skip P2/P3!
	obs4 := map[FixedTaskID]ObservedTask{
		TaskGiftOperator:         makeObs(TaskGiftOperator, 0, 10),
		TaskDefeatEnemies:        makeObs(TaskDefeatEnemies, 0, 150),
		TaskClearEnergySiltation: makeObs(TaskClearEnergySiltation, 0, 15),
	}
	plan4 := BuildGapPlan(8, obs4)
	if len(plan4.Steps) != 1 || plan4.Steps[0].Kind != StepKindGiftOperator || plan4.Steps[0].RemainingCount != 10 {
		t.Errorf("expected only gift_operator (rem=10) for gap=2, got: %+v", plan4.Steps)
	}
}

func TestBuildGapPlanWithConfigSwitchesAndAttempts(t *testing.T) {
	makeObs := func(id FixedTaskID, done, total int) ObservedTask {
		spec, _ := specByID(id)
		return ObservedTask{Spec: spec, Done: done, Total: total, ProgressValid: true}
	}

	obs := map[FixedTaskID]ObservedTask{
		TaskGiftOperator:         makeObs(TaskGiftOperator, 4, 10),
		TaskBuyElasticGoods:      makeObs(TaskBuyElasticGoods, 0, 1),
		TaskDefeatEnemies:        makeObs(TaskDefeatEnemies, 130, 150),
		TaskClearEnergySiltation: makeObs(TaskClearEnergySiltation, 14, 15),
		TaskTriggerAnomaly:       makeObs(TaskTriggerAnomaly, 20, 100),
		TaskCreditShop:           makeObs(TaskCreditShop, 5, 15),
	}

	// Disable P1 gift & P3 credit, customize anomaly max tries to 6.
	cfg := defaultRunConfig()
	cfg.EnableGiftOperator = false
	cfg.EnableCreditShop = false
	cfg.AnomalyMaxTries = 6

	// After 1st essence pass (still allowed 1 top-up pass since MaxEssenceStepAttempts == 2).
	attempts := map[string]int{
		StepKindBuyElasticGoods: 1,
		StepKindAutoEssence:     1,
	}
	plan := BuildGapPlanWithConfig(5, obs, cfg, attempts)
	if len(plan.Steps) != 2 {
		t.Fatalf("expected 2 steps (essence top-up + anomaly), got %d: %+v", len(plan.Steps), plan.Steps)
	}
	if plan.Steps[0].Kind != StepKindAutoEssence || plan.Steps[0].AutoEssenceRuns != 1 {
		t.Errorf("expected essence top-up with 1 run, got: %+v", plan.Steps[0])
	}
	if plan.Steps[1].Kind != StepKindAnomalyFallback || plan.Steps[1].MaxFallbackTries != 6 {
		t.Errorf("expected anomaly fallback with max_tries=6, got: %+v", plan.Steps[1])
	}

	// Once essence hits MaxEssenceStepAttempts (2) and anomaly hits 1, no steps remain.
	attempts[StepKindAutoEssence] = MaxEssenceStepAttempts
	attempts[StepKindAnomalyFallback] = 1
	donePlan := BuildGapPlanWithConfig(5, obs, cfg, attempts)
	if len(donePlan.Steps) != 0 {
		t.Errorf("expected 0 remaining steps after attempt budgets exhausted, got: %+v", donePlan.Steps)
	}
}

func TestCreditQuotaCounterAndRecognition(t *testing.T) {
	dispatchState.reset(nil)
	dispatchState.mu.Lock()
	dispatchState.creditTarget = 2
	dispatchState.mu.Unlock()

	rec := &CreditQuotaReachedRecognition{}
	counter := &CreditCountAction{}
	arg := &maa.CustomRecognitionArg{Roi: maa.Rect{0, 0, 10, 10}}

	if _, hit := rec.Run(nil, arg); hit {
		t.Fatal("quota should not be reached before purchases")
	}
	counter.Run(nil, nil)
	if _, hit := rec.Run(nil, arg); hit {
		t.Fatal("quota should not be reached after 1/2 purchases")
	}
	counter.Run(nil, nil)
	if _, hit := rec.Run(nil, arg); !hit {
		t.Fatal("quota should be reached after 2/2 purchases")
	}
}

func TestGiftOperatorLoopTopUpAndStallGuard(t *testing.T) {
	spec, _ := specByID(TaskGiftOperator)
	cfg := defaultRunConfig()

	// Pass 1: 0/10 -> plan GiftOperator with RemainingCount=10
	obs1 := map[FixedTaskID]ObservedTask{
		TaskGiftOperator: {Spec: spec, Done: 0, Total: 10, ProgressValid: true},
	}
	plan1 := BuildGapPlanWithConfig(8, obs1, cfg, map[string]int{})
	if len(plan1.Steps) != 1 || plan1.Steps[0].Kind != StepKindGiftOperator || plan1.Steps[0].RemainingCount != 10 {
		t.Fatalf("pass 1 unexpected plan: %+v", plan1.Steps)
	}

	// Pass 2: after sending 9 high-trust gifts (single operator daily cap), rescan sees 9/10 -> not stalled, loop once more for remaining=1
	obs2 := map[FixedTaskID]ObservedTask{
		TaskGiftOperator: {Spec: spec, Done: 9, Total: 10, ProgressValid: true},
	}
	if giftProgressStalled(1, 10, obs2) {
		t.Fatal("should not be stalled when remaining dropped from 10 to 1")
	}
	plan2 := BuildGapPlanWithConfig(8, obs2, cfg, map[string]int{StepKindGiftOperator: 1})
	if len(plan2.Steps) != 1 || plan2.Steps[0].Kind != StepKindGiftOperator || plan2.Steps[0].RemainingCount != 1 {
		t.Fatalf("pass 2 unexpected plan: %+v", plan2.Steps)
	}

	// Pass 3: if remaining did not decrease (still 1 after another pass), stall guard stops retrying
	if !giftProgressStalled(2, 1, obs2) {
		t.Fatal("expected stall guard to trigger when remaining stayed at 1")
	}
}
