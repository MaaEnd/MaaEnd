package essencefilter

import (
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
}

func reserveFailure(ctx *maa.Context, arg *maa.CustomActionArg, err error) bool {
	st := currentRun
	if st == nil || st.TaskID != arg.TaskID || st.trace == nil {
		log.Error().Err(err).Str("component", "EssenceReserve").Str("node", arg.CurrentTaskName).Msg("reserve run unavailable")
	} else if !st.trace.end("failed", arg.CurrentTaskName, err.Error(), st.Reserve) {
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
	if st.trace.end("interrupted", "", msg, st.Reserve) {
		maafocus.PrintLargeContent(i18n.T("essencefilter.reserve.failed", msg))
	}
}
