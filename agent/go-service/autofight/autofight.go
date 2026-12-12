package autofight

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/fsutil"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/maafocus"
	"github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

// autoFightAttach 是 AutoFight 节点 attach 字段的反序列化目标，
// 字段含义参考 assets/resource/pipeline/Interface/AutoFight.json。
type autoFightAttach struct {
	EnableAttack                 bool     `json:"enable_attack"`
	EnableCombo                  bool     `json:"enable_combo"`
	EnableDodge                  bool     `json:"enable_dodge"`
	EnableDodgeCompat            bool     `json:"enable_dodge_compat"`
	EnableHealthDangerousSwitch  bool     `json:"enable_health_dangerous_switch"`
	EnableBreakAccumulatingPower bool     `json:"enable_break_accumulating_power"`
	EnableSkill                  bool     `json:"enable_skill"`
	EnableKeepSpecialForm        bool     `json:"enable_keep_special_form"`
	EnableEndSkill               bool     `json:"enable_end_skill"`
	EnableLockTarget             bool     `json:"enable_lock_target"`
	ReserveSkillLevel            int      `json:"reserve_skill_level"`
	EndAxisTimelineCode          string   `json:"end_axis_timeline_code"`
	SkipComboCooldown            bool     `json:"skip_combo_cooldown"`
	PauseExitNodes               []string `json:"pause_exit_nodes"`
	SkillMode1                   string   `json:"skill_mode_1"`
	SkillMode2                   string   `json:"skill_mode_2"`
	SkillMode3                   string   `json:"skill_mode_3"`
	SkillMode4                   string   `json:"skill_mode_4"`
	StartOperator                int      `json:"start_operator"`
}

// 每名干员的战技释放方式；空值按 cycle 处理。
const (
	skillModeCycle = "cycle"
	skillModeOnce  = "once"
	skillModeNever = "never"
)

func (p *autoFightAttach) skillModes() [4]string {
	return [4]string{p.SkillMode1, p.SkillMode2, p.SkillMode3, p.SkillMode4}
}

// pickSkillOperator 从 cycleIndex 起轮转查找下一个可释放战技的干员（1-based），
// 跳过 never 以及已释放过的 once；返回选中的干员与下一轮的起点，找不到时 ok 为 false。
func pickSkillOperator(modes [4]string, usedOnce *[4]bool, cycleIndex, characterCount int) (op, next int, ok bool) {
	n := characterCount
	if n <= 0 || n > 4 {
		n = 4
	}
	for i := range n {
		candidate := ((cycleIndex-1+i)%n + n) % n
		switch modes[candidate] {
		case skillModeNever:
			continue
		case skillModeOnce:
			if usedOnce[candidate] {
				continue
			}
			usedOnce[candidate] = true
		}
		return candidate + 1, candidate + 2, true
	}
	return 0, cycleIndex, false
}

var screenAnalyzer = NewScreenAnalyzer()

func getCharactorLevelShow(ctx *maa.Context, img image.Image) bool {
	var override map[string]any
	if !screenAnalyzer.mobileLayout {
		box, ok := screenAnalyzer.GetCharacterSelectBox()
		if !ok {
			return false
		}
		override = map[string]any{
			"__AutoFightRecognitionCharactorLevelShow": map[string]any{
				"roi":        []int{box[0], box[1], box[2], box[3]},
				"roi_offset": []int{-25, box[3] + 35, 20, 4},
			},
		}
	}
	detail, err := ctx.RunRecognition("__AutoFightRecognitionCharactorLevelShow", img, override)
	if err != nil || detail == nil {
		log.Error().Err(err).Str("component", "AutoFight").Msg("failed to run recognition for character level show")
		return false
	}
	return detail.Hit
}

// hitExitNode 在 img 上依次运行 nodes 中各节点的识别，返回首个命中的节点名，未命中返回空字符串。
func hitExitNode(ctx *maa.Context, img image.Image, nodes []string) string {
	if len(nodes) == 0 {
		return ""
	}
	for _, node := range nodes {
		detail, err := ctx.RunRecognition(node, img)
		if err != nil {
			log.Error().Err(err).Str("component", "AutoFight").Str("recognition", node).Msg("failed to run exit node recognition")
			continue
		}
		if detail == nil || !detail.Hit {
			continue
		}
		return node
	}
	return ""
}

// switchOffDisplacingOperator 战斗结束后，若当前操控的干员终结技结束后会位移（如庄方宜），切到其他干员。
// 切走后终结技在后台继续，切上来的干员不会位移，避免后续流程中人物离开交互范围。
func switchOffDisplacingOperator(ctx *maa.Context) {
	img, ok := captureAndUpdateScreenDetail(ctx)
	slot := screenAnalyzer.GetCharacterSelect()
	if !ok || slot == 0 {
		return
	}
	region := characterRegion(slot - 1)
	detail, err := ctx.RunRecognition("__AutoFightRecognitionSwitchOffOperator", img, map[string]any{
		"__AutoFightRecognitionSwitchOffOperator": map[string]any{
			"roi": []int{region[0], region[1], region[2], region[3]},
		},
	})
	if err != nil || detail == nil || !detail.Hit {
		return
	}
	switchTo := 1
	if slot == 1 {
		switchTo = 2
	}
	maafocus.Print(ctx, i18n.T("autofight.switch_off_operator", slot, switchTo))
	ctx.RunAction(fmt.Sprintf("__AutoFightActionSwitchCharacterOperators%d", switchTo), maa.Rect{600, 320, 80, 80}, "", nil)
}

