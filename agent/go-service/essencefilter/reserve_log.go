package essencefilter

import (
	"crypto/rand"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reservelog"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// The context sink can receive events outside the action that produced them.
// It only sees the trace, never live game handles or mutable decision state.
var activeReserveTrace atomic.Pointer[reserveTrace]

type reserveTrace struct {
	taskID int64
	runID  string
	mu     sync.Mutex
	seq    int
	closed bool
	scope  reservelog.Record
	misses map[string]string
}

func newReserveTrace(taskID int64, node string) *reserveTrace {
	t := &reserveTrace{taskID: taskID, runID: rand.Text(), misses: make(map[string]string)}
	t.scope.Node = node
	t.write(reservelog.Record{Event: reservelog.Start, Node: node})
	activeReserveTrace.Store(t)
	return t
}

func traceFor(taskID int64) *reserveTrace {
	t := activeReserveTrace.Load()
	if t == nil || t.taskID != taskID {
		return nil
	}
	return t
}

// emit runs under mu so seq is also the physical log order.
func (t *reserveTrace) emit(r reservelog.Record, entry *zerolog.Event) {
	if t.closed {
		return
	}
	t.seq++
	r.SchemaVersion, r.RunID, r.TaskID, r.Seq = reservelog.Version, t.runID, t.taskID, t.seq
	entry.Str("component", "EssenceReserve").Interface("reserve", r).Msg("reserve event")
}

func (t *reserveTrace) write(r reservelog.Record) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.emit(r, log.Info())
}

func (t *reserveTrace) step(r reservelog.Record, entry *zerolog.Event) {
	t.mu.Lock()
	defer t.mu.Unlock()
	clear(t.misses)
	t.scope = reservelog.Record{Group: r.Group, Combination: r.Combination, Epoch: r.Epoch, Phase: r.Phase, Node: r.Node}
	t.emit(r, entry)
}

func (t *reserveTrace) feedback(node, outcome, reason string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	r := t.scope
	r.Event, r.Node, r.Feedback, r.Error = reservelog.Feedback, node, outcome, reason
	t.emit(r, log.Debug())
}

func (st *RunState) unresolvedDetail(node, reason string) {
	t := st.trace
	t.mu.Lock()
	defer t.mu.Unlock()
	r := t.scope
	r.Event, r.Node, r.Feedback, r.Error = reservelog.Feedback, node, "detail_unresolved", reason
	r.RawSkills, r.RawLevels = st.rawSkills, st.rawLevels
	t.emit(r, log.Debug())
}

// A candidate can miss many times during one screen transition. Only report a
// change of observation, and never count an isolated miss as a failed action.
func (t *reserveTrace) miss(node, reason string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.misses[node] == reason {
		return
	}
	t.misses[node] = reason
	r := t.scope
	r.Event, r.Node, r.Feedback, r.Error = reservelog.Feedback, node, "recognition_miss", reason
	t.emit(r, log.Debug())
}

// end is idempotent across a failed custom action, on_error and the task sink.
func (t *reserveTrace) end(status, node, message string, s *reserve.State) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return false
	}
	r := t.scope
	if node != "" {
		r.Node = node
	}
	r.Event, r.Error = status, message
	level := zerolog.InfoLevel
	if status != reservelog.Success {
		level = zerolog.ErrorLevel
	}
	entry := log.WithLevel(level)
	if s != nil {
		r.Stats = &s.Stats
		entry.Int("completed_groups", s.CompletedGroups).Int("covered", s.CoveredGroups).
			Int("expected_count", s.Total).Int("inventoried_count", len(s.Items)).Int("observed_count", len(s.Seen))
	}
	t.emit(r, entry)
	t.closed = true
	activeReserveTrace.CompareAndSwap(t, nil)
	return true
}

// A failed C++ recognition never reaches the normal Go action. Node events
// retain its location even when the framework does not expose the reason.
type reserveEventSink struct{}

var _ maa.ContextEventSink = (*reserveEventSink)(nil)

func reserveNodeTrace(task int64, node string) *reserveTrace {
	if strings.HasPrefix(node, "EssenceReserve") {
		return traceFor(task)
	}
	return nil
}

func (*reserveEventSink) OnNodeRecognition(_ *maa.Context, status maa.EventStatus, d maa.NodeRecognitionDetail) {
	if status != maa.EventStatusFailed {
		return
	}
	if t := reserveNodeTrace(d.TaskID, d.Name); t != nil {
		t.miss(d.Name, "not_matched")
	}
}

func (*reserveEventSink) OnNodeAction(_ *maa.Context, status maa.EventStatus, d maa.NodeActionDetail) {
	t := reserveNodeTrace(d.TaskID, d.Name)
	if t == nil {
		return
	}
	if status == maa.EventStatusFailed {
		t.feedback(d.Name, "action_failed", "")
	} else if status == maa.EventStatusSucceeded {
		// Keep the physical actions distinct from successful recognition
		// and from custom actions that only update the rule state.
		switch d.Name {
		case "EssenceReserveSwitchTab", "EssenceReserveSwipeBack",
			"EssenceReserveOpenFilter", "EssenceReserveCloseFilter", "EssenceReserveCloseEmptyFilter",
			"EssenceReserveResetFilter", "EssenceReserveSaveFilter", "EssenceReserveFilterScrollTop",
			"EssenceReserveFilterScrollSlot2", "EssenceReserveFilterScrollSlot3",
			"EssenceReserveFilterSlot1Clear", "EssenceReserveFilterSlot2Clear", "EssenceReserveFilterSlot3Clear",
			"EssenceReserveFilterSlot1Select", "EssenceReserveFilterSlot2Select", "EssenceReserveFilterSlot3Select",
			"EssenceReserveClickLock", "EssenceReserveClickDiscard",
			"EssenceReserveGridClickPending", "EssenceReserveGridSwipeNext":
			t.feedback(d.Name, "action_sent", "")
		}
	}
}

func (*reserveEventSink) OnNodeNextList(_ *maa.Context, status maa.EventStatus, d maa.NodeNextListDetail) {
	if status != maa.EventStatusFailed {
		return
	}
	if t := reserveNodeTrace(d.TaskID, d.Name); t != nil {
		t.feedback(d.Name, "next_list_failed", "")
	}
}

func (*reserveEventSink) OnNodePipelineNode(*maa.Context, maa.EventStatus, maa.NodePipelineNodeDetail) {
}
func (*reserveEventSink) OnNodeRecognitionNode(*maa.Context, maa.EventStatus, maa.NodeRecognitionNodeDetail) {
}
func (*reserveEventSink) OnNodeActionNode(*maa.Context, maa.EventStatus, maa.NodeActionNodeDetail) {}
