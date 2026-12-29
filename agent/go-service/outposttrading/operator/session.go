package operator

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/outposttrading/internal/location"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const (
	operatorSessionActionName               = "OutpostTradingOperatorSession"
	operatorSessionOperationReset           = "reset"
	operatorSessionOperationBegin           = "begin"
	operatorSessionOperationRegister        = "register"
	operatorSessionOperationEnterLocation   = "enter_location"
	operatorSessionOperationComplete        = "complete"
	operatorSessionOperationSkip            = "skip"
	operatorSessionOperationExcludeSelected = "exclude_selected"
)

// operatorSessionState 保存一次 OutpostTrading 任务内的自动干员状态。
// ActiveLocations 在任务入口一次性注册，避免恢复算法把干员预留给未启用据点；
// CompletedRestoreLocations 排除已恢复或已确认无法恢复的据点；
// TargetAssignments 记录各据点本轮实际使用的售卖干员，供恢复规划减少无收益切换；
// LockedRestoreAssignments 则固定成功恢复的结果，后续重新规划不能挪用这些干员；
// ExcludedOperators 临时排除已在其他据点派驻且不应被抢占的干员；
// OutpostProsperityMaxLocations 记录据点发展值已达上限的据点，供售卖候选忽略发展值加成。
type operatorSessionState struct {
	UID  string
	Mode string
	// Usage 记录当前阶段是换售卖干员（target）还是恢复生产干员（restore），
	// 由入口节点的 begin 操作写入；识别与动作省略 usage 时取这个值。
	Usage                         string
	ActiveLocations               map[string]struct{}
	CompletedRestoreLocations     map[string]struct{}
	EnteredLocations              map[string]struct{}
	TargetAssignments             map[string]operatorCandidate
	PlannedRestoreAssignments     map[string]operatorCandidate
	LockedRestoreAssignments      map[string]operatorCandidate
	ExcludedOperators             map[string]struct{}
	OutpostProsperityMaxLocations map[string]struct{}
	RetriedSelections             map[string]struct{}
	CacheNoticePrinted            bool
	Refreshed                     bool
}

type operatorSessionActionParam struct {
	Operation            string `json:"operation"`
	Mode                 string `json:"mode,omitempty"`
	Usage                string `json:"usage,omitempty"`
	Location             string `json:"location,omitempty"`
	Changed              bool   `json:"changed,omitempty"`
	Active               bool   `json:"active,omitempty"`
	OutpostProsperityMax bool   `json:"outpost_prosperity_max,omitempty"`
}

// OperatorSessionAction 由 Pipeline 在初始化、进入据点和派驻各阶段调用。
// Go 只维护算法所需会话数据，节点启用范围和调用顺序仍由 Pipeline 决定。
type OperatorSessionAction struct{}

var _ maa.CustomActionRunner = (*OperatorSessionAction)(nil)

var (
	operatorStateMu sync.Mutex
	operatorSession operatorSessionState
)

func (a *OperatorSessionAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	p, err := parseOperatorSessionActionParam(arg, ctx)
	if err != nil {
		log.Error().Err(err).Str("component", operatorSessionActionName).Msg("invalid params")
		return false
	}

	switch p.Operation {
	case operatorSessionOperationReset:
		operatorSessionReset(p.Mode)
	case operatorSessionOperationBegin:
		operatorSessionBegin(p.Usage)
	case operatorSessionOperationRegister:
		if !p.Active {
			log.Debug().Str("component", operatorSessionActionName).
				Str("location", p.Location).
				Msg("inactive operator location slot skipped")
			return true
		}
		operatorSessionRegisterLocation(p.Location)
	case operatorSessionOperationEnterLocation:
		uid := operatorSessionSetOutpostProsperityMax(p.Location, p.OutpostProsperityMax)
		if _, err := persistOutpostProsperityStatus(uid, p.Location, p.OutpostProsperityMax); err != nil {
			log.Warn().Err(err).
				Str("component", operatorSessionActionName).
				Str("location", p.Location).
				Bool("outpost_prosperity_max", p.OutpostProsperityMax).
				Msg("failed to persist outpost prosperity status")
		}
		operatorSessionEnterLocation(p.Location)
	case operatorSessionOperationComplete:
		candidate, ok := operatorSessionComplete(p.Location)
		if !ok {
			log.Error().Str("component", operatorSessionActionName).
				Str("location", p.Location).Str("usage", p.Usage).
				Msg("operator stage completed without a planned assignment")
			return false
		}
		printRuntimeOperatorAssignment(ctx, p.Location, p.Usage, candidate, p.Changed)
	case operatorSessionOperationSkip:
		operatorSessionSkipOperator(p.Location)
		printRuntimeOperatorSkipped(ctx, p.Location, p.Usage)
	case operatorSessionOperationExcludeSelected:
		candidate, ok := operatorSessionExcludeSelected(p.Usage, p.Location)
		if !ok {
			log.Error().Str("component", operatorSessionActionName).
				Str("usage", p.Usage).
				Str("location", p.Location).
				Msg("operator exclusion has no selected candidate")
			return false
		}
		log.Warn().Str("component", operatorSessionActionName).
			Str("usage", p.Usage).
			Str("location", p.Location).
			Str("operator", candidate.Name).
			Msg("operator excluded after already assigned prompt")
		printRuntimeOperatorConflict(ctx, p.Location, p.Usage, candidate)
	default:
		log.Error().Str("component", operatorSessionActionName).Str("operation", p.Operation).
			Msg("unsupported operation")
		return false
	}
	return true
}

