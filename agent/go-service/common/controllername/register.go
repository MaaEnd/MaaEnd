package controllername

import maa "github.com/MaaXYZ/maa-framework-go/v4"

func Register() {
	maa.AgentServerRegisterCustomRecognition("IsWin32FrontController", &IsWin32FrontControllerRecognition{})
}
