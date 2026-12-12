import points from "./data.mjs";

const entries = points.flatMap((point) =>
    point.Alias
        ? [
              point,
              {...point, Entry: point.Alias},
          ]
        : [point],
);
const names = new Set();
for (const {Entry} of entries) {
    if (names.has(Entry)) throw new Error(`[SceneTeleport] 重复入口 ${Entry}`);
    names.add(Entry);
}
export default entries;