func parseOperatorSessionActionParam(arg *maa.CustomActionArg, ctx *maa.Context) (*operatorSessionActionParam, error) {
	if arg == nil || strings.TrimSpace(arg.CustomActionParam) == "" {
		return nil, fmt.Errorf("custom_action_param is empty")
	}
	var p operatorSessionActionParam
	if err := json.Unmarshal([]byte(arg.CustomActionParam), &p); err != nil {
		return nil, fmt.Errorf("unmarshal custom_action_param: %w", err)
	}
	p.Operation = strings.TrimSpace(p.Operation)
	p.Mode = strings.TrimSpace(p.Mode)
	p.Usage = strings.TrimSpace(p.Usage)
	p.Location = strings.TrimSpace(p.Location)
	switch p.Operation {
	case operatorSessionOperationReset:
		if p.Mode != operatorCacheModeCache && p.Mode != operatorCacheModeRefresh {
			return nil, fmt.Errorf("invalid mode %q", p.Mode)
		}
	case operatorSessionOperationBegin:
		if p.Usage != operatorUsageTarget && p.Usage != operatorUsageRestore {
			return nil, fmt.Errorf("invalid usage %q", p.Usage)
		}
	case operatorSessionOperationRegister:
		if p.Location == "" {
			return nil, fmt.Errorf("location is empty")
		}
	case operatorSessionOperationComplete, operatorSessionOperationSkip, operatorSessionOperationExcludeSelected:
		usage, err := resolveOperatorStage(p.Usage)
		if err != nil {
			return nil, err
		}
		p.Usage = usage
		fallthrough
	case operatorSessionOperationEnterLocation:
		resolved, err := location.Resolve(ctx)
		if err != nil {
			return nil, err
		}
		p.Location = resolved
	}
	return &p, nil
}

func operatorSessionReset(mode string) {
	uid := currentOutpostTradingCacheUID()
	outpostProsperityMaxLocations := cachedOutpostProsperityMaxLocations(uid)
	operatorStateMu.Lock()
	defer operatorStateMu.Unlock()
	operatorSession = operatorSessionState{
		UID:                           uid,
		Mode:                          mode,
		Usage:                         "",
		ActiveLocations:               map[string]struct{}{},
		CompletedRestoreLocations:     map[string]struct{}{},
		EnteredLocations:              map[string]struct{}{},
		TargetAssignments:             map[string]operatorCandidate{},
		PlannedRestoreAssignments:     map[string]operatorCandidate{},
		LockedRestoreAssignments:      map[string]operatorCandidate{},
		ExcludedOperators:             map[string]struct{}{},
		OutpostProsperityMaxLocations: outpostProsperityMaxLocations,
		RetriedSelections:             map[string]struct{}{},
	}
	operatorListScanStates = map[string]operatorListScanState{}
}

// operatorSessionBegin 记录当前阶段，之后识别与动作省略 usage 时都取这个值。
func operatorSessionBegin(usage string) {
	operatorStateMu.Lock()
	defer operatorStateMu.Unlock()
	ensureOperatorSessionLocked()
	operatorSession.Usage = usage
}

// resolveOperatorStage 只接受入口 begin 设置的阶段，后续识别和动作不能自行指定。
func resolveOperatorStage(explicit string) (string, error) {
	if explicit != "" {
		return "", fmt.Errorf("usage must be empty, got %q", explicit)
	}
	operatorStateMu.Lock()
	defer operatorStateMu.Unlock()
	ensureOperatorSessionLocked()
	if operatorSession.Usage != operatorUsageTarget && operatorSession.Usage != operatorUsageRestore {
		return "", fmt.Errorf("no operator stage is set")
	}
	return operatorSession.Usage, nil
}

