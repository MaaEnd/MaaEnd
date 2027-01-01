package weeklyroutine

import (
	"encoding/json"
	"maps"
	"strings"
	"sync"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const (
	configNodeName = "WeeklyRoutineConfig"

	runGiftOperatorNode  = "WeeklyRoutineRunGiftOperator"
	runAutoStockpileNode = "WeeklyRoutineRunAutoStockpile"
	runAutoEssenceNode   = "WeeklyRoutineRunAutoEssence"
	runCreditShopNode    = "WeeklyRoutineRunCreditShopping"
	finishNodeName       = "WeeklyRoutineFinish"
)

var (
	_ maa.CustomActionRunner      = &ResetAllAction{}
	_ maa.CustomActionRunner      = &PlanGapAction{}
	_ maa.CustomActionRunner      = &EssenceSwitchToDiscardAction{}
	_ maa.CustomActionRunner      = &CreditCountAction{}
	_ maa.CustomRecognitionRunner = &CreditQuotaReachedRecognition{}
)

type runState struct {
	mu                sync.Mutex
	attempts          map[string]int
	lastGiftRemaining int
	p2LocationEnabled map[string]bool
	creditTarget      int
	creditPurchased   int
}

var dispatchState = &runState{
	attempts:          make(map[string]int),
	lastGiftRemaining: -1,
}

func (s *runState) reset(p2Enabled map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.attempts = make(map[string]int)
	s.lastGiftRemaining = -1
	s.p2LocationEnabled = p2Enabled
	s.creditTarget = 0
	s.creditPurchased = 0
}

// ResetAllAction initializes whole-run state for WeeklyRoutine, snapshotting P2 AutoEssence location selection.
type ResetAllAction struct{}

// Run clears attempt counters, snapshots the user's P2 AutoEssence region selection, and resets scan state.
func (a *ResetAllAction) Run(ctx *maa.Context, _ *maa.CustomActionArg) bool {
	p2Enabled := snapshotAutoEssenceLocations(ctx)
	dispatchState.reset(p2Enabled)
	session.reset()
	log.Info().
		Str("component", componentName).
		Str("step", "reset_all").
		Interface("p2_locations", p2Enabled).
		Msg("weekly routine run state initialized")
	return true
}

// PlanGapAction computes the Weekly Routine point gap, configures runtime overrides for the next priority step,
// and routes Pipeline execution via OverrideNext.
type PlanGapAction struct{}

// Run evaluates the scanned state, dispatches the highest-priority runnable step, or finishes when done.
func (a *PlanGapAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	session.mu.Lock()
	totalRead := session.totalPointsRead
	currentPoints := session.totalPoints
	screens := session.screensScanned
	unmatched := append([]string(nil), session.unmatchedWhiteTitles...)
	observedCopy := make(map[FixedTaskID]ObservedTask, len(session.observed))
	maps.Copy(observedCopy, session.observed)
	session.mu.Unlock()

	if !totalRead {
		log.Error().
			Str("component", componentName).
			Str("step", "plan_gap").
			Int("screens_scanned", screens).
			Msg("failed to read weekly routine total points during scan")
		return false
	}

	cfg := loadRunConfig(ctx)

	dispatchState.mu.Lock()
	attemptsCopy := make(map[string]int, len(dispatchState.attempts))
	maps.Copy(attemptsCopy, dispatchState.attempts)
	lastGiftRem := dispatchState.lastGiftRemaining
	p2Locations := make(map[string]bool, len(dispatchState.p2LocationEnabled))
	maps.Copy(p2Locations, dispatchState.p2LocationEnabled)
	dispatchState.mu.Unlock()

	if giftProgressStalled(attemptsCopy[StepKindGiftOperator], lastGiftRem, observedCopy) {
		if attemptsCopy[StepKindGiftOperator] < MaxGiftOperatorAttempts {
			log.Warn().
				Str("component", componentName).
				Str("step", "plan_gap").
				Int("last_remaining", lastGiftRem).
				Int("attempts", attemptsCopy[StepKindGiftOperator]).
				Msg("gift operator made no progress on previous pass, skipping further gift retries")
			dispatchState.mu.Lock()
			dispatchState.attempts[StepKindGiftOperator] = MaxGiftOperatorAttempts
			dispatchState.mu.Unlock()
		}
		attemptsCopy[StepKindGiftOperator] = MaxGiftOperatorAttempts
	}

	plan := BuildGapPlanWithConfig(currentPoints, observedCopy, cfg, attemptsCopy)
	log.Info().
		Str("component", componentName).
		Str("step", "plan_gap").
		Int("screens_scanned", screens).
		Int("current_points", plan.CurrentPoints).
		Int("target_points", plan.TargetPoints).
		Int("gap", plan.Gap).
		Int("unresolved_gap", plan.UnresolvedGap).
		Interface("config", cfg).
		Interface("attempts", attemptsCopy).
		Interface("uncompleted", plan.Uncompleted).
		Interface("inferred_completed", plan.InferredCompleted).
		Interface("steps", plan.Steps).
		Strs("unmatched_white_titles", unmatched).
		Msg("weekly routine gap plan computed")

	if ctx == nil || arg == nil {
		return true
	}

	if len(plan.Steps) == 0 {
		log.Info().
			Str("component", componentName).
			Str("step", "dispatch").
			Int("current_points", plan.CurrentPoints).
			Int("unresolved_gap", plan.UnresolvedGap).
			Msg("no remaining runnable weekly routine steps, finishing")
		if err := ctx.OverrideNext(arg.CurrentTaskName, []maa.NextItem{{Name: finishNodeName}}); err != nil {
			log.Error().Err(err).Str("component", componentName).Msg("failed to route to finish node")
			return false
		}
		return true
	}

	step := plan.Steps[0]
	targetNode, err := prepareStepDispatch(ctx, step, cfg, p2Locations)
	if err != nil {
		log.Error().
			Err(err).
			Str("component", componentName).
			Str("step_kind", step.Kind).
			Msg("failed to prepare subtask overrides")
		return false
	}

	dispatchState.mu.Lock()
	dispatchState.attempts[step.Kind]++
	attemptNum := dispatchState.attempts[step.Kind]
	if step.Kind == StepKindGiftOperator {
		dispatchState.lastGiftRemaining = step.RemainingCount
	}
	dispatchState.mu.Unlock()

	log.Info().
		Str("component", componentName).
		Str("step", "dispatch").
		Str("kind", step.Kind).
		Int("priority", step.Priority).
		Int("attempt", attemptNum).
		Int("runs", step.AutoEssenceRuns).
		Int("max_tries", step.MaxFallbackTries).
		Int("remaining_count", step.RemainingCount).
		Str("next_node", targetNode).
		Msg("dispatching weekly routine subtask")

	if err := ctx.OverrideNext(arg.CurrentTaskName, []maa.NextItem{{Name: targetNode}}); err != nil {
		log.Error().
			Err(err).
			Str("component", componentName).
			Str("next_node", targetNode).
			Msg("failed to override next node for weekly routine dispatch")
		return false
	}
	return true
}

// EssenceSwitchToDiscardAction switches AutoEssence from claim mode to 0-sanity Discard mode
// when sanity and SP medications run out mid-batch, allowing the fixed run count to complete.
type EssenceSwitchToDiscardAction struct{}

// Run overrides AutoEssence nodes to Discard mode so remaining runs finish without sanity.
func (a *EssenceSwitchToDiscardAction) Run(ctx *maa.Context, _ *maa.CustomActionArg) bool {
	if ctx == nil {
		return false
	}
	if err := ctx.OverridePipeline(autoEssenceDiscardModeOverrides()); err != nil {
		log.Error().
			Err(err).
			Str("component", componentName).
			Str("step", "switch_to_discard").
			Msg("failed to switch AutoEssence to discard mode")
		return false
	}
	log.Info().
		Str("component", componentName).
		Str("step", "switch_to_discard").
		Msg("sanity and medication exhausted, switched AutoEssence to discard mode for remaining runs")
	return true
}

// CreditCountAction increments the purchased item counter on each CreditShopping purchase confirmation.
type CreditCountAction struct{}

// Run records one successful CreditShopping purchase against the weekly quota.
func (a *CreditCountAction) Run(_ *maa.Context, _ *maa.CustomActionArg) bool {
	dispatchState.mu.Lock()
	dispatchState.creditPurchased++
	purchased := dispatchState.creditPurchased
	target := dispatchState.creditTarget
	dispatchState.mu.Unlock()

	log.Info().
		Str("component", componentName).
		Str("step", "credit_count").
		Int("purchased", purchased).
		Int("target", target).
		Msg("recorded weekly routine credit shop purchase")
	return true
}

// CreditQuotaReachedRecognition hits once CreditShopping has bought enough items to meet the weekly target.
type CreditQuotaReachedRecognition struct{}

// Run returns true when the number of items bought in this CreditShopping pass has reached the remaining weekly quota.
func (r *CreditQuotaReachedRecognition) Run(_ *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	if arg == nil {
		return nil, false
	}
	dispatchState.mu.Lock()
	purchased := dispatchState.creditPurchased
	target := dispatchState.creditTarget
	dispatchState.mu.Unlock()

	if target <= 0 || purchased < target {
		return nil, false
	}
	log.Info().
		Str("component", componentName).
		Str("step", "credit_quota").
		Int("purchased", purchased).
		Int("target", target).
		Msg("credit shop weekly purchase quota reached, exiting shop")
	return &maa.CustomRecognitionResult{Box: arg.Roi}, true
}

func prepareStepDispatch(
	ctx *maa.Context,
	step PlanStep,
	cfg RunConfig,
	p2Locations map[string]bool,
) (string, error) {
	switch step.Kind {
	case StepKindGiftOperator:
		return runGiftOperatorNode, prepareGiftOperatorOverrides(ctx, step.RemainingCount)
	case StepKindBuyElasticGoods:
		return runAutoStockpileNode, prepareAutoStockpileOverrides(ctx)
	case StepKindAutoEssence:
		return runAutoEssenceNode, prepareAutoEssenceOverrides(ctx, step.AutoEssenceRuns, cfg.EssenceSanityMode, p2Locations, "")
	case StepKindAnomalyFallback:
		loc := strings.TrimSpace(cfg.AnomalyLocation)
		if loc == "" {
			loc = defaultRunConfig().AnomalyLocation
		}
		return runAutoEssenceNode, prepareAutoEssenceOverrides(ctx, step.MaxFallbackTries, EssenceModeDiscard, nil, loc)
	case StepKindCreditShop:
		return runCreditShopNode, prepareCreditShopOverrides(ctx, step.RemainingCount)
	default:
		return finishNodeName, nil
	}
}

func giftProgressStalled(attempts int, lastRemaining int, observed map[FixedTaskID]ObservedTask) bool {
	if attempts <= 0 || lastRemaining <= 0 {
		return false
	}
	obs, ok := observed[TaskGiftOperator]
	if !ok {
		return false
	}
	return obs.Remaining() >= lastRemaining
}

func prepareGiftOperatorOverrides(ctx *maa.Context, remaining int) error {
	if err := ctx.ClearHitCount("GiftOperatorGiftFullRetry"); err != nil {
		log.Warn().Err(err).Str("component", componentName).Msg("failed to clear GiftOperatorGiftFullRetry hit count")
	}
	overrides := map[string]any{
		// Prevent inner StopTask nodes from terminating the outer WeeklyRoutine loop.
		"GiftOperatorGiftFullFail": map[string]any{
			"action": "DoNothing",
		},
		"GiftOperatorTrustSkipped": map[string]any{
			"action": "DoNothing",
		},
	}
	if remaining > 0 {
		overrides["GiftOperatorClickGift"] = map[string]any{
			"repeat":       remaining,
			"repeat_delay": 100,
		}
	}
	return ctx.OverridePipeline(overrides)
}

func prepareAutoStockpileOverrides(ctx *maa.Context) error {
	attach := readNodeAttachMap(ctx, "AutoStockpileAttach")
	attach["min_buy"] = true
	return ctx.OverridePipeline(map[string]any{
		"AutoStockpileAttach": map[string]any{
			"attach": attach,
		},
	})
}

func prepareAutoEssenceOverrides(
	ctx *maa.Context,
	runs int,
	sanityMode string,
	p2Locations map[string]bool,
	forcedLocation string,
) error {
	if runs <= 0 {
		runs = 1
	}

	// Clear hit counters so AutoEssence can run cleanly across P2 top-up or P3 anomaly fallback.
	if err := ctx.ClearHitCount("AutoEssenceMain"); err != nil {
		log.Warn().Err(err).Str("component", componentName).Msg("failed to clear AutoEssenceMain hit count")
	}
	if err := ctx.ClearHitCount("AutoEssenceSetupLocation"); err != nil {
		log.Warn().Err(err).Str("component", componentName).Msg("failed to clear AutoEssenceSetupLocation hit count")
	}
	if err := ctx.ClearHitCount("__AutoEssenceForceTeleportOnce"); err != nil {
		log.Warn().Err(err).Str("component", componentName).Msg("failed to clear __AutoEssenceForceTeleportOnce hit count")
	}

	overrides := map[string]any{
		"AutoEssenceMain": map[string]any{
			"max_hit": runs,
		},
		"AutoEssenceOnSuccess": map[string]any{
			"next": []string{
				"AutoEssenceMain",
				"[JumpBack]AutoEssenceAfterBattleRunEndLootReport",
				"AutoEssenceAfterStashBackpack",
			},
		},
		// Replace StopTask with DoNothing so AutoEssence returns cleanly to WeeklyRoutineRescanLoop.
		"AutoEssenceOnComplete": map[string]any{
			"action": "DoNothing",
		},
		"AutoEssenceSetupLocationFailed": map[string]any{
			"action": "DoNothing",
		},
	}

	// Apply location selection: either P3's dedicated anomaly location or P2's snapshotted selection.
	if forcedLocation != "" {
		for _, loc := range allAutoEssenceLocations {
			overrides["GotoTriggerPointSetAnchor_"+loc] = map[string]any{
				"enabled": loc == forcedLocation,
			}
		}
		// Skip engrave-slot setup during P3 anomaly fallback so 0-sanity runs start directly.
		overrides["AutoEssenceClickEssenceStartPrepare"] = map[string]any{
			"next": []string{"AutoEssenceClickEssenceStartButton"},
		}
	} else if len(p2Locations) > 0 {
		for _, loc := range allAutoEssenceLocations {
			overrides["GotoTriggerPointSetAnchor_"+loc] = map[string]any{
				"enabled": p2Locations[loc],
			}
		}
	}

	if sanityMode == EssenceModeClaimThenDisc {
		// Keep user's claim/medication overrides; intercept LowSpStop to seamlessly switch into Discard mode.
		// LowSpStop can be reached from 3 UI states:
		//  1. Pre-battle low-sanity warning popup still open -> AutoEssenceDismissWarningSanityLowContinue
		//  2. Pre-battle challenge prepare panel (after closing quick-use medication popup) -> AutoEssenceClickEssenceStartButton
		//  3. World view after cancelling post-battle reward claim -> AutoEssenceDispatcher
		overrides["AutoEssenceLowSpStop"] = map[string]any{
			"action": map[string]any{
				"type": "Custom",
				"param": map[string]any{
					"custom_action": "WeeklyRoutineEssenceSwitchToDiscardAction",
				},
			},
			"next": []string{
				"AutoEssenceDismissWarningSanityLowContinue",
				"AutoEssenceClickEssenceStartButton",
				"AutoEssenceDispatcher",
			},
		}
	} else {
		for k, v := range autoEssenceDiscardModeOverrides() {
			overrides[k] = v
		}
		// Skip engrave-slot check in pure 0-sanity Discard mode.
		overrides["AutoEssenceClickEssenceStartPrepare"] = map[string]any{
			"next": []string{"AutoEssenceClickEssenceStartButton"},
		}
		overrides["AutoEssenceLowSpStop"] = map[string]any{
			"action": "DoNothing",
		}
	}

	return ctx.OverridePipeline(overrides)
}

func autoEssenceDiscardModeOverrides() map[string]any {
	return map[string]any{
		"AutoEssenceClickObtainButton": map[string]any{
			"enabled": false,
		},
		"AutoEssenceClickDiscardButton": map[string]any{
			"enabled": true,
		},
		"AutoEssenceDismissWarningSanityLowStop": map[string]any{
			"enabled": false,
		},
		"AutoEssenceDismissWarningSanityLowUseSpMedicationPrepare": map[string]any{
			"enabled": false,
		},
		"AutoEssenceDismissWarningSanityLowContinue": map[string]any{
			"enabled": true,
		},
		"AutoEssenceDismissWarningEngravePermitInsufficientContinue": map[string]any{
			"enabled": true,
		},
		"AutoEssenceDismissWarningEngravePermitInsufficientCancel": map[string]any{
			"enabled": false,
		},
		// Once in Discard mode, skip engrave-slot checks on subsequent rounds.
		"AutoEssenceClickEssenceStartPrepare": map[string]any{
			"next": []string{"AutoEssenceClickEssenceStartButton"},
		},
	}
}

func prepareCreditShopOverrides(ctx *maa.Context, remaining int) error {
	if remaining <= 0 {
		remaining = 1
	}
	dispatchState.mu.Lock()
	dispatchState.creditTarget = remaining
	dispatchState.creditPurchased = 0
	dispatchState.mu.Unlock()

	return ctx.OverridePipeline(map[string]any{
		// Prepend quota guard so CreditShopping exits cleanly as soon as remaining purchases complete.
		"CreditShoppingScanItem": map[string]any{
			"next": []string{
				"WeeklyRoutineCreditQuotaReached",
				"AutoGetCredits",
				"CreditShoppingCreditInsufficientNotice",
				"CreditShoppingBuyPriority1",
				"CreditShoppingBuyPriority2",
				"CreditShoppingBuyPriority3",
				"CreditShoppingReserveCredit",
				"CreditShoppingRefreshCountReached",
				"CreditShoppingRefreshBalanceGate",
				"CreditShoppingBuyBlacklist",
				"CreditShippingCanNotToBuy",
				"RefreshItem",
				"CreditShoppingNothingToBuy",
			},
		},
		// Count only actual item purchases (CreditShoppingBuySuccess), skipping daily free-credit claims.
		"CreditShoppingClaimConfirm": map[string]any{
			"next": []string{
				"WeeklyRoutineCreditCountPurchase",
				"CreditShoppingClaimConfirmClick",
			},
		},
		// Prevent reserve-credit StopTask from terminating the outer WeeklyRoutine loop.
		"CreditShoppingBuyItemStop": map[string]any{
			"action": "DoNothing",
		},
	})
}

func loadRunConfig(ctx *maa.Context) RunConfig {
	cfg := defaultRunConfig()
	if ctx == nil {
		return cfg
	}
	raw, err := ctx.GetNodeJSON(configNodeName)
	if err != nil {
		log.Warn().Err(err).Str("component", componentName).Str("node", configNodeName).Msg("failed to load config node, using defaults")
		return cfg
	}
	var wrapper struct {
		Attach json.RawMessage `json:"attach"`
	}
	if err := json.Unmarshal([]byte(raw), &wrapper); err != nil || len(wrapper.Attach) == 0 {
		return cfg
	}
	if err := json.Unmarshal(wrapper.Attach, &cfg); err != nil {
		log.Warn().Err(err).Str("component", componentName).Msg("failed to parse WeeklyRoutineConfig attach, using defaults")
		return defaultRunConfig()
	}
	if cfg.AnomalyMaxTries <= 0 {
		cfg.AnomalyMaxTries = DefaultMaxAnomalyAttempts
	}
	if cfg.EssenceSanityMode != EssenceModeClaimThenDisc {
		cfg.EssenceSanityMode = EssenceModeDiscard
	}
	if strings.TrimSpace(cfg.AnomalyLocation) == "" {
		cfg.AnomalyLocation = defaultRunConfig().AnomalyLocation
	}
	return cfg
}

func snapshotAutoEssenceLocations(ctx *maa.Context) map[string]bool {
	enabled := make(map[string]bool, len(allAutoEssenceLocations))
	if ctx == nil {
		return enabled
	}
	for _, loc := range allAutoEssenceLocations {
		raw, err := ctx.GetNodeJSON("GotoTriggerPointSetAnchor_" + loc)
		if err != nil {
			continue
		}
		var node struct {
			Enabled *bool `json:"enabled"`
		}
		if err := json.Unmarshal([]byte(raw), &node); err != nil {
			continue
		}
		// Nodes without explicit enabled default to true in MaaFramework.
		enabled[loc] = node.Enabled == nil || *node.Enabled
	}
	return enabled
}

func readNodeAttachMap(ctx *maa.Context, nodeName string) map[string]any {
	result := make(map[string]any)
	if ctx == nil {
		return result
	}
	raw, err := ctx.GetNodeJSON(nodeName)
	if err != nil {
		return result
	}
	var wrapper struct {
		Attach map[string]any `json:"attach"`
	}
	if err := json.Unmarshal([]byte(raw), &wrapper); err == nil && wrapper.Attach != nil {
		return wrapper.Attach
	}
	return result
}
