package windowocclusion

import maa "github.com/MaaXYZ/maa-framework-go/v4"

// Register registers the window occlusion recognition.
func Register() {
	maa.AgentServerRegisterCustomRecognition("WindowOcclusion", &WindowOcclusionRecognition{})
}
