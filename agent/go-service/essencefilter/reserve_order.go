package essencefilter

import (
	"fmt"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/matchapi"
)

// 筛选弹窗分三列展示选项。匹配器的 ID 固定，不代表显示位置，因此界面顺序由本任务单独维护。
func reservePoolIDs(pools matchapi.SkillPools) ([3][]int, error) {
	order := [3][]int{
		{4, 2, 3, 5, 1},
		{2, 9, 8, 7, 10, 1, 12, 3, 6, 11, 5, 4},
		{6, 3, 13, 11, 8, 5, 9, 14, 2, 1, 12, 4, 10, 7},
	}
	for i, slot := range [3][]matchapi.SkillPool{pools.Slot1, pools.Slot2, pools.Slot3} {
		if len(slot) != len(order[i]) {
			return [3][]int{}, fmt.Errorf("reserve filter slot %d has %d options, expected %d", i+1, len(slot), len(order[i]))
		}
		available := make(map[int]bool, len(slot))
		for _, entry := range slot {
			available[entry.ID] = true
		}
		for _, id := range order[i] {
			if !available[id] {
				return [3][]int{}, fmt.Errorf("missing or repeated reserve filter slot %d option %d", i+1, id)
			}
			delete(available, id)
		}
	}
	return order, nil
}
