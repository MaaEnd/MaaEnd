package imsreset

import maa "github.com/MaaXYZ/maa-framework-go/v4"

// Register registers the IMS reset tasker sink.
func Register() {
	maa.AgentServerAddTaskerSink(&Sink{})
}
