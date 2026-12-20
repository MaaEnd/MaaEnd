//go:build !linux

package ziplineimport

import maa "github.com/MaaXYZ/maa-framework-go/v4"

// Register 在非 Linux 平台不注册 ZiplineImport：它仅在 Linux 由 Go 注册，
// Windows / macOS 由 cpp-algo 注册，保证任意时刻只有一方注册同名动作。
// Android 也满足 linux 标签，不走这里，见 register_android.go。
//
// 导入后的手机版引导与导入实现无关，各平台都注册。
func Register() {
	maa.AgentServerRegisterCustomAction(mobileGuideActionName, &mobileGuideAction{})
}