func screencapImage(ctx *maa.Context) (image.Image, bool) {
	if job, err := ctx.GetTasker().GetController().PostScreencap(); err == nil {
		job.Wait()
	}
	img, err := ctx.GetTasker().GetController().CacheImage()
	if err != nil {
		log.Error().Err(err).Str("component", "AutoFight").Msg("failed to cache image")
		return nil, false
	}
	return img, true
}

// 竞技大会活动，触摸光球时游戏判断开始战斗，接着321倒计时，之后出现怪物。在321倒计时时按下锁定怪物按键会导致普攻松开，因此等待倒计时结束。
func waitProtocolSpaceRestartIfNeeded(ctx *maa.Context) {
	img, ok := screencapImage(ctx)
	if !ok {
		return
	}

	gate, err := ctx.RunRecognition("__AutoFightRecognitionProtocolSpaceMechanicsGate", img)
	if err != nil || gate == nil {
		log.Error().
			Err(err).
			Str("component", "AutoFight").
			Str("step", "protocolSpaceMechanicsGate").
			Str("recognition", "__AutoFightRecognitionProtocolSpaceMechanicsGate").
			Msg("failed to run protocol space mechanics gate recognition")
		return
	}
	if !gate.Hit {
		return
	}

	log.Info().Str("component", "AutoFight").Msg("protocol space mechanics gate hit, waiting for SpaceResart")
	maafocus.Print(ctx, i18n.T("autofight.wait_battle_start"))
	deadline := time.Now().Add(5 * time.Second)
	for {
		restart, err := ctx.RunRecognition("__AutoFightRecognitionProtocolSpaceRestart", img)
		if err != nil || restart == nil {
			log.Error().
				Err(err).
				Str("component", "AutoFight").
				Str("step", "protocolSpaceRestart").
				Str("recognition", "__AutoFightRecognitionProtocolSpaceRestart").
				Msg("failed to run protocol space restart recognition")
			return
		}
		if restart.Hit {
			log.Info().Str("component", "AutoFight").Msg("protocol space SpaceResart found, continue fight")
			maafocus.Print(ctx, i18n.T("autofight.wait_battle_start_found"))
			return
		}

		if time.Now().After(deadline) {
			log.Warn().Str("component", "AutoFight").Msg("protocol space SpaceResart timeout, continue fight")
			maafocus.Print(ctx, i18n.T("autofight.wait_battle_start_timeout"))
			return
		}

		time.Sleep(1 * time.Second)
		img, ok = screencapImage(ctx)
		if !ok {
			return
		}
	}
}

// captureDurationTracker 统计截图识别的平均耗时：每 reportWindow 计算一次窗口内平均值并重置，
// 若平均耗时超过 alertThreshold，则通过 maafocus 提醒用户降低显卡资源占用。
type captureDurationTracker struct {
	reportWindow   time.Duration
	alertThreshold time.Duration
	total          time.Duration
	count          int
	windowStart    time.Time
}

// record 累计一次耗时，并在窗口结束时返回该窗口的平均耗时（毫秒）；
// 仅当窗口刚结束时 ok 为 true，否则 ok 为 false。
func (t *captureDurationTracker) record(d time.Duration) (avgMs int64, ok bool) {
	now := time.Now()
	if t.windowStart.IsZero() {
		t.windowStart = now
	}
	t.total += d
	t.count++

	if now.Sub(t.windowStart) < t.reportWindow {
		return 0, false
	}

	avg := t.total / time.Duration(t.count)
	t.total = 0
	t.count = 0
	t.windowStart = now
	return avg.Milliseconds(), true
}

var capturePerf = &captureDurationTracker{
	reportWindow:   5 * time.Second,
	alertThreshold: 500 * time.Millisecond,
}

// captureAndUpdateScreenDetail 因 DirectHit 耗时 50ms，在 action 里直接截图并更新屏幕分析状态。
func captureAndUpdateScreenDetail(ctx *maa.Context) (image.Image, bool) {
	start := time.Now()
	defer func() {
		if avgMs, ok := capturePerf.record(time.Since(start)); ok &&
			time.Duration(avgMs)*time.Millisecond > capturePerf.alertThreshold {
			maafocus.Print(ctx, i18n.T("autofight.capture_slow", avgMs))
		}
	}()

	if job, err := ctx.GetTasker().GetController().PostScreencap(); err == nil {
		job.Wait()
	}
	img, err := ctx.GetTasker().GetController().CacheImage()
	if err != nil {
		log.Error().Err(err).Str("component", "AutoFight").Msg("failed to cache image")
		return nil, false
	}
	if !screenAnalyzer.UpdateScreenDetail(ctx, img) {
		log.Error().Str("component", "AutoFight").Msg("failed to update screen detail")
		return nil, false
	}
	return img, true
}

