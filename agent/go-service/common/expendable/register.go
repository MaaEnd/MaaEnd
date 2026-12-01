package expendable

import maa "github.com/MaaXYZ/maa-framework-go/v4"

func Register() {
	maa.AgentServerRegisterCustomRecognition(componentName, &Recognition{})
	maa.AgentServerRegisterCustomAction(forEachActionName, &ForEachAction{})
}
