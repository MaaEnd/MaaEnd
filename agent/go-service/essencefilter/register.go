package essencefilter

import maa "github.com/MaaXYZ/maa-framework-go/v4"

func Register() {
	maa.AgentServerRegisterCustomAction("EssenceRewardFailedAction", &EssenceRewardFailedAction{})
	maa.AgentServerRegisterCustomAction("EssenceFilterReadDetailAction", &EssenceFilterReadDetailAction{})
	maa.AgentServerAddTaskerSink(&runStateResetSink{})
	maa.AgentServerRegisterCustomAction("EssenceFilterInitAction", &EssenceFilterInitAction{})
	maa.AgentServerRegisterCustomAction("EssenceFilterCheckItemAction", &EssenceFilterCheckItemAction{})
	maa.AgentServerRegisterCustomAction("EssenceFilterCheckItemLevelAction", &EssenceFilterCheckItemLevelAction{})
	maa.AgentServerRegisterCustomAction("EssenceFilterConfirmMarkAction", &EssenceFilterConfirmMarkAction{})
	maa.AgentServerRegisterCustomAction("EssenceFilterReadLockStateAction", &EssenceFilterReadLockStateAction{})
	maa.AgentServerRegisterCustomAction("EssenceFilterUnreadPurpleAction", &EssenceFilterUnreadPurpleAction{})
	maa.AgentServerRegisterCustomAction("EssenceFilterSkillDecisionAction", &EssenceFilterSkillDecisionAction{})
	maa.AgentServerRegisterCustomAction("EssenceFilterFinishAction", &EssenceFilterFinishAction{})

	maa.AgentServerAddContextSink(&reserveEventSink{})
	maa.AgentServerRegisterCustomAction("EssenceReserveInitAction", &EssenceReserveInitAction{})
	maa.AgentServerRegisterCustomAction("EssenceReserveStepAction", &EssenceReserveStepAction{})
	maa.AgentServerRegisterCustomAction("EssenceReserveCountAction", &EssenceReserveCountAction{})
	maa.AgentServerRegisterCustomAction("EssenceReserveAdvanceAction", &EssenceReserveAdvanceAction{})
	maa.AgentServerRegisterCustomAction("EssenceReserveDecisionAction", &EssenceReserveDecisionAction{})
	maa.AgentServerRegisterCustomAction("EssenceReserveThumbResultAction", &EssenceReserveThumbResultAction{})
	maa.AgentServerRegisterCustomAction("EssenceReserveFailAction", &EssenceReserveFailAction{})

	//战斗后识别版本
	maa.AgentServerRegisterCustomAction("EssenceFilterAfterBattleSkillDecisionAction", &EssenceFilterAfterBattleSkillDecisionAction{})
	maa.AgentServerRegisterCustomAction("EssenceFilterAfterBattleInventoryCommitAction", &EssenceFilterAfterBattleInventoryCommitAction{})
	maa.AgentServerRegisterCustomAction("EssenceFilterAfterBattleTierGateAction", &EssenceFilterAfterBattleTierGateAction{})
	maa.AgentServerRegisterCustomRecognition("EssenceFilterAfterBattleNthRecognition", &EssenceFilterAfterBattleNthRecognition{})
}