type AutoFightEntryRecognition struct{}

func (r *AutoFightEntryRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	if arg == nil || arg.Img == nil {
		return nil, false
	}

	// 回调入口刷新一次控制器布局，下游的识别区域与 label 都按它取。
	screenAnalyzer.RefreshLayout(ctx)

	if !screenAnalyzer.UpdateScreenDetail(ctx, arg.Img) {
		return nil, false
	}

	// 间隔很久才识别一次时（如寻路到怪旁边后识别一次），历史里的旧非战斗画面会在多帧投票里
	// 压过当前的战斗画面。最新一帧已有能量条却没判进战斗时，补截至多 2 帧，让投票按最新的画面来。
	var ctrl *maa.Controller
	for extra := 0; ; extra++ {
		if screenAnalyzer.GetEnergyLevel(false) >= 0 &&
			!screenAnalyzer.GetCharacterLevel() {
			return &maa.CustomRecognitionResult{
				Box:    arg.Roi,
				Detail: `{"custom": "fake result"}`,
			}, true
		}
		if extra == 2 ||
			!screenAnalyzer.hasLabelInFrames(LabelEnergyLevelFull, 1, false) &&
				!screenAnalyzer.hasLabelInFrames(LabelEnergyLevelEmpty, 1, false) {
			return nil, false
		}
		if ctrl == nil {
			ctrl = ctx.GetTasker().GetController()
		}
		if job, err := ctrl.PostScreencap(); err == nil {
			job.Wait()
		}
		img, err := ctrl.CacheImage()
		if err != nil || img == nil || !screenAnalyzer.UpdateScreenDetail(ctx, img) {
			return nil, false
		}
	}
}

// saveExitImage 将当前画面保存到 debug/autofight_exit 目录，用于排查退出时的画面。
func saveExitImage(img image.Image, reason string) {
	if img == nil {
		return
	}
	dir := fsutil.UserDataPath("debug", "autofight_exit")
	if err := os.MkdirAll(dir, 0755); err != nil {
		log.Debug().Err(err).Str("component", "AutoFight").Str("dir", dir).Msg("failed to create debug dir for exit image")
		return
	}
	name := fmt.Sprintf("%s_%s.png", reason, time.Now().Format("20060102_150405"))
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		log.Debug().Err(err).Str("component", "AutoFight").Str("path", path).Msg("failed to create file for exit image")
		return
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		log.Debug().Err(err).Str("component", "AutoFight").Str("path", path).Msg("failed to encode exit image")
		return
	}
	log.Info().Str("component", "AutoFight").Str("path", path).Str("reason", reason).Msg("saved exit frame to disk")
}

type lockStage int

const (
	lockStageLocked  lockStage = -1
	lockStageRecover lockStage = 2
)

// 丢失锁定后的找敌时序（从最后一次识别到 EnemyLocked 开始计时），整个周期 lockCycleDuration 后重来。
// 锁定键在已锁定时会取消锁定，重试间隔必须覆盖游戏响应与识别延迟，避免把刚锁上的目标按掉。
const (
	lockLostConfirmDuration = 1 * time.Second // 持续未锁定超过该时长才视为真正丢失；EnemyLocked 实测漏检空窗最长约 0.55s
	lockRetryInterval       = 1 * time.Second // 两次锁定尝试的最小间隔
	lockMoveAfter           = 3 * time.Second // 仍未锁定则按 EnemyFacing 移动找敌
	lockCycleDuration       = 5 * time.Second
	// 上次锁定后至少连续这么多帧未锁定才重试。按键后紧接着截的帧还看不到锁定，
	// 识别慢时 1 秒内可能只有这一帧，只按时间判断会据此重按，把刚锁上的目标按掉
	lockRetryMinFrames = 3
)

// attackReassertInterval 是 ADB 普攻的补按周期。ADB 的普攻靠整场按住的触点流维持，
// 模拟器层面的中断（例如拖动模拟器窗口）会把它掐断且不会自行恢复；周期补按把
// "整场失去普攻"压缩成最多丢失这个时长。PC 端按住的是键鼠状态，不参与补按。
const attackReassertInterval = 5 * time.Second

type ActionType int

const (
	ActionAttack ActionType = iota
	ActionCombo
	ActionSkill1
	ActionSkill2
	ActionSkill3
	ActionSkill4
	ActionEndSkill1
	ActionEndSkill2
	ActionEndSkill3
	ActionEndSkill4
	ActionLockTarget
	ActionDodge
	ActionSleepSecond
	ActionSwitchCharacter1
	ActionSwitchCharacter2
	ActionSwitchCharacter3
	ActionSwitchCharacter4
	ActionMoveBack
	ActionMoveForward
	ActionMoveLeft
	ActionMoveRight
	// ActionReassertAttack 先抬起再按下普攻触点，用于补回被外部掐断的按住状态。
	// 必须留在末尾：上面的战技 / 终结技 / 切人分组靠 skillAction 等函数做下标加法。
	ActionReassertAttack
)

