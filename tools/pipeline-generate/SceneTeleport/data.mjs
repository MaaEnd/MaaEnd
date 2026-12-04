import {buildRanchTeleports, buildShipTeleports, buildTeleportAnchors, buildTeleportCores} from "./model.mjs";

const points = [
    ...buildTeleportAnchors(),
    ...buildTeleportCores(),
    ...buildRanchTeleports(),
    ...buildShipTeleports(),
];
for (const key of [
    "Entry",
    "Node",
]) {
    const names = new Set();
    for (const point of points) {
        if (!point[key]) continue;
        if (names.has(point[key])) {
            throw new Error(`[SceneTeleport] 重复的传送节点：${point[key]}`);
        }
        names.add(point[key]);
    }
}
export default points;
