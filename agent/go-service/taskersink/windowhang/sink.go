package windowhang

import (
	"encoding/json"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/maafocus"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/pienv"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

const (
	probeInterval = 2 * time.Second
	probeTimeout  = 5 * time.Second
	// slowThreshold 以上的响应耗时视为一次卡顿，过滤正常的短暂延迟。
	slowThreshold = time.Second
	// failWindow 是任务失败时回溯检查卡顿的时长。
	failWindow = 30 * time.Second
)

var _ maa.TaskerEventSink = &Sink{}

// stallEvent 是一次慢响应或无响应的探测记录，At 为探测发出的时间。
type stallEvent struct {
	At        time.Time
	Elapsed   time.Duration
	Responded bool
}

// Sink 在任务执行期间定期探测游戏窗口的消息响应，任务失败前不久窗口响应缓慢时提示用户。
type Sink struct {
	mu   sync.Mutex
	stop chan struct{}
	// probing 是正在等待窗口回应的探测的发出时间，没有在途探测时为零值。
	probing time.Time
	// stalls 是当前任务最近 failWindow 内的卡顿记录。
	stalls []stallEvent
}

// OnTaskerTask 在任务开始时启动探测，结束时停止并在失败时判断是否提示。
func (s *Sink) OnTaskerTask(tasker *maa.Tasker, event maa.EventStatus, detail maa.TaskerTaskDetail) {
	if event == maa.EventStatusStarting {
		s.onStart(tasker, detail)
		return
	}

	// 停止任务时被取消的任务也以 Failed 事件投递，需按 detail.Status 排除。
	if event != maa.EventStatusFailed || detail.Status.Cancelled() {
		s.mu.Lock()
		s.stopLocked()
		s.mu.Unlock()
		return
	}

	now := time.Now()
	s.mu.Lock()
	var stalls []stallEvent
	for _, e := range s.stalls {
		if now.Sub(e.At.Add(e.Elapsed)) <= failWindow {
			stalls = append(stalls, e)
		}
	}
	// 失败时窗口仍未回应的探测也要算上，这往往正是失败的原因。
	if !s.probing.IsZero() && now.Sub(s.probing) >= slowThreshold {
		stalls = append(stalls, stallEvent{At: s.probing, Elapsed: now.Sub(s.probing)})
	}
	s.stopLocked()
	s.mu.Unlock()

	if len(stalls) == 0 {
		return
	}
	items := make([]map[string]any, 0, len(stalls))
	arr := zerolog.Arr()
	for _, e := range stalls {
		at := e.At.Format("15:04:05")
		seconds := strconv.FormatFloat(e.Elapsed.Seconds(), 'f', 1, 64)
		items = append(items, map[string]any{
			"Time":      at,
			"Seconds":   seconds,
			"Responded": e.Responded,
		})
		arr.Str(fmt.Sprintf("%s %ss responded=%v", at, seconds, e.Responded))
	}
	log.Warn().
		Str("component", "windowhang").
		Str("entry", detail.Entry).
		Array("stalls", arr).
		Msg("game window responded slowly before task failed")
	maafocus.PrintLargeContentTrimNewline(
		i18n.RenderHTML("tasker.window_hang_warning", map[string]any{
			"Window": int(failWindow.Seconds()),
			"Items":  items,
		}),
	)
}

func (s *Sink) onStart(tasker *maa.Tasker, detail maa.TaskerTaskDetail) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.stopLocked()
	s.stalls = nil

	// 停止任务时框架会执行 MaaTaskerPostStop 并断开与 Agent 的连接，此时向框架取控制器信息会卡住停止流程。
	if detail.Entry == "MaaTaskerPostStop" {
		return
	}

	logger := log.With().Str("component", "windowhang").Str("entry", detail.Entry).Logger()
	// 前台模式用 SendInput 点击，游戏卡顿时点击容易丢失，只在该模式下探测。
	if name := pienv.ControllerName(); name != "Win32-Front" || tasker == nil {
		logger.Debug().Str("controller_name", name).Msg("skip probing")
		return
	}
	hwnd := controllerHwnd(tasker.GetController())
	if hwnd == 0 {
		logger.Warn().Msg("skip probing: failed to get window handle")
		return
	}
	logger.Info().
		Str("hwnd", fmt.Sprintf("%#x", hwnd)).
		Msg("start probing game window")

	stop := make(chan struct{})
	s.stop = stop
	go s.loop(hwnd, stop)
}

func (s *Sink) stopLocked() {
	if s.stop != nil {
		close(s.stop)
		s.stop = nil
	}
	s.probing = time.Time{}
}

func (s *Sink) loop(hwnd uintptr, stop chan struct{}) {
	ticker := time.NewTicker(probeInterval)
	defer ticker.Stop()

	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
		}

		s.mu.Lock()
		if s.stop != stop {
			s.mu.Unlock()
			return
		}
		start := time.Now()
		s.probing = start
		s.mu.Unlock()

		elapsed, responded, alive := probeWindow(hwnd)

		s.mu.Lock()
		if s.stop != stop {
			s.mu.Unlock()
			return
		}
		s.probing = time.Time{}
		if !alive {
			s.mu.Unlock()
			log.Info().Str("component", "windowhang").Msg("game window no longer exists, stop probing")
			return
		}
		// 未回应却立即返回的是发送失败或窗口已被系统判定挂起，不计入卡顿。
		if !responded && elapsed < slowThreshold {
			s.mu.Unlock()
			continue
		}
		slow := !responded || elapsed >= slowThreshold
		if slow {
			// 丢弃已超出回溯窗口的旧记录，避免长任务中无限增长。
			kept := s.stalls[:0]
			for _, e := range s.stalls {
				if start.Sub(e.At.Add(e.Elapsed)) <= failWindow {
					kept = append(kept, e)
				}
			}
			s.stalls = append(kept, stallEvent{At: start, Elapsed: elapsed, Responded: responded})
		}
		s.mu.Unlock()

		if slow {
			log.Warn().
				Str("component", "windowhang").
				Dur("elapsed", elapsed).
				Bool("responded", responded).
				Msg("game window responded slowly")
		}
	}
}

func controllerHwnd(ctrl *maa.Controller) uintptr {
	if ctrl == nil {
		return 0
	}
	infoStr, err := ctrl.GetInfo()
	if err != nil {
		return 0
	}
	var info struct {
		HWnd uint64 `json:"hwnd"`
	}
	if err := json.Unmarshal([]byte(infoStr), &info); err != nil {
		return 0
	}
	return uintptr(info.HWnd)
}
