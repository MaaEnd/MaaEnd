package weeklyroutine

import maa "github.com/MaaXYZ/maa-framework-go/v4"

// Register registers all WeeklyRoutine custom actions and recognitions.
func Register() {
	maa.AgentServerRegisterCustomAction("WeeklyRoutineResetAllAction", &ResetAllAction{})
	maa.AgentServerRegisterCustomAction("WeeklyRoutineResetScanAction", &ResetScanAction{})
	maa.AgentServerRegisterCustomAction("WeeklyRoutinePlanGapAction", &PlanGapAction{})
	maa.AgentServerRegisterCustomAction("WeeklyRoutineEssenceSwitchToDiscardAction", &EssenceSwitchToDiscardAction{})
	maa.AgentServerRegisterCustomAction("WeeklyRoutineCreditCountAction", &CreditCountAction{})
	maa.AgentServerRegisterCustomRecognition("WeeklyRoutineScanScreenRecognition", &ScanScreenRecognition{})
	maa.AgentServerRegisterCustomRecognition("WeeklyRoutineCreditQuotaReachedRecognition", &CreditQuotaReachedRecognition{})
}