func skillAction(idx int) ActionType {
	return ActionSkill1 + ActionType(idx-1)
}

func endSkillAction(idx int) ActionType {
	return ActionEndSkill1 + ActionType(idx-1)
}

func switchCharacterAction(idx int) ActionType {
	return ActionSwitchCharacter1 + ActionType(idx-1)
}

type fightAction struct {
	executeAt time.Time
	action    ActionType
}

var actionQueue []fightAction

// lastDodgeAt 记录最近一次入队闪避/移动动作的时间（含移动动作内置的闪避），
// 用于在 EnableLockTarget 中判断一段时间内是否发生过闪避。
var lastDodgeAt time.Time

func enqueueAction(a fightAction) {
	actionQueue = append(actionQueue, a)
	sort.Slice(actionQueue, func(i, j int) bool {
		return actionQueue[i].executeAt.Before(actionQueue[j].executeAt)
	})
	switch a.action {
	case ActionDodge, ActionMoveBack, ActionMoveForward, ActionMoveLeft, ActionMoveRight:
		lastDodgeAt = time.Now()
	}
}

func dequeueAction() (fightAction, bool) {
	if len(actionQueue) == 0 {
		return fightAction{}, false
	}

	a := actionQueue[0]
	actionQueue = actionQueue[1:]
	return a, true
}

// Compile-time interface checks
var (
	_ maa.CustomRecognitionRunner = &AutoFightEntryRecognition{}
	_ maa.CustomActionRunner      = &AutoFightMainAction{}
)

type AutoFightMainAction struct{}