func operatorSessionRegisterLocation(location string) {
	operatorStateMu.Lock()
	defer operatorStateMu.Unlock()
	ensureOperatorSessionLocked()
	operatorSession.ActiveLocations[location] = struct{}{}
}

func operatorSessionSnapshot() operatorSessionState {
	operatorStateMu.Lock()
	defer operatorStateMu.Unlock()
	ensureOperatorSessionLocked()
	return operatorSessionState{
		UID:                           operatorSession.UID,
		Mode:                          operatorSession.Mode,
		Usage:                         operatorSession.Usage,
		ActiveLocations:               cloneStringSet(operatorSession.ActiveLocations),
		CompletedRestoreLocations:     cloneStringSet(operatorSession.CompletedRestoreLocations),
		EnteredLocations:              cloneStringSet(operatorSession.EnteredLocations),
		TargetAssignments:             cloneRestoreAssignments(operatorSession.TargetAssignments),
		PlannedRestoreAssignments:     cloneRestoreAssignments(operatorSession.PlannedRestoreAssignments),
		LockedRestoreAssignments:      cloneRestoreAssignments(operatorSession.LockedRestoreAssignments),
		ExcludedOperators:             cloneStringSet(operatorSession.ExcludedOperators),
		OutpostProsperityMaxLocations: cloneStringSet(operatorSession.OutpostProsperityMaxLocations),
		RetriedSelections:             cloneStringSet(operatorSession.RetriedSelections),
		CacheNoticePrinted:            operatorSession.CacheNoticePrinted,
		Refreshed:                     operatorSession.Refreshed,
	}
}

func operatorSessionSetTargetAssignment(location string, candidate operatorCandidate) {
	operatorStateMu.Lock()
	defer operatorStateMu.Unlock()
	ensureOperatorSessionLocked()
	operatorSession.TargetAssignments[location] = candidate
}

func operatorSessionEnterLocation(location string) bool {
	operatorStateMu.Lock()
	defer operatorStateMu.Unlock()
	ensureOperatorSessionLocked()
	if _, entered := operatorSession.EnteredLocations[location]; entered {
		return false
	}
	operatorSession.EnteredLocations[location] = struct{}{}
	return true
}

func operatorSessionSetOutpostProsperityMax(location string, reached bool) string {
	operatorStateMu.Lock()
	defer operatorStateMu.Unlock()
	ensureOperatorSessionLocked()
	if reached {
		operatorSession.OutpostProsperityMaxLocations[location] = struct{}{}
		return operatorSession.UID
	}
	delete(operatorSession.OutpostProsperityMaxLocations, location)
	return operatorSession.UID
}

func operatorSessionSetPlannedRestore(location string, candidate operatorCandidate, ok bool) {
	operatorStateMu.Lock()
	defer operatorStateMu.Unlock()
	ensureOperatorSessionLocked()
	if !ok {
		delete(operatorSession.PlannedRestoreAssignments, location)
		return
	}
	operatorSession.PlannedRestoreAssignments[location] = candidate
}

// operatorSessionExcludeSelected 将触发“已派驻”弹窗的候选加入本次任务排除集合。
// target 候选来自刚刚记录的售卖分配，restore 候选来自当前全局恢复方案。
func operatorSessionExcludeSelected(usage string, location string) (operatorCandidate, bool) {
	operatorStateMu.Lock()
	defer operatorStateMu.Unlock()
	ensureOperatorSessionLocked()

	var candidate operatorCandidate
	var ok bool
	switch usage {
	case operatorUsageTarget:
		candidate, ok = operatorSession.TargetAssignments[location]
		delete(operatorSession.TargetAssignments, location)
	case operatorUsageRestore:
		candidate, ok = operatorSession.PlannedRestoreAssignments[location]
		delete(operatorSession.PlannedRestoreAssignments, location)
	default:
		return operatorCandidate{}, false
	}
	if !ok {
		return operatorCandidate{}, false
	}
	operatorSession.ExcludedOperators[candidate.Name] = struct{}{}
	return candidate, true
}

// operatorSessionComplete 结束当前阶段。售前保留实际分配供恢复规划使用，售后锁定恢复结果。
func operatorSessionComplete(location string) (operatorCandidate, bool) {
	operatorStateMu.Lock()
	defer operatorStateMu.Unlock()
	ensureOperatorSessionLocked()
	var candidate operatorCandidate
	var ok bool
	switch operatorSession.Usage {
	case operatorUsageTarget:
		candidate, ok = operatorSession.TargetAssignments[location]
	case operatorUsageRestore:
		candidate, ok = operatorSession.PlannedRestoreAssignments[location]
		if ok {
			operatorSession.LockedRestoreAssignments[location] = candidate
			operatorSession.CompletedRestoreLocations[location] = struct{}{}
			delete(operatorSession.TargetAssignments, location)
			delete(operatorSession.PlannedRestoreAssignments, location)
		}
	}
	if ok {
		operatorSession.Usage = ""
	}
	return candidate, ok
}

