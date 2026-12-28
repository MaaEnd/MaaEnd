package essencefilter

import (
	"crypto/rand"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// 导航前就开始记录。即使操作失败后又触发异常出口和任务回调，同一次运行也只记录一次结束。
type reserveTrace struct {
	taskID int64
	runID  string
	closed bool
}

func newReserveTrace(taskID int64, node string) *reserveTrace {
	t := &reserveTrace{taskID: taskID, runID: rand.Text()}
	t.entry(log.Info(), node, "start").Msg("reserve started")
	return t
}

func (t *reserveTrace) entry(e *zerolog.Event, node, event string) *zerolog.Event {
	return e.Str("component", "EssenceReserve").Str("run_id", t.runID).
		Int64("task_id", t.taskID).Str("node", node).Str("event", event)
}

// 确认标记后可能立即重扫或切换到下一项，需提前保存原格子及其扫描坐标。
func (st *RunState) evaluateReserve(node string, input reserve.Event) (reserve.Decision, error) {
	s := st.Reserve
	epoch, phase := s.Epoch, s.Phase
	cell, hasCell := s.CurrentCell()
	d, err := s.Apply(input)
	if err != nil {
		return d, err
	}
	switch input.Kind {
	case reserve.Count, reserve.ScanEnd, reserve.DetailObserved, reserve.MarkConfirmed:
		e := st.trace.entry(log.Debug(), node, input.Kind).Int("group", s.Combination+1).
			Int("epoch", epoch).Str("phase", phase).Int("count", s.Total).Interface("decision", d)
		if hasCell {
			e.Int("row", cell.Position.Row).Int("col", cell.Position.Col).Str("prior_mark", cell.Mark)
		}
		if input.Item != nil {
			e.Interface("item", input.Item).Str("detail_mark", input.DetailMark)
		}
		if input.Kind == reserve.MarkConfirmed {
			e.Str("confirmation", input.Confirmation).Interface("stats", s.Stats)
		}
		e.Msg("reserve decision")
	}
	return d, nil
}

func (t *reserveTrace) end(status, node, message string, s *reserve.State) bool {
	if t.closed {
		return false
	}
	t.closed = true
	level := zerolog.InfoLevel
	if status != "success" {
		level = zerolog.ErrorLevel
	}
	e := t.entry(log.WithLevel(level), node, status).Str("error", message)
	if s != nil {
		e.Int("completed_groups", s.CompletedGroups).Int("covered", s.CoveredGroups).
			Int("expected_count", s.Total).Int("inventoried_count", len(s.Items)).
			Int("observed_count", len(s.Seen)).Interface("stats", s.Stats)
		if !s.Complete && s.Combination >= 0 {
			e.Int("group", s.Combination+1).Int("epoch", s.Epoch).Str("phase", s.Phase)
		}
	}
	e.Msg("reserve finished")
	return true
}
