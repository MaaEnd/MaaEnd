package essencefilter

import (
	"fmt"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/maafocus"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

// NextGroup counts only verified groups, including confirmed empty results.
func (st *RunState) reportReserveProgress(ctx *maa.Context) {
	maafocus.Print(ctx, st.logReserveProgress(i18n.T))
}

// Keep presentation outside the replay event stream. The same localized
// progress line is shown in the client and retained in go-service.log.
func (st *RunState) logReserveProgress(tr func(string, ...any) string) string {
	s := st.Reserve
	total := s.TotalGroups()
	entry := log.Info().Str("component", "EssenceReserve").Str("run_id", st.trace.runID).
		Int64("task_id", st.TaskID).Int("start_group", s.StartGroup).
		Int("completed_groups", s.CompletedGroups).Int("total_groups", total)
	var message string
	if s.Complete {
		message = tr("essencefilter.reserve.progress_done", s.CompletedGroups, total)
	} else {
		var names [3]string
		for slot, id := range s.CombinationIDs() {
			names[slot] = tr(fmt.Sprintf("option.AutoEssenceSkill.s%d_%d", slot+1, id))
		}
		entry.Int("group", s.Combination+1).Strs("skills", names[:])
		if s.StartGroup == 1 {
			message = tr("essencefilter.reserve.progress", s.CompletedGroups, total, names[0], names[1], names[2])
		} else {
			message = tr("essencefilter.reserve.progress_from", s.CompletedGroups, total, s.Combination+1, names[0], names[1], names[2])
		}
	}
	entry.Str("progress", message).Msg("reserve progress")
	return message
}
