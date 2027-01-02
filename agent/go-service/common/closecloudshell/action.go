package closecloudshell

import maa "github.com/MaaXYZ/maa-framework-go/v4"

// CloseCloudShellAction 结束云终末地网页外壳，用于 CloudWeb 控制器的「关闭游戏（网页）」。
// 登录状态保存在外壳的 cache/cloud-shell 里，结束进程不会丢失。
type CloseCloudShellAction struct{}

var _ maa.CustomActionRunner = &CloseCloudShellAction{}

func (a *CloseCloudShellAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	return closeShell()
}
