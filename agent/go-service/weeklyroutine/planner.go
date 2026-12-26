package weeklyroutine

// BuildGapPlan builds a prioritized plan using default configuration and no prior attempts.
func BuildGapPlan(currentPoints int, observed map[FixedTaskID]ObservedTask) GapPlan {
	return BuildGapPlanWithConfig(currentPoints, observed, defaultRunConfig(), nil)
}

// BuildGapPlanWithConfig builds a prioritized plan to reach TargetWeeklyPoints from scanned uncompleted tasks,
// respecting user switches in cfg and skipping steps whose attempt budget is exhausted.
// Fixed tasks not present in observed (i.e. not found on bright-white cards) are inferred completed.
func BuildGapPlanWithConfig(
	currentPoints int,
	observed map[FixedTaskID]ObservedTask,
	cfg RunConfig,
	attempts map[string]int,
) GapPlan {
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

	canAttempt := func(kind string, limit int) bool {
		if attempts == nil {
			return true
		}
		return attempts[kind] < limit
	}

	// Priority 1: Fast, deterministic tasks (GiftOperator +2, AutoStockpile +1).
	// GiftOperator allows multiple passes because a single operator may cap below 10 gifts/day (e.g. 9 + 1).
	if cfg.EnableGiftOperator && canAttempt(StepKindGiftOperator, MaxGiftOperatorAttempts) {
		if giftObs, needGift := uncompletedByID[TaskGiftOperator]; needGift && remainingGap > 0 {
			plan.Steps = append(plan.Steps, PlanStep{
				Priority:       1,
				Kind:           StepKindGiftOperator,
				CoveredTasks:   []FixedTaskID{TaskGiftOperator},
				ExpectedPoints: 2,
				RemainingCount: giftObs.Remaining(),
			})
			remainingGap -= 2
		}
	}
	if cfg.EnableBuyElasticGoods && canAttempt(StepKindBuyElasticGoods, 1) {
		if elasticObs, needElastic := uncompletedByID[TaskBuyElasticGoods]; needElastic && remainingGap > 0 {
			plan.Steps = append(plan.Steps, PlanStep{
				Priority:       1,
				Kind:           StepKindBuyElasticGoods,
				CoveredTasks:   []FixedTaskID{TaskBuyElasticGoods},
				ExpectedPoints: 1,
				RemainingCount: elasticObs.Remaining(),
			})
			remainingGap -= 1
		}
	}

	// Priority 2: Merged AutoEssence batch covering DefeatEnemies (+2) and ClearEnergySiltation (+1).
	// Merge into one AutoEssence launch to avoid repeated teleport + navigation overhead.
	if cfg.EnableEnergySiltation && canAttempt(StepKindAutoEssence, MaxEssenceStepAttempts) && remainingGap > 0 {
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
					Kind:            StepKindAutoEssence,
					CoveredTasks:    []FixedTaskID{TaskDefeatEnemies, TaskClearEnergySiltation},
					ExpectedPoints:  3,
					AutoEssenceRuns: runs,
				})
				remainingGap -= 3
			} else if remainingGap == 1 && essenceRuns < killRuns {
				plan.Steps = append(plan.Steps, PlanStep{
					Priority:        2,
					Kind:            StepKindAutoEssence,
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
					Kind:            StepKindAutoEssence,
					CoveredTasks:    covered,
					ExpectedPoints:  pts,
					AutoEssenceRuns: killRuns,
				})
				remainingGap -= pts
			}
		case needKills:
			plan.Steps = append(plan.Steps, PlanStep{
				Priority:        2,
				Kind:            StepKindAutoEssence,
				CoveredTasks:    []FixedTaskID{TaskDefeatEnemies},
				ExpectedPoints:  2,
				AutoEssenceRuns: killRuns,
			})
			remainingGap -= 2
		case needEssence:
			plan.Steps = append(plan.Steps, PlanStep{
				Priority:        2,
				Kind:            StepKindAutoEssence,
				CoveredTasks:    []FixedTaskID{TaskClearEnergySiltation},
				ExpectedPoints:  1,
				AutoEssenceRuns: essenceRuns,
			})
			remainingGap -= 1
		}
	}

	// Best-effort tasks (matching top-to-bottom UI order: Credit Shop before Trigger Anomaly).
	if cfg.EnableCreditShop && canAttempt(StepKindCreditShop, 1) {
		if creditObs, needCredit := uncompletedByID[TaskCreditShop]; needCredit && remainingGap > 0 {
			plan.Steps = append(plan.Steps, PlanStep{
				Priority:       3,
				Kind:           StepKindCreditShop,
				CoveredTasks:   []FixedTaskID{TaskCreditShop},
				ExpectedPoints: 1,
				RemainingCount: creditObs.Remaining(),
			})
			remainingGap -= 1
		}
	}
	if cfg.EnableAnomalyFallback && canAttempt(StepKindAnomalyFallback, 1) {
		if _, needAnomaly := uncompletedByID[TaskTriggerAnomaly]; needAnomaly && remainingGap > 0 {
			maxTries := cfg.AnomalyMaxTries
			if maxTries <= 0 {
				maxTries = DefaultMaxAnomalyAttempts
			}
			plan.Steps = append(plan.Steps, PlanStep{
				Priority:         3,
				Kind:             StepKindAnomalyFallback,
				CoveredTasks:     []FixedTaskID{TaskTriggerAnomaly},
				ExpectedPoints:   1,
				MaxFallbackTries: maxTries,
			})
			remainingGap -= 1
		}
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
