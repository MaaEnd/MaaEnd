package essencefilter

import (
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reservelog"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/maafocus"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

// 加载匹配引擎前就开始记录日志，确保初始化失败时也能定位到对应的运行和结果。
func startReserve(taskID int64, node string) *RunState {
	if st := currentRun; st != nil && st.TaskID == taskID && st.trace != nil {
		return st
	}
	st := &RunState{TaskID: taskID, trace: newReserveTrace(taskID, node)}
	currentRun = st
	return st
}

func (st *RunState) clearReserveDetail() {
	st.CurrentSkills = [3]string{}
	st.CurrentSkillLevels = [3]int{}
	st.rawSkills = [3]string{}
	st.rawLevels = [3]string{}
}

// 确认标记会使当前格子失效，还可能切换阶段，因此要在处理事件前记录坐标和扫描轮次。
func (st *RunState) evaluateReserve(node string, input reserve.Event) (reserve.Decision, error) {
	s := st.Reserve
	record := reservelog.Record{Event: reservelog.Step, Node: node, Observation: &input}
	record.SetScope(s)
	cell, hasCell := s.CurrentCell()
	d, err := s.Apply(input)
	if input.Kind == reserve.NextGroup {
		record.SetScope(s)
	}
	if err != nil {
		record.Error = err.Error()
	} else {
		record.Decision = &d
	}
	stats := s.Stats
	record.Stats = &stats
	detail := log.Debug()
	if hasCell {
		detail.Int("row", cell.Position.Row).Int("col", cell.Position.Col).Str("prior_mark", cell.Mark)
	}
	if input.Kind == reserve.DetailObserved {
		record.RawSkills, record.RawLevels = st.rawSkills, st.rawLevels
	}
	if input.Kind == reserve.ScanEnd && record.Phase == reserve.Inventory {
		record.Winners = reservelog.SelectedAll(s.Winners)
	}
	st.trace.step(record, detail)
	return d, err
}

func reserveFailure(ctx *maa.Context, arg *maa.CustomActionArg, err error) bool {
	st := currentRun
	if st == nil || st.TaskID != arg.TaskID || st.trace == nil {
		log.Error().Err(err).Str("component", "EssenceReserve").Str("node", arg.CurrentTaskName).Msg("reserve run unavailable")
	} else if !st.trace.end(reservelog.Failed, arg.CurrentTaskName, err.Error(), st.Reserve) {
		return false
	}
	maafocus.Print(ctx, i18n.T("essencefilter.reserve.failed", err.Error()))
	return false
}

func (st *RunState) interruptReserve() {
	if st.trace == nil {
		return
	}
	msg := i18n.T("essencefilter.reserve.interrupted")
	if st.trace.end(reservelog.Interrupted, "", msg, st.Reserve) {
		maafocus.PrintLargeContent(i18n.T("essencefilter.reserve.failed", msg))
	}
}
