//go:build linux && !android

package ziplineimport

import maa "github.com/MaaXYZ/maa-framework-go/v4"

const (
	actionName    = "ZiplineImport"
	componentName = "ziplineimport"
)

// Register 仅在 Linux 桌面注册。GOOS=android 也满足 linux 标签，必须显式排除。
func Register() {
	maa.AgentServerRegisterCustomAction(actionName, &Action{})
}
