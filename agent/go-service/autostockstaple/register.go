package autostockstaple

import maa "github.com/MaaXYZ/maa-framework-go/v4"

// Register registers AutoStockStaple custom actions and recognitions.
func Register() {
	maa.AgentServerRegisterCustomAction(autoStockStapleQuantityActionName, &QuantityControlAction{})
	maa.AgentServerRegisterCustomRecognition(paymentCheckNode, &paymentCheck{})
}
