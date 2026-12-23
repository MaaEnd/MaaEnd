package screenratio

import maa "github.com/MaaXYZ/maa-framework-go/v4"

// Register registers the screen aspect ratio recognitions.
func Register() {
	maa.AgentServerRegisterCustomRecognition("Is16x9", &Is16x9Recognition{})
	maa.AgentServerRegisterCustomRecognition("IsNot16x9", &IsNot16x9Recognition{})
}
