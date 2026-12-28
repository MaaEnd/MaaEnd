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

// 上下文事件回调可能在触发事件的操作结束后才收到通知。
// 回调只访问日志记录，不持有游戏句柄或可变的决策状态。
var activeReserveTrace atomic.Pointer[reserveTrace]

type reserveTrace struct {
	taskID int64
	runID  string
	mu     sync.Mutex
	seq    int
	closed bool
	scope  reservelog.Record
	misses map[string]bool
}

func newReserveTrace(taskID int64, node string) *reserveTrace {
	t := &reserveTrace{taskID: taskID, runID: rand.Text(), misses: make(map[string]bool)}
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

// emit 在持有 mu 锁时写入，确保序号 seq 与日志写入顺序一致。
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

func (t *reserveTrace) feedback(node, outcome string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	r := t.scope
	// 页面切换时节点可能连续未命中，每步只记录一次未命中。
	if outcome == "recognition_miss" {
		if t.misses[node] {
			return
		}
		t.misses[node] = true
		r.Error = "not_matched"
	}
	r.Event, r.Node, r.Feedback = reservelog.Feedback, node, outcome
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

// 自定义操作失败、on_error 和任务回调都可能调用 end，同一次运行只记录一次结束。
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

// C++ 识别失败时不会进入正常的 Go 操作回调。即使框架未提供失败原因，也能通过节点事件定位失败位置。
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
		t.feedback(d.Name, "recognition_miss")
	}
}

func (*reserveEventSink) OnNodeAction(_ *maa.Context, status maa.EventStatus, d maa.NodeActionDetail) {
	t := reserveNodeTrace(d.TaskID, d.Name)
	if t == nil {
		return
	}
	if status == maa.EventStatusFailed {
		t.feedback(d.Name, "action_failed")
	} else if status == maa.EventStatusSucceeded {
		// 区分实际界面操作、识别成功和仅更新规则状态的自定义操作。
		switch d.Name {
		case "EssenceReserveSwitchTab", "EssenceReserveSwipeBack",
			"EssenceReserveOpenFilter", "EssenceReserveCloseFilter", "EssenceReserveCloseEmptyFilter",
			"EssenceReserveResetFilter", "EssenceReserveSaveFilter", "EssenceReserveFilterScroll",
			"EssenceReserveFilterClear", "EssenceReserveFilterSelect",
			"EssenceReserveClickLock", "EssenceReserveClickDiscard",
			"EssenceReserveGridClickPending", "EssenceReserveGridSwipeNext":
			t.feedback(d.Name, "action_sent")
		}
	}
}

func (*reserveEventSink) OnNodeNextList(_ *maa.Context, status maa.EventStatus, d maa.NodeNextListDetail) {
	if status != maa.EventStatusFailed {
		return
	}
	if t := reserveNodeTrace(d.TaskID, d.Name); t != nil {
		t.feedback(d.Name, "next_list_failed")
	}
}

func (*reserveEventSink) OnNodePipelineNode(*maa.Context, maa.EventStatus, maa.NodePipelineNodeDetail) {
}
func (*reserveEventSink) OnNodeRecognitionNode(*maa.Context, maa.EventStatus, maa.NodeRecognitionNodeDetail) {
}
func (*reserveEventSink) OnNodeActionNode(*maa.Context, maa.EventStatus, maa.NodeActionNodeDetail) {}
