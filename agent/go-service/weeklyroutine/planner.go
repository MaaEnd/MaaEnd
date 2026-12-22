package weeklyroutine

import (
	"maps"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

var _ maa.CustomActionRunner = &PlanGapAction{}

// PlanGapAction computes the Weekly Routine point gap and prioritized completion plan after scanning.
type PlanGapAction struct{}

// Run evaluates the scanned Weekly Routine state and logs the computed gap and priority plan.
func (a *PlanGapAction) Run(_ *maa.Context, _ *maa.CustomActionArg) bool {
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

	plan := BuildGapPlan(currentPoints, observedCopy)
	log.Info().
		Str("component", componentName).
		Str("step", "plan_gap").
		Int("screens_scanned", screens).
		Int("current_points", plan.CurrentPoints).
		Int("target_points", plan.TargetPoints).
		Int("gap", plan.Gap).
		Int("unresolved_gap", plan.UnresolvedGap).
		Interface("uncompleted", plan.Uncompleted).
		Interface("inferred_completed", plan.InferredCompleted).
		Interface("steps", plan.Steps).
		Strs("unmatched_white_titles", unmatched).
		Msg("weekly routine gap plan computed")
	return true
}

// BuildGapPlan builds a prioritized plan to reach TargetWeeklyPoints from scanned uncompleted tasks.
// Fixed tasks not present in observed (i.e. not found on bright-white cards) are inferred completed.
func BuildGapPlan(currentPoints int, observed map[FixedTaskID]ObservedTask) GapPlan {
	gap := TargetWeeklyPoints - currentPoints
	if gap < 0 {
		gap = 0
	}

	plan := GapPlan{
		CurrentPoints: currentPoints,
		TargetPoints:  TargetWeeklyPoints,
		Gap:           gap,
	}

	uncompletedByID := make(map[FixedTaskID]ObservedTask)
	for _, spec := range fixedTaskSpecs {
		obs, seen := observed[spec.ID]
		if !seen || (obs.ProgressValid && obs.Remaining() == 0) {
			plan.InferredCompleted = append(plan.InferredCompleted, spec.ID)
			continue
		}
		plan.Uncompleted = append(plan.Uncompleted, obs)
		uncompletedByID[spec.ID] = obs
	}

	remainingGap := gap
	if remainingGap == 0 {
		return plan
	}

	// Priority 1: Fast, deterministic single-shot tasks (GiftOperator +2, AutoStockpile +1).
	if _, needGift := uncompletedByID[TaskGiftOperator]; needGift && remainingGap > 0 {
		plan.Steps = append(plan.Steps, PlanStep{
			Priority:       1,
			Kind:           "gift_operator",
			CoveredTasks:   []FixedTaskID{TaskGiftOperator},
			ExpectedPoints: 2,
		})
		remainingGap -= 2
	}
	if _, needElastic := uncompletedByID[TaskBuyElasticGoods]; needElastic && remainingGap > 0 {
		plan.Steps = append(plan.Steps, PlanStep{
			Priority:       1,
			Kind:           "buy_elastic_goods",
			CoveredTasks:   []FixedTaskID{TaskBuyElasticGoods},
			ExpectedPoints: 1,
		})
		remainingGap -= 1
	}

	// Priority 2: 0-sanity AutoEssence Discard-mode batch covering DefeatEnemies (+2) and ClearEnergySiltation (+1).
	// Merge into one AutoEssence launch to avoid repeated teleport + navigation overhead.
	if remainingGap > 0 {
		killObs, needKills := uncompletedByID[TaskDefeatEnemies]
		essenceObs, needEssence := uncompletedByID[TaskClearEnergySiltation]
		killRuns := 0
		if needKills {
			killRuns = ceilDiv(killObs.Remaining(), EstimatedEnemiesPerEssenceRun)
		}
		essenceRuns := 0
		if needEssence {
			essenceRuns = essenceObs.Remaining()
		}

		switch {
		case needKills && needEssence:
			if remainingGap >= 3 {
				runs := max(killRuns, essenceRuns)
				plan.Steps = append(plan.Steps, PlanStep{
					Priority:        2,
					Kind:            "auto_essence",
					CoveredTasks:    []FixedTaskID{TaskDefeatEnemies, TaskClearEnergySiltation},
					ExpectedPoints:  3,
					AutoEssenceRuns: runs,
				})
				remainingGap -= 3
			} else if remainingGap == 1 && essenceRuns < killRuns {
				plan.Steps = append(plan.Steps, PlanStep{
					Priority:        2,
					Kind:            "auto_essence",
					CoveredTasks:    []FixedTaskID{TaskClearEnergySiltation},
					ExpectedPoints:  1,
					AutoEssenceRuns: essenceRuns,
				})
				remainingGap -= 1
			} else {
				// Prioritize higher-value DefeatEnemies (+2) when gap is 2, or when kills take <= essence runs.
				covered := []FixedTaskID{TaskDefeatEnemies}
				pts := 2
				if killRuns >= essenceRuns {
					covered = append(covered, TaskClearEnergySiltation)
					pts = 3
				}
				plan.Steps = append(plan.Steps, PlanStep{
					Priority:        2,
					Kind:            "auto_essence",
					CoveredTasks:    covered,
					ExpectedPoints:  pts,
					AutoEssenceRuns: killRuns,
				})
				remainingGap -= pts
			}
		case needKills:
			plan.Steps = append(plan.Steps, PlanStep{
				Priority:        2,
				Kind:            "auto_essence",
				CoveredTasks:    []FixedTaskID{TaskDefeatEnemies},
				ExpectedPoints:  2,
				AutoEssenceRuns: killRuns,
			})
			remainingGap -= 2
		case needEssence:
			plan.Steps = append(plan.Steps, PlanStep{
				Priority:        2,
				Kind:            "auto_essence",
				CoveredTasks:    []FixedTaskID{TaskClearEnergySiltation},
				ExpectedPoints:  1,
				AutoEssenceRuns: essenceRuns,
			})
			remainingGap -= 1
		}
	}

	// Priority 3: Best-effort fallback tasks only when P1 + P2 are still not enough.
	if _, needAnomaly := uncompletedByID[TaskTriggerAnomaly]; needAnomaly && remainingGap > 0 {
		plan.Steps = append(plan.Steps, PlanStep{
			Priority:         3,
			Kind:             "anomaly_fallback",
			CoveredTasks:     []FixedTaskID{TaskTriggerAnomaly},
			ExpectedPoints:   1,
			MaxFallbackTries: DefaultMaxAnomalyAttempts,
		})
		remainingGap -= 1
	}
	if _, needCredit := uncompletedByID[TaskCreditShop]; needCredit && remainingGap > 0 {
		plan.Steps = append(plan.Steps, PlanStep{
			Priority:       3,
			Kind:           "credit_shop_fallback",
			CoveredTasks:   []FixedTaskID{TaskCreditShop},
			ExpectedPoints: 1,
		})
		remainingGap -= 1
	}

	if remainingGap > 0 {
		plan.UnresolvedGap = remainingGap
	}
	return plan
}

func ceilDiv(numerator, denominator int) int {
	if numerator <= 0 || denominator <= 0 {
		return 0
	}
	return (numerator + denominator - 1) / denominator
}