// operatorSessionSkipOperator 结束没有可用候选的派驻阶段。
// 售前跳过只是不换人，据点仍会售卖，售后照常参与恢复规划；
// 售后跳过表示没有可用的恢复干员，标记为已完成后，后续恢复规划不会继续为它预留干员。
func operatorSessionSkipOperator(location string) {
	operatorStateMu.Lock()
	defer operatorStateMu.Unlock()
	ensureOperatorSessionLocked()
	if operatorSession.Usage == operatorUsageRestore {
		operatorSession.CompletedRestoreLocations[location] = struct{}{}
		delete(operatorSession.PlannedRestoreAssignments, location)
	}
	operatorSession.Usage = ""
	delete(operatorSession.TargetAssignments, location)
}

func operatorSessionMarkRefreshed() {
	operatorStateMu.Lock()
	defer operatorStateMu.Unlock()
	ensureOperatorSessionLocked()
	operatorSession.Refreshed = true
}

// operatorSessionClaimRetry 保证同一用途、同一据点在一次任务中最多执行一次重新选择。
func operatorSessionClaimRetry(usage string, location string) bool {
	operatorStateMu.Lock()
	defer operatorStateMu.Unlock()
	ensureOperatorSessionLocked()
	key := strings.Join([]string{usage, location}, "|")
	if _, exists := operatorSession.RetriedSelections[key]; exists {
		return false
	}
	operatorSession.RetriedSelections[key] = struct{}{}
	return true
}

// operatorSessionClaimCacheRescan 保证一次任务中最多因当前派驻干员未缓存触发一次完整重扫。
func operatorSessionClaimCacheRescan() bool {
	return operatorSessionClaimRetry(operatorUsageAll, "")
}

// 保证缓存加载或扫描提示在一次任务中只输出一次，避免识别节点重试时重复刷屏。
func operatorSessionClaimCacheNotice() bool {
	operatorStateMu.Lock()
	defer operatorStateMu.Unlock()
	ensureOperatorSessionLocked()
	if operatorSession.CacheNoticePrinted {
		return false
	}
	operatorSession.CacheNoticePrinted = true
	return true
}

func operatorSessionRefreshed() bool {
	operatorStateMu.Lock()
	defer operatorStateMu.Unlock()
	ensureOperatorSessionLocked()
	return operatorSession.Refreshed
}

func ensureOperatorSessionLocked() {
	uid := currentOutpostTradingCacheUID()
	if operatorSession.UID == uid && operatorSession.ActiveLocations != nil {
		if operatorSession.EnteredLocations == nil {
			operatorSession.EnteredLocations = map[string]struct{}{}
		}
		if operatorSession.ExcludedOperators == nil {
			operatorSession.ExcludedOperators = map[string]struct{}{}
		}
		if operatorSession.OutpostProsperityMaxLocations == nil {
			operatorSession.OutpostProsperityMaxLocations = map[string]struct{}{}
		}
		return
	}
	outpostProsperityMaxLocations := cachedOutpostProsperityMaxLocations(uid)
	operatorSession = operatorSessionState{
		UID:                           uid,
		Mode:                          operatorCacheModeCache,
		Usage:                         "",
		ActiveLocations:               map[string]struct{}{},
		CompletedRestoreLocations:     map[string]struct{}{},
		EnteredLocations:              map[string]struct{}{},
		TargetAssignments:             map[string]operatorCandidate{},
		PlannedRestoreAssignments:     map[string]operatorCandidate{},
		LockedRestoreAssignments:      map[string]operatorCandidate{},
		ExcludedOperators:             map[string]struct{}{},
		OutpostProsperityMaxLocations: outpostProsperityMaxLocations,
		RetriedSelections:             map[string]struct{}{},
	}
}

func cachedOutpostProsperityMaxLocations(uid string) map[string]struct{} {
	locations, err := loadOutpostProsperityMaxLocations(uid)
	if err != nil {
		log.Warn().Err(err).
			Str("component", operatorSessionActionName).
			Str("uid", uid).
			Msg("failed to load outpost prosperity cache")
		return map[string]struct{}{}
	}
	return locations
}

func cloneStringSet(src map[string]struct{}) map[string]struct{} {
	dst := make(map[string]struct{}, len(src))
	for value := range src {
		dst[value] = struct{}{}
	}
	return dst
}
