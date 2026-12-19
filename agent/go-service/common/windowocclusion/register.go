package windowocclusion

import maa "github.com/MaaXYZ/maa-framework-go/v4"

// Register registers the window occlusion recognition.
func Register() {
	maa.AgentServerRegisterCustomRecognition("WindowOcclusion", &WindowOcclusionRecognition{})
}

// WindowVisible 仅由启动前置程序在自己的 Resource 上注册。
const WindowVisible = "WindowVisible"