func (a *AutoFightMainAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	// 回调入口刷新一次控制器布局，下游的识别区域与 label 都按它取。
	screenAnalyzer.RefreshLayout(ctx)

	raw, err := ctx.GetNodeJSON(arg.CurrentTaskName)
	if err != nil || raw == "" {
		log.Error().Err(err).Str("component", "AutoFight").Str("step", "get node json").Msg("get node json for custom action param")
		return false
	}

	var nodeWithAttach struct {
		Attach autoFightAttach `json:"attach"`
	}
	if err := json.Unmarshal([]byte(raw), &nodeWithAttach); err != nil {
		log.Error().Err(err).Str("component", "AutoFight").Str("step", "parse node attach").Msg("parse node attach for auto fight action")
		return false
	}
	params := nodeWithAttach.Attach

	// 尝试加载 EndAxis 时间轴：成功则在循环里替换 endSkill / skill 决策，失败则回退到原逻辑。
	var timeline *EndAxisTimeline
	if params.EndAxisTimelineCode != "" {
		tl := NewEndAxisTimeline()
		if tl.SetTimelineCode(params.EndAxisTimelineCode) {
			timeline = tl
			log.Info().Str("component", "AutoFight").Msg("endaxis timeline enabled")
			maafocus.Print(ctx, i18n.T("autofight.endaxis.timeline_enabled"))
			if !tl.HasUltimateFreeScenario() {
				log.Warn().Str("component", "AutoFight").Msg("endaxis timeline has no scenario without ultimate")
				maafocus.Print(ctx, i18n.T("autofight.endaxis.no_ultimate_free_scenario"))
			}
		} else {
			log.Info().Str("component", "AutoFight").Msg("endaxis timeline code invalid, fallback to default skill logic")
			maafocus.Print(ctx, i18n.T("autofight.endaxis.timeline_invalid_fallback"))
		}
	}

	log.Debug().Str("component", "AutoFight").Interface("params", params).Msg("parsed action attach parameters")
	waitProtocolSpaceRestartIfNeeded(ctx)

	var pauseStart time.Time
	var lastLevelShowCheck time.Time
	var noLockStart time.Time
	var lastLockAttempt time.Time
	// 上次锁定（看到锁定或按下锁定）之后连续未锁定的帧数
	noLockFrames := 0
	var lastAttackReassert time.Time
	var lockTargetStage lockStage
	// 上一场可能从中断、暂停超时等出口直接 break，队列里过期的动作会在本场开局被误执行，进场前清空
	actionQueue = nil
	lastDodgeAt = time.Now()
	lastAttackReassert = time.Now()
	firstNoLockIteration := true
	characterCount := -1
	skillCycleIndex := 1
	skillModes := params.skillModes()
	var skillUsedOnce [4]bool
	var specialForms specialFormTracker

	// 战斗开始前切换到用户指定的干员，0 表示不切换
	if params.StartOperator >= 1 && params.StartOperator <= 4 {
		maafocus.Print(ctx, i18n.T("autofight.start_operator", params.StartOperator))
		ctx.RunAction(fmt.Sprintf("__AutoFightActionSwitchCharacterOperators%d", params.StartOperator), maa.Rect{600, 320, 80, 80}, "", nil)
	}

	if params.EnableAttack {
		ctx.RunAction("__AutoFightActionAttackTouchDown", maa.Rect{600, 320, 80, 80}, "", nil)
	}

	result := false
	for {
		if ctx.GetTasker().Stopping() {
			log.Info().Str("component", "AutoFight").Msg("task stopping signal received, exiting fight")
			maafocus.Print(ctx, i18n.T("autofight.exit_fight"))
			result = true
			break
		}

		// 因DirectHit耗时50ms，因此在action里直接截图
		img, ok := captureAndUpdateScreenDetail(ctx)
		if !ok {
			result = false
			break
		}

		// 暂停判定：检查是否在战斗空间内
		charSelect := screenAnalyzer.GetCharacterSelect()
		inFightSpace := charSelect > 0
		if inFightSpace {
			pauseStart = time.Time{}
		} else {
			// 暂停期间（终结技动画等）看不到锁定状态，不计入丢失锁定的确认时长
			noLockStart = time.Now()
			lockTargetStage = lockStageLocked
			if pauseStart.IsZero() {
				pauseStart = time.Now()
				log.Info().Str("component", "AutoFight").Msg("not in fight space, start pause timer")
			}
			if time.Since(pauseStart) >= 10*time.Second {
				log.Info().Str("component", "AutoFight").Dur("elapsed", time.Since(pauseStart)).Msg("pause timeout, exiting fight")
				maafocus.Print(ctx, i18n.T("autofight.exit_fight"))
				result = true
				break
			}
			// 退出判定：暂停态下 attach 配置的 pause_exit_nodes 任一命中（如选剑演武战斗胜利界面）立即退出
			if exitNode := hitExitNode(ctx, img, params.PauseExitNodes); exitNode != "" {
				log.Info().Str("component", "AutoFight").Str("exitNode", exitNode).Msg("exit node recognized, exiting fight")
				maafocus.Print(ctx, i18n.T("autofight.exit_fight"))
				result = true
				break
			}
			continue
		}

		// 退出判定
		comboFull := screenAnalyzer.GetCharacterComboFull()
		// comboEmpty := screenAnalyzer.GetCharacterComboEmpty()
		if screenAnalyzer.GetCharacterLevel() &&
			!screenAnalyzer.GetEnemyTarget() &&
			!screenAnalyzer.GetEnemyFacingLeft() &&
			!screenAnalyzer.GetEnemyFacingRight() &&
			!screenAnalyzer.GetEnemyFacingBack() &&
			len(comboFull) == 0 {
			log.Info().Str("component", "AutoFight").Msg("exiting fight")
			maafocus.Print(ctx, i18n.T("autofight.exit_fight"))
			// saveExitImage(img, "character_level")
			result = true
			break
		}

		if time.Since(lastLevelShowCheck) >= 5*time.Second {
			lastLevelShowCheck = time.Now()
			if getCharactorLevelShow(ctx, img) {
				log.Info().Str("component", "AutoFight").Msg("character level show detected, exiting fight")
				maafocus.Print(ctx, i18n.T("autofight.exit_fight"))
				// saveExitImage(img, "character_level_show")
				result = true
				break
			}
		}
		// CharacterLevel小概率识别不到，comboEmpty大概率不显示了依然命中，双重保险
		// if len(comboFull) == 0 && len(comboEmpty) == 0 {
		// 	log.Info().Str("component", "AutoFight").Msg("no combo detected, exiting fight")
		// 	maafocus.Prin
		// t(ctx, i18n.T("autofight.exit_fight"))
		// 	result = true
		// 	break
		// }
		healthNormal := screenAnalyzer.GetCharacterHealthNormal()
		healthDangerous := screenAnalyzer.GetCharacterHealthDangerous()

		// 按第一帧
		if characterCount == -1 {
			characterCount = max(len(healthNormal)+len(healthDangerous), len(comboFull))
			log.Info().
				Str("component", "AutoFight").
				Int("characterCount", characterCount).
				Any("healthNormal", healthNormal).
				Any("comboFull", comboFull).
				Msg("initial character count detected")
			maafocus.Print(ctx, i18n.T("autofight.character_count", characterCount))
		}

		if params.EnableDodge {
			// 地面攻击必闪；否则按是否启用兼容模式选择普通/兼容闪避检测
			dodgeCheck := screenAnalyzer.GetEnemyDodge
			if params.EnableDodgeCompat {
				dodgeCheck = screenAnalyzer.GetEnemyDodgeCompat
			}
			if screenAnalyzer.GetEnemyAttackGroundDodge() || dodgeCheck() {
				enqueueAction(fightAction{
					executeAt: time.Now(),
					action:    ActionDodge,
				})
			}
		}

		if params.EnableLockTarget {
			// 锁定目标时序状态机（按距上次检测到 EnemyLocked 的累计时长划分）：
			//   开局第一帧未锁定                         -> 立即发一次 ActionLockTarget
			//   [0, lockLostConfirmDuration)             -> 等待确认，过滤单帧识别抖动
			//   [lockLostConfirmDuration, lockMoveAfter) -> 每隔 lockRetryInterval 发一次 ActionLockTarget，
			//                                               且上次锁定后已连续 lockRetryMinFrames 帧未锁定
			//   [lockMoveAfter, lockCycleDuration)       -> 进入时根据 EnemyFacing 方向移动一次：
			//                                               左/右/后 -> 对应方向移动 + Sleep + Sleep（阻塞队列）+ ActionLockTarget
			//                                               无 facing -> 前进 + ActionLockTarget
			//   [lockCycleDuration, ∞)                   -> 重置 noLockStart，从头循环重试
			//   任意时刻检测到 EnemyLocked               -> 把 noLockStart 推回当前时刻
			//   当前帧 HUD 不可见（终结技等动画）        -> 无法判断锁定，把 noLockStart 推回当前时刻并重置阶段，不发锁定
			if !screenAnalyzer.hasLabelInFrames(LabelCharacterSelect, 1, false) {
				noLockStart = time.Now()
				lockTargetStage = lockStageLocked
			} else if screenAnalyzer.GetEnemyLocked() {
				noLockStart = time.Now()
				noLockFrames = 0
				lockTargetStage = lockStageLocked
				firstNoLockIteration = false
				// 5秒内没有闪避/冲刺则向前冲刺一次，防止怪跑远
				if time.Since(lastDodgeAt) >= 5*time.Second {
					enqueueAction(fightAction{
						executeAt: time.Now(),
						action:    ActionMoveForward,
					})
				}
			} else {
				noLockFrames++
				now := time.Now()
				if noLockStart.IsZero() || now.Sub(noLockStart) >= lockCycleDuration {
					noLockStart = now
					lockTargetStage = lockStageLocked
				}
				elapsed := now.Sub(noLockStart)

				switch {
				case elapsed < lockMoveAfter:
					if firstNoLockIteration {
						maafocus.Print(ctx, i18n.T("autofight.start_combat_lock_target"))
						enqueueAction(fightAction{
							executeAt: now,
							action:    ActionLockTarget,
						})
						lastLockAttempt = now
						noLockFrames = 0
						firstNoLockIteration = false
					} else if elapsed >= lockLostConfirmDuration &&
						now.Sub(lastLockAttempt) >= lockRetryInterval &&
						noLockFrames >= lockRetryMinFrames {
						enqueueAction(fightAction{
							executeAt: now,
							action:    ActionLockTarget,
						})
						lastLockAttempt = now
						noLockFrames = 0
					}
				default:
					if lockTargetStage < lockStageRecover {
						facingBack := screenAnalyzer.GetEnemyFacingBack()
						facingLeft := screenAnalyzer.GetEnemyFacingLeft()
						facingRight := screenAnalyzer.GetEnemyFacingRight()
						switch {
						case facingBack:
							enqueueAction(fightAction{
								executeAt: now.Add(time.Millisecond),
								action:    ActionMoveBack,
							})
						case facingLeft:
							enqueueAction(fightAction{
								executeAt: now.Add(time.Millisecond),
								action:    ActionMoveLeft,
							})
						case facingRight:
							enqueueAction(fightAction{
								executeAt: now.Add(time.Millisecond),
								action:    ActionMoveRight,
							})
						default:
							enqueueAction(fightAction{
								executeAt: now.Add(time.Millisecond),
								action:    ActionMoveForward,
							})
						}
						// 侧向/向后移动后阻塞整个动作队列等待转身完成，再锁定。
						// 队列按 executeAt 排序，用递增偏移保证 移动 -> Sleep -> Sleep -> 锁定 的顺序
						lockAt := now.Add(2 * time.Millisecond)
						if facingBack || facingLeft || facingRight {
							enqueueAction(fightAction{
								executeAt: now.Add(2 * time.Millisecond),
								action:    ActionSleepSecond,
							})
							enqueueAction(fightAction{
								executeAt: now.Add(3 * time.Millisecond),
								action:    ActionSleepSecond,
							})
							lockAt = now.Add(4 * time.Millisecond)
						}
						enqueueAction(fightAction{
							executeAt: lockAt,
							action:    ActionLockTarget,
						})
						lastLockAttempt = lockAt
						noLockFrames = 0
						lockTargetStage = lockStageRecover
					}
				}
			}
		}

		hasEnemyTarget := false
		if params.EnableLockTarget && screenAnalyzer.GetEnemyLocked() {
			hasEnemyTarget = true
		} else if !params.EnableLockTarget {
			hasEnemyTarget = true
		}

		if params.EnableHealthDangerousSwitch {
			if charSelect > 0 && slices.Contains(healthDangerous, charSelect) && len(healthNormal) > 0 {
				switchTo := healthNormal[0]
				maafocus.Print(ctx, i18n.T("autofight.health_dangerous_switch", charSelect, switchTo))
				enqueueAction(fightAction{
					executeAt: time.Now().Add(time.Millisecond),
					action:    switchCharacterAction(switchTo),
				})
			}
		}

		endSkillFull := screenAnalyzer.GetEndSkillFull(true)
		energyLevel := screenAnalyzer.GetEnergyLevel(true)
		if timeline == nil {
			if params.EnableCombo && screenAnalyzer.GetCharacterComboActive() {
				enqueueAction(fightAction{
					executeAt: time.Now(),
					action:    ActionCombo,
				})
			}

			if params.EnableEndSkill && hasEnemyTarget {
				if len(endSkillFull) > 0 {
					screenAnalyzer.MarkLabelUsed(endSkillFullLabel())
					for _, idx := range endSkillFull {
						if idx >= 5-characterCount {
							op := idx + characterCount - 4
							enqueueAction(fightAction{
								executeAt: time.Now(),
								action:    endSkillAction(op),
							})
						}
						break
					}
				}
			}
			modes := skillModes
			keepSpecialForm := params.EnableKeepSpecialForm && params.EndAxisTimelineCode == "" && !screenAnalyzer.mobileLayout
			if params.EnableSkill && keepSpecialForm {
				specialForms.update(time.Now(), skillModes, characterCount, func(roi maa.Rect) skillFormState {
					return recognizeLiinoSkillForm(ctx, img, roi)
				})
				modes = specialForms.releaseModes(skillModes, energyLevel, params.ReserveSkillLevel)
			}
			if params.EnableSkill && energyLevel >= 1 {
				if params.EnableBreakAccumulatingPower && screenAnalyzer.GetEnemyAccumulatingPower(true) {
					if op, next, ok := pickSkillOperator(modes, &skillUsedOnce, skillCycleIndex, characterCount); ok {
						maafocus.Print(ctx, i18n.T("autofight.enemy_accumulating_power"))
						enqueueAction(fightAction{
							executeAt: time.Now(),
							action:    skillAction(op),
						})
						skillCycleIndex = next
						if keepSpecialForm {
							specialForms.markReleased(op)
						}
					}
				} else if energyLevel > params.ReserveSkillLevel && hasEnemyTarget {
					log.Debug().
						Str("component", "AutoFight").
						Int("energyLevel", energyLevel).
						Int("reserveLevel", params.ReserveSkillLevel).
						Msg("energy level above reserve, using skill")
					if op, next, ok := pickSkillOperator(modes, &skillUsedOnce, skillCycleIndex, characterCount); ok {
						enqueueAction(fightAction{
							executeAt: time.Now(),
							action:    skillAction(op),
						})
						skillCycleIndex = next
						if keepSpecialForm {
							specialForms.markReleased(op)
						}
					}
				}
				screenAnalyzer.MarkLabelUsed(LabelEnergyLevelFull)
			}
		} else {
			if hasEnemyTarget && timeline.ActionFinish() {
				maafocus.PrintThrottle(ctx, 3*time.Second, i18n.T("autofight.endaxis.retry_timeline"))
				timeline.SelectScenario(ctx, characterCount, comboFull, endSkillFull, energyLevel, params.SkipComboCooldown)
			}

			if screenAnalyzer.GetCharacterComboActive() && !timeline.ActionFinish() {
				if screenAnalyzer.GetCharacterComboActive() {
					enqueueAction(fightAction{
						executeAt: time.Now(),
						action:    ActionCombo,
					})
				}
			}

			action := timeline.FrontAction()
			if action != nil {
				op := action.TrackIdx + 1
				if op < 1 || op > characterCount {
					// timeline 设计的 track 在当前队伍里没有对应角色，直接丢弃这个动作
					log.Warn().
						Str("component", "AutoFight").
						Str("step", "timelineDecision").
						Int("trackIdx", action.TrackIdx).
						Int("characterCount", characterCount).
						Msg("timeline action targets non-existent character, skip")
					timeline.PopFrontAction()
				} else {
					screenSlot := op + 4 - characterCount

					switch action.Type {
					case "ultimate":
						if slices.Contains(endSkillFull, screenSlot) && hasEnemyTarget {
							enqueueAction(fightAction{
								executeAt: time.Now(),
								action:    endSkillAction(op),
							})
							screenAnalyzer.MarkLabelUsed(endSkillFullLabel())
							timeline.PopFrontAction()
						}
					case "skill":
						// 不消耗技力的动作（如取消架势）不检查能量，也不标记能量已用
						if (energyLevel >= 1 || action.NoEnergyCost) && hasEnemyTarget {
							enqueueAction(fightAction{
								executeAt: time.Now(),
								action:    skillAction(op),
							})
							if !action.NoEnergyCost {
								screenAnalyzer.MarkLabelUsed(LabelEnergyLevelFull)
							}
							timeline.PopFrontAction()
						}
					}
				}
			}
		}

		// ADB 断触兜底：按住中的普攻触点被模拟器层面的中断掐断后不会自行恢复，
		// 按周期补按一次。PC 端的按住是键鼠状态，不需要也不应该重按。
		if params.EnableAttack && screenAnalyzer.mobileLayout && time.Since(lastAttackReassert) >= attackReassertInterval {
			lastAttackReassert = time.Now()
			enqueueAction(fightAction{
				executeAt: time.Now(),
				action:    ActionReassertAttack,
			})
		}

		drainActionQueue(ctx)
	}
	if result && !ctx.GetTasker().Stopping() {
		switchOffDisplacingOperator(ctx)
	}
	if params.EnableAttack {
		ctx.RunAction("__AutoFightActionAttackTouchUp", maa.Rect{600, 320, 80, 80}, "", nil)
	}

	// 确保最后的攻击动作执行完毕，避免还在位移时进入下一个pipeline
	waitStart := time.Now()
	for time.Since(waitStart) < 3*time.Second {
		if ctx.GetTasker().Stopping() {
			break
		}
		_, ok := captureAndUpdateScreenDetail(ctx)
		if !ok {
			break
		}
	}

	if !ctx.GetTasker().Stopping() && screenAnalyzer.GetEnemyLockedReliable() {
		enqueueAction(fightAction{
			executeAt: time.Now(),
			action:    ActionLockTarget,
		})
		drainActionQueue(ctx)
	}
	return result
}

