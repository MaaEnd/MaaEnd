package imsreset

import (
	"fmt"
	"sync"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const (
	component = "IMSResetSink"
	// postStopEntry 是框架 post_stop 生成的合成停止任务，不代表真实任务生命周期。
	postStopEntry = "MaaTaskerPostStop"
)

// Sink 在 agent 进程生命周期内只重置一次 IMS 首次扫描入口，作用域与 RunOnce 一致。
type Sink struct {
	mu        sync.Mutex
	resetDone bool
	reset     func(*maa.Tasker) error
}

var _ maa.TaskerEventSink = &Sink{}

// OnTaskerTask handles tasker task lifecycle events.
func (s *Sink) OnTaskerTask(tasker *maa.Tasker, event maa.EventStatus, detail maa.TaskerTaskDetail) {
	if event != maa.EventStatusStarting || detail.Entry == postStopEntry {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resetDone {
		return
	}

	reset := s.reset
	if reset == nil {
		reset = resetImsEntries
	}
	if err := reset(tasker); err != nil {
		log.Error().
			Err(err).
			Str("component", component).
			Int64("task_id", detail.TaskID).
			Str("entry", detail.Entry).
			Msg("failed to reset IMS first-scan entries")
		return
	}

	s.resetDone = true
	log.Info().
		Str("component", component).
		Int64("task_id", detail.TaskID).
		Str("entry", detail.Entry).
		Msg("IMS first-scan entries reset for agent lifetime")
}

// resetImsEntries 与 AccountSwitch 的 __AccountSwitchResetImsFirstScan 保持同一份节点清单。
func resetImsEntries(tasker *maa.Tasker) error {
	if tasker == nil {
		return fmt.Errorf("nil tasker")
	}
	resource := tasker.GetResource()
	if resource == nil {
		return fmt.Errorf("nil resource")
	}
	return resource.OverridePipeline(map[string]any{
		"SyncItemDataBegin":          map[string]any{"enabled": true},
		"SyncDepotItemDataBegin":     map[string]any{"enabled": true},
		"SyncDepotItemDataCompleted": map[string]any{"enabled": false},
		"SyncShopItemDataBegin":      map[string]any{"enabled": true},
		"SyncShopItemDataCompleted":  map[string]any{"enabled": false},
		"SyncValuablesItemDataBegin": map[string]any{"enabled": true},
	})
}
