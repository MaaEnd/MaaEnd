package processcheck

import (
	"slices"
	"strings"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/maafocus"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/pienv"
	"github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
	"github.com/shirou/gopsutil/v4/process"
)

type blacklistEntry struct {
	keyword      string
	displayName  string
	recommendKey string // i18n suffix under tasker.process_warning
}

// Keywords matched against process names via exact (case-sensitive) equality.
// Matches only warn (do not PostStop); session warns at most once.
var blacklist = []blacklistEntry{
	{"DNFAutoFire.exe", "DNFAutoFire.exe", "recommend_1"},                              // 会让alt按键事件失效
	{"DAF连发工具.exe", "DAF连发工具.exe", "recommend_1"},                                      // 会让alt按键事件失效
	{"AltSnap.exe", "AltSnap.exe", "recommend_1"},                                      // 会让alt按键事件失效
	{"AutoGLM.exe", "AutoGLM.exe", "recommend_autoglm"},                                // 免按模式快捷键默认 Alt+Space，会让游戏内 Alt 无法释放鼠标
	{"RTSS.exe", "RTSS.exe", "recommend_rtss"},                                         // MSI Afterburner / RivaTuner OSD 可能遮挡识别
	{"fraps.exe", "fraps.exe", "recommend_rtss"},                                       // Fraps 帧率 OSD 可能遮挡识别
	{"LittleBigMouse.Hook.exe", "LittleBigMouse.Hook.exe", "recommend_littlebigmouse"}, // 会导致鼠标移动错位
}

// Process names matched via exact (case-sensitive) equality; matches are only logged,
// without warning the user. Logged at most once per session.
var logOnlyList = []string{
	"wallpaper64.exe", // Wallpaper Engine
	"wallpaper32.exe", // Wallpaper Engine
}

// ProcessChecker warns once per session about blacklisted processes.
type ProcessChecker struct {
	blacklistWarned bool
	logOnlyLogged   bool
}

// OnTaskerTask handles tasker task events
func (c *ProcessChecker) OnTaskerTask(tasker *maa.Tasker, event maa.EventStatus, detail maa.TaskerTaskDetail) {
	if event != maa.EventStatusStarting {
		return
	}

	if c.blacklistWarned && c.logOnlyLogged {
		return
	}

	// 控制器类别优先取 PI_CONTROLLER；缺失时用 tasker 的 controller 兜底，否则 PI 变量
	// 被客户端省略时，Win32 上这项进程检查会被静默跳过。仅兜底时才取句柄。
	var ctrl *maa.Controller
	if pienv.ControllerKind() == pienv.ControllerKindUnknown && tasker != nil {
		ctrl = tasker.GetController()
	}
	if pienv.ResolveControllerKind(ctrl) != pienv.ControllerKindWin32 {
		return
	}

	log.Debug().
		Uint64("task_id", detail.TaskID).
		Str("entry", detail.Entry).
		Msg("Checking processes before task execution")

	found, logOnly := scanProcesses()
	c.warnBlacklist(found)
	c.logLogOnly(logOnly)
}

func (c *ProcessChecker) logLogOnly(found []string) {
	if c.logOnlyLogged || len(found) == 0 {
		return
	}

	log.Info().
		Strs("processes", found).
		Msg("Log-only processes detected")

	c.logOnlyLogged = true
}

func (c *ProcessChecker) warnBlacklist(found []blacklistEntry) {
	if c.blacklistWarned {
		return
	}
	if len(found) == 0 {
		log.Debug().Msg("Process check passed: no blacklisted processes found")
		return
	}

	names := make([]string, 0, len(found))
	recommendSeen := make(map[string]bool)
	var recommendLines []string
	for _, entry := range found {
		names = append(names, entry.displayName)
		key := entry.recommendKey
		if key == "" {
			key = "recommend_1"
		}
		if recommendSeen[key] {
			continue
		}
		recommendSeen[key] = true
		recommendLines = append(recommendLines, i18n.T("tasker.process_warning."+key))
	}

	log.Warn().
		Strs("processes", names).
		Msg("Blacklisted processes detected!")

	maafocus.PrintLargeContentTrimNewline(
		i18n.RenderHTML("tasker.process_warning", map[string]any{
			"ProcessNames":   strings.Join(names, ", "),
			"RecommendLines": recommendLines,
		}),
	)

	c.blacklistWarned = true
}

func scanProcesses() (found []blacklistEntry, logOnly []string) {
	procs, err := process.Processes()
	if err != nil {
		log.Warn().Err(err).Msg("Failed to enumerate processes")
		return nil, nil
	}

	seen := make(map[string]bool)
	for _, p := range procs {
		name, err := p.Name()
		if err != nil {
			continue
		}
		for _, entry := range blacklist {
			if name == entry.keyword && !seen[entry.displayName] {
				seen[entry.displayName] = true
				found = append(found, entry)
			}
		}
		if slices.Contains(logOnlyList, name) && !seen[name] {
			seen[name] = true
			logOnly = append(logOnly, name)
		}
	}

	return found, logOnly
}
