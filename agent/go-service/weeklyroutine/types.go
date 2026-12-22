package weeklyroutine

// FixedTaskID identifies one of the 8 fixed tasks in Weekly Routine.
type FixedTaskID string

const (
	TaskGiftOperator         FixedTaskID = "gift_operator_10"
	TaskBuyElasticGoods      FixedTaskID = "buy_elastic_goods_1"
	TaskDefeatEnemies        FixedTaskID = "defeat_150_enemies"
	TaskClearEnergySiltation FixedTaskID = "clear_15_energy_siltation"
	TaskTriggerAnomaly       FixedTaskID = "trigger_100_anomaly"
	TaskCreditShop           FixedTaskID = "credit_shop_15"
	TaskLoginDays            FixedTaskID = "login_3_days"
	TaskConsumeSanity        FixedTaskID = "consume_1500_sanity"

	// TargetWeeklyPoints is the point total required to claim all Weekly Routine rewards.
	TargetWeeklyPoints = 10

	// EstimatedEnemiesPerEssenceRun is the approximate enemy count per Energy Siltation Point clear.
	EstimatedEnemiesPerEssenceRun = 20

	// DefaultMaxAnomalyAttempts caps fallback AutoEssence retries for the anomaly task.
	DefaultMaxAnomalyAttempts = 10
)

// TaskSpec describes static metadata for a fixed Weekly Routine task.
type TaskSpec struct {
	ID            FixedTaskID
	CanonicalName string
	Points        int
	Priority      int // 0 = non-completable (skip), 1 = highest, 2 = battle/essence, 3 = fallback
	DefaultTotal  int
	Completable   bool
}

// fixedTaskSpecs lists all 8 fixed Weekly Routine tasks totaling 10 points.
var fixedTaskSpecs = []TaskSpec{
	{
		ID:            TaskGiftOperator,
		CanonicalName: "在帝江号上向干员赠送10次礼物",
		Points:        2,
		Priority:      1,
		DefaultTotal:  10,
		Completable:   true,
	},
	{
		ID:            TaskBuyElasticGoods,
		CanonicalName: "在物资调度系统中，累计购买1次弹性物资",
		Points:        1,
		Priority:      1,
		DefaultTotal:  1,
		Completable:   true,
	},
	{
		ID:            TaskDefeatEnemies,
		CanonicalName: "累计击败150个敌人",
		Points:        2,
		Priority:      2,
		DefaultTotal:  150,
		Completable:   true,
	},
	{
		ID:            TaskClearEnergySiltation,
		CanonicalName: "清理15次能量淤积点",
		Points:        1,
		Priority:      2,
		DefaultTotal:  15,
		Completable:   true,
	},
	{
		ID:            TaskTriggerAnomaly,
		CanonicalName: "累计触发100次物理异常/法术爆发/法术异常效果",
		Points:        1,
		Priority:      3,
		DefaultTotal:  100,
		Completable:   true,
	},
	{
		ID:            TaskCreditShop,
		CanonicalName: "于信用交易所累计购买15次商品",
		Points:        1,
		Priority:      3,
		DefaultTotal:  15,
		Completable:   true,
	},
	{
		ID:            TaskLoginDays,
		CanonicalName: "累计登录3天",
		Points:        1,
		Priority:      0,
		DefaultTotal:  3,
		Completable:   false,
	},
	{
		ID:            TaskConsumeSanity,
		CanonicalName: "累计消耗1500点理智",
		Points:        1,
		Priority:      0,
		DefaultTotal:  1500,
		Completable:   false,
	},
}

// ObservedTask stores the progress observed on an uncompleted (bright-white) card.
type ObservedTask struct {
	Spec          TaskSpec `json:"spec"`
	RawTitle      string   `json:"raw_title"`
	Done          int      `json:"done"`
	Total         int      `json:"total"`
	ProgressValid bool     `json:"progress_valid"`
}

// Remaining returns how many units remain before this task completes.
func (t ObservedTask) Remaining() int {
	total := t.Total
	if total <= 0 {
		total = t.Spec.DefaultTotal
	}
	if !t.ProgressValid {
		return total
	}
	if t.Done >= total {
		return 0
	}
	return total - t.Done
}

// PlanStep describes one planned action in priority order to close the point gap.
type PlanStep struct {
	Priority         int           `json:"priority"`
	Kind             string        `json:"kind"` // gift_operator | buy_elastic_goods | auto_essence | anomaly_fallback | credit_shop_fallback
	CoveredTasks     []FixedTaskID `json:"covered_tasks"`
	ExpectedPoints   int           `json:"expected_points"`
	AutoEssenceRuns  int           `json:"auto_essence_runs,omitempty"`
	MaxFallbackTries int           `json:"max_fallback_tries,omitempty"`
}

// GapPlan summarizes the Weekly Routine scan result and prioritized completion plan.
type GapPlan struct {
	CurrentPoints     int            `json:"current_points"`
	TargetPoints      int            `json:"target_points"`
	Gap               int            `json:"gap"`
	Uncompleted       []ObservedTask `json:"uncompleted"`
	InferredCompleted []FixedTaskID  `json:"inferred_completed"`
	Steps             []PlanStep     `json:"steps"`
	UnresolvedGap     int            `json:"unresolved_gap"`
}
