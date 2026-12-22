package weeklyroutine

import maa "github.com/MaaXYZ/maa-framework-go/v4"

// Register registers all WeeklyRoutine custom actions and recognitions.
func Register() {
	maa.AgentServerRegisterCustomAction("WeeklyRoutineResetScanAction", &ResetScanAction{})
	maa.AgentServerRegisterCustomAction("WeeklyRoutinePlanGapAction", &PlanGapAction{})
	maa.AgentServerRegisterCustomRecognition("WeeklyRoutineScanScreenRecognition", &ScanScreenRecognition{})
}
