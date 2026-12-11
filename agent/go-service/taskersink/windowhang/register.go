package windowhang

import maa "github.com/MaaXYZ/maa-framework-go/v4"

// Register registers the game window hang detector.
func Register() {
	maa.AgentServerAddTaskerSink(&Sink{})
}
