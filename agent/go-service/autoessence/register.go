package autoessence

import (
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/matchapi"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

// Register registers AutoEssence inventory and target-plan custom components.
func Register() {
	essencefilter.LocationLabel = func(loc matchapi.Location) string {
		key, _ := LocationKeyByLevel(loc.LevelID)
		return locationLabel(key, loc.Name)
	}
	maa.AgentServerRegisterCustomAction("AutoEssencePrepareInventoryAction", &PrepareInventoryAction{})
	maa.AgentServerRegisterCustomAction("AutoEssenceLoadInventoryAction", &LoadInventoryAction{})
	maa.AgentServerRegisterCustomAction("AutoEssenceTargetPlanAction", &TargetPlanAction{})
}
