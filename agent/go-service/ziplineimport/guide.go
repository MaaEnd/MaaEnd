package ziplineimport

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/fsutil"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/maafocus"
)

const (
	componentName = "ziplineimport"

	mobileGuideActionName = "ZiplineMobileGuide"
)

// defaultRecordPath 是滑索记录的位置，与 cpp-algo ZiplineStore::DefaultPath 同在用户数据目录下。
func defaultRecordPath() string {
	return fsutil.UserDataPath("debug", "record", "Ziplines.json")
}

var _ maa.CustomActionRunner = &mobileGuideAction{}

// mobileGuideAction 在导入成功后引导用户把滑索记录拷到手机版。
//
// 导入本身各平台各有实现（Windows / macOS 在 cpp-algo，Linux 在本包），记录文件位置却是同一个，
// 所以导入后的这一步统一放在这里，由 Pipeline 在导入成功后接上。
type mobileGuideAction struct{}

func (a *mobileGuideAction) Run(ctx *maa.Context, _ *maa.CustomActionArg) bool {
	// 手机上导入本身就是从电脑版拷来的记录，没有可导出的东西
	if runtime.GOOS == "android" {
		return true
	}

	path := defaultRecordPath()
	if _, err := os.Stat(path); err != nil {
		log.Error().Err(err).Str("component", componentName).Str("path", path).
			Msg("zipline mobile guide: record not found")
		return false
	}
	revealInFileManager(path)
	maafocus.PrintModal(ctx, i18n.T("ziplineimport.export_mobile_desktop"))
	return true
}

// revealInFileManager 在系统文件管理器里定位记录文件；打不开只记日志，不影响引导。
func revealInFileManager(path string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", "/select,", path)
	case "darwin":
		cmd = exec.Command("open", "-R", path)
	default:
		cmd = exec.Command("xdg-open", filepath.Dir(path))
	}
	if err := cmd.Start(); err != nil {
		log.Warn().Err(err).Str("component", componentName).Str("path", path).
			Msg("zipline mobile guide: open file manager failed")
		return
	}
	go cmd.Wait() //nolint:errcheck
}
