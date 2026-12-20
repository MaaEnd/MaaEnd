// 地区入口节点的数据：data.json 每个地区一行，再按 extra-item-data.json 补上该地区独有的道具，算出入口节点的 next。
import {readJsonc} from "../jsonc.mjs";

const {data: regions} = readJsonc(new URL("./data.json", import.meta.url));
const {data: extraItems} = readJsonc(new URL("./extra-item-data.json", import.meta.url));

export default regions.map((region) => {
    const findItems = [
        `BatchUseDetectorFind${region.Detector}`,
        `BatchUseDetectorFind${region.Compass}`,
        ...extraItems
            .filter((item) => item.LocationId === region.LocationId)
            .map((item) => `BatchUseDetectorFind${item.ItemId}`),
    ];
    return {
        ...region,
        ItemNext: [
            ...findItems,
            // 当前页找不到时先往上滑一屏再找；ADB 只覆盖坐标，不另起节点
            "[JumpBack]BatchUseDetectorSwipeNextPage",
            "BatchUseDetectorFindNoItem",
        ],
    };
});
