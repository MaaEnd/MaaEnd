package runonce

import maa "github.com/MaaXYZ/maa-framework-go/v4"

// Register 注册 RunOnce 识别与 RunOnceReset 重置动作。
func Register() {
	maa.AgentServerRegisterCustomRecognition(recognitionName, &RunOnce{})
	maa.AgentServerRegisterCustomAction(actionName, &RunOnceReset{})
}