func drainActionQueue(ctx *maa.Context) {
	now := time.Now()
	for len(actionQueue) > 0 && !actionQueue[0].executeAt.After(now) {
		fa, ok := dequeueAction()
		if !ok {
			break
		}
		switch fa.action {
		case ActionAttack:
			ctx.RunAction("__AutoFightActionAttackClick", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionCombo:
			ctx.RunAction("__AutoFightActionComboClick", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionSkill1:
			ctx.RunAction("__AutoFightActionSkillOperators1", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionSkill2:
			ctx.RunAction("__AutoFightActionSkillOperators2", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionSkill3:
			ctx.RunAction("__AutoFightActionSkillOperators3", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionSkill4:
			ctx.RunAction("__AutoFightActionSkillOperators4", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionEndSkill1:
			ctx.RunAction("__AutoFightActionEndSkillOperators1", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionEndSkill2:
			ctx.RunAction("__AutoFightActionEndSkillOperators2", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionEndSkill3:
			ctx.RunAction("__AutoFightActionEndSkillOperators3", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionEndSkill4:
			ctx.RunAction("__AutoFightActionEndSkillOperators4", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionLockTarget:
			ctx.RunAction("__AutoFightActionLockTarget", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionDodge:
			ctx.RunAction("__AutoFightActionDodge", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionSleepSecond:
			time.Sleep(1000 * time.Millisecond)
		case ActionSwitchCharacter1:
			maafocus.Print(ctx, i18n.T("autofight.switch_character", 1))
			ctx.RunAction("__AutoFightActionSwitchCharacterOperators1", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionSwitchCharacter2:
			maafocus.Print(ctx, i18n.T("autofight.switch_character", 2))
			ctx.RunAction("__AutoFightActionSwitchCharacterOperators2", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionSwitchCharacter3:
			maafocus.Print(ctx, i18n.T("autofight.switch_character", 3))
			ctx.RunAction("__AutoFightActionSwitchCharacterOperators3", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionSwitchCharacter4:
			maafocus.Print(ctx, i18n.T("autofight.switch_character", 4))
			ctx.RunAction("__AutoFightActionSwitchCharacterOperators4", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionMoveBack:
			ctx.RunAction("__AutoFightActionMoveBackKeyDown", maa.Rect{600, 320, 80, 80}, "", nil)
			ctx.RunAction("__AutoFightActionDodge", maa.Rect{600, 320, 80, 80}, "", nil)
			ctx.RunAction("__AutoFightActionMoveBackKeyUp", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionMoveForward:
			ctx.RunAction("__AutoFightActionMoveForwardKeyDown", maa.Rect{600, 320, 80, 80}, "", nil)
			ctx.RunAction("__AutoFightActionDodge", maa.Rect{600, 320, 80, 80}, "", nil)
			ctx.RunAction("__AutoFightActionMoveForwardKeyUp", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionMoveLeft:
			ctx.RunAction("__AutoFightActionMoveLeftKeyDown", maa.Rect{600, 320, 80, 80}, "", nil)
			ctx.RunAction("__AutoFightActionDodge", maa.Rect{600, 320, 80, 80}, "", nil)
			ctx.RunAction("__AutoFightActionMoveLeftKeyUp", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionMoveRight:
			ctx.RunAction("__AutoFightActionMoveRightKeyDown", maa.Rect{600, 320, 80, 80}, "", nil)
			ctx.RunAction("__AutoFightActionDodge", maa.Rect{600, 320, 80, 80}, "", nil)
			ctx.RunAction("__AutoFightActionMoveRightKeyUp", maa.Rect{600, 320, 80, 80}, "", nil)
		case ActionReassertAttack:
			// 先抬起再按下：对已经按住的触点重复 TouchDown 在后端行为不一致，
			// 而触点已断时 TouchUp 只是空操作，错误无需处理。
			ctx.RunAction("__AutoFightActionAttackTouchUp", maa.Rect{600, 320, 80, 80}, "", nil)
			ctx.RunAction("__AutoFightActionAttackTouchDown", maa.Rect{600, 320, 80, 80}, "", nil)
		}
	}
}
