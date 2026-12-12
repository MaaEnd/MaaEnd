import {deliveryJobRegions, rawJson} from "./model.mjs";

export default deliveryJobRegions.map((region) => ({
    RegionId: region.Id,
    RegionName: region.Name,
    RegionScene: region.RegionScene,
    DepotScene: region.DepotScene,
    // 同一地区可能挂在多个仓储节点上，本地区的「已在仓储节点界面」判定要覆盖全部仓储节点
    LocalDepotNodeTexts: rawJson(region.Depots.map((depotId) => `DeliveryJobsCheckLocalDepotNode${depotId}Text`)),
    LoopNext: rawJson([
        ...region.Depots.map((depotId) => `[JumpBack]DeliveryJobsEnter${depotId}DeliveryJob`),
        ...region.Depots.map((depotId) => `[JumpBack]DeliveryJobsEnter${depotId}Cargo`),
        "DeliveryJobsLoop",
        "[JumpBack]SceneEnterMenuRegionalDevelopment",
    ]),
}));
